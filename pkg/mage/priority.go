package mage

import (
	"fmt"
	"time"
	"uuid"
)

// Functions related to running a priority round (aka the stack)

// DebugPriority enables verbose logging of priority actions and errors.
var DebugPriority bool

// PriorityActionType identifies what kind of action a player takes when
// they receive priority.
type PriorityActionType int

const (
	PriorityPass PriorityActionType = iota
	PriorityCastSpell
	PriorityActivateAbility
	PriorityPlayLand
	PriorityAbort
)

// PriorityAction is what a player wants to do when they have priority.
type PriorityAction struct {
	Type        PriorityActionType
	CardID      uuid.UUID
	Targets     []uuid.UUID
	PermanentID uuid.UUID
	AbilityIdx  int
	XValue      int
	Choices     *SpellChoices
}

// PriorityHandler is called by the engine whenever a player receives priority.
// It returns the action the player wants to take.
// Return [PriorityAbort] to stop the game at this point.
//   - g is the current game state
//   - playerIdx is the index into g.players
//   - mainPhase is true during PrecombatMain and PostcombatMain
type PriorityHandler func(g *Game, playerIdx int, mainPhase bool) PriorityAction

func (g *Game) executePriorityAction(playerIdx int, action PriorityAction) error {
	playerID := g.players[playerIdx].PlayerID()
	switch action.Type {
	case PriorityPlayLand:
		return g.playLandCore(playerID, action.CardID)
	case PriorityCastSpell:
		if action.Choices != nil {
			return g.CastSpellWithChoices(playerID, action.CardID, *action.Choices)
		}
		return g.CastSpellByID(playerID, action.CardID, action.Targets, action.XValue)
	case PriorityActivateAbility:
		prevX := g.resolution.X()
		defer g.resolution.SetX(prevX)
		if action.Choices != nil {
			g.resolution.SetX(action.Choices.XValue)
			return g.ActivateAbilityWithTargetGroups(playerID, action.PermanentID, action.AbilityIdx, action.Choices.TargetGroups)
		}
		if action.XValue > 0 {
			g.resolution.SetX(action.XValue)
		}
		return g.ActivateAbilityByIndex(playerID, action.PermanentID, action.AbilityIdx, action.Targets)
	}
	return nil
}

// runPriorityRound runs the full priority loop for the current step:
//
//	SBA check → trigger placement → cycle players → resolve one at a time.
//
// If OnPriority is nil, falls back to draining the stack atomically (ResolveStack).
func (g *Game) runPriorityRound(mainPhase bool) {
	if g.onPriority == nil {
		g.CheckStateBasedActions()
		g.ResolveStack()
		return
	}
	if EngineTimingEnabled() {
		addEnginePriorityRound()
	}

	iterations := 0
	firstPlayer := g.turns.ActivePlayerIndex()
	for {
		iterations++
		timingEnabled := EngineTimingEnabled()
		if timingEnabled {
			addEnginePriorityIteration()
		}
		if DebugPriority && iterations%50 == 0 {
			fmt.Printf("[PRIORITY] WARNING: %d iterations in RunPriorityRound turn=%d step=%s mainPhase=%v stackSize=%d\n",
				iterations, g.turns.Turn(), g.turns.Step(), mainPhase, g.stack.Size())
			for i, p := range g.players {
				fmt.Printf("[PRIORITY]   player[%d]=%s life=%d hand=%d battlefield=%d\n",
					i, p.Name(), p.Life(), len(p.Hand()), countBattlefield(g, p.PlayerID()))
			}
		}
		if iterations > 500 {
			fmt.Printf("[PRIORITY] EMERGENCY: breaking out of priority loop after %d iterations turn=%d step=%s\n",
				iterations, g.turns.Turn(), g.turns.Step())
			return
		}

		// 1. Check state-based actions (includes lethal damage, 0-toughness, etc.)
		phaseStart := time.Time{}
		if timingEnabled {
			phaseStart = time.Now()
		}
		g.CheckStateBasedActions()
		if timingEnabled {
			addEngineTiming(&engineTimingSBANs, time.Since(phaseStart))
			phaseStart = time.Now()
		}
		if g.IsGameOver() {
			return
		}

		// 2. Evaluate state triggers (CR 603.8) — they're checked alongside SBA.
		g.CheckStateTriggers()

		// 3. Put pending triggers on stack
		g.PutTriggersOnStack()
		if timingEnabled {
			addEngineTiming(&engineTimingTriggersNs, time.Since(phaseStart))
		}

		// CR 117.3: The player who took the last action receives priority again.
		allPassed := true
		for i := 0; i < len(g.players); i++ {
			playerIdx := (firstPlayer + i) % len(g.players)
			if timingEnabled {
				phaseStart = time.Now()
			}
			action := g.onPriority(g, playerIdx, mainPhase)
			if timingEnabled {
				addEngineTiming(&engineTimingOnPriorityNs, time.Since(phaseStart))
			}
			if action.Type != PriorityPass {
				if action.Type == PriorityAbort {
					g.stopped = true
					return
				}
				if DebugPriority {
					actionName := "unknown"
					cardName := ""
					switch action.Type {
					case PriorityPlayLand:
						actionName = "PlayLand"
					case PriorityCastSpell:
						actionName = "CastSpell"
					case PriorityActivateAbility:
						actionName = "ActivateAbility"
					}
					if action.CardID != uuid.Nil() {
						for _, c := range g.players[playerIdx].Hand() {
							if c.ID() == action.CardID {
								cardName = c.Name()
								break
							}
						}
					}
					if action.PermanentID != uuid.Nil() {
						if perm := g.FindPermanent(action.PermanentID); perm != nil {
							cardName = perm.Name()
						}
					}
					fmt.Printf("[PRIORITY] player=%s action=%s card=%q targets=%v iter=%d\n",
						g.players[playerIdx].Name(), actionName, cardName, action.Targets, iterations)
				}
				if timingEnabled {
					phaseStart = time.Now()
				}
				err := g.executePriorityAction(playerIdx, action)
				if timingEnabled {
					addEngineTiming(&engineTimingExecuteNs, time.Since(phaseStart))
					addEngineExecutedAction()
				}
				if err == nil {
					if g.afterPriorityAction != nil {
						if timingEnabled {
							phaseStart = time.Now()
						}
						g.afterPriorityAction(g, playerIdx, action)
						if timingEnabled {
							addEngineTiming(&engineTimingAfterNs, time.Since(phaseStart))
						}
					}
					allPassed = false
					firstPlayer = playerIdx
					break // restart loop from SBA check
				}
				if DebugPriority {
					fmt.Printf("[PRIORITY] action failed for %s: %v\n", g.players[playerIdx].Name(), err)
				}
				if g.onPriorityActionError != nil {
					g.onPriorityActionError(err)
					g.stopped = true
					return
				}
				// CR 732.2: the player who took the reversed action retains priority.
				if g.onPriorityActionRejected != nil && g.onPriorityActionRejected(g, playerIdx, action, err) {
					allPassed = false
					firstPlayer = playerIdx
					break
				}
				// Action failed — treat as pass for this player
			}
		}

		if !allPassed {
			continue
		}

		// All players passed in succession
		if g.stack.IsEmpty() {
			return // step proceeds
		}

		// Resolve top of stack, then restart priority
		if g.beforeStackResolve != nil {
			g.beforeStackResolve(g)
		}
		if timingEnabled {
			phaseStart = time.Now()
		}
		g.ResolveTopOfStack()
		firstPlayer = g.turns.ActivePlayerIndex()
		if timingEnabled {
			addEngineTiming(&engineTimingResolveNs, time.Since(phaseStart))
		}
	}
}
