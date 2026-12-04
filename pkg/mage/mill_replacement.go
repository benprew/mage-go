package mage

import (
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// MillAction represents a player about to mill cards through the replacement pipeline.
type MillAction struct {
	source   uuid.UUID
	playerID uuid.UUID
	amount   int
}

// NewMillAction creates a MillAction for playerID milling amount cards.
func NewMillAction(source, playerID uuid.UUID, amount int) *MillAction {
	return &MillAction{source: source, playerID: playerID, amount: amount}
}

func (a *MillAction) ActionSource() uuid.UUID { return a.source }
func (a *MillAction) PlayerID() uuid.UUID     { return a.playerID }
func (a *MillAction) Amount() int             { return a.amount }

// WithAmount returns a copy with the amount changed.
func (a *MillAction) WithAmount(amount int) *MillAction {
	cp := *a
	cp.amount = amount
	return &cp
}

// MillModifierFn rewrites the mill amount for a given milled player.
type MillModifierFn func(g *Game, milledPlayerID uuid.UUID, amount int) int

type millModifierReplacement struct {
	replacementBase
	fn MillModifierFn
}

func (r *millModifierReplacement) Matches(a Action, g GameReader) bool {
	act, ok := a.(*MillAction)
	if !ok || act.Amount() <= 0 || r.fn == nil {
		return false
	}
	game, ok := g.(*Game)
	if !ok {
		return false
	}
	return r.fn(game, act.PlayerID(), act.Amount()) != act.Amount()
}

func (r *millModifierReplacement) Replace(a Action, g *Game) Action {
	act := a.(*MillAction)
	next := r.fn(g, act.PlayerID(), act.Amount())
	if next <= 0 {
		return nil
	}
	return act.WithAmount(next)
}

func (r *millModifierReplacement) IsActive(g GameReader) bool {
	return g.FindPermanent(r.sourceID) != nil
}

func (r *millModifierReplacement) Clone() ReplacementEffect {
	cp := *r
	return &cp
}

// AddMillReplacement registers a mill-amount replacement scoped to the given
// source permanent. It clears when the source leaves the battlefield.
func (g *Game) AddMillReplacement(sourceID uuid.UUID, fn MillModifierFn) {
	if fn == nil {
		return
	}
	g.effects.AddReplacement(&millModifierReplacement{
		sourceID: sourceID,
		duration: WhileOnBattlefield,
		fn:       fn,
	})
}

// MillModifierFactory builds a per-instance MillModifierFn given the source
// permanent's ID and current controller.
type MillModifierFactory func(sourceID, controllerID uuid.UUID) MillModifierFn

// WithMillReplacement registers a static mill replacement effect on this
// permanent (CR 701.13b, CR 614.6, CR 616.1).
func WithMillReplacement(factory MillModifierFactory) CardOption {
	return WithStaticAbility(FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		fn := factory(sourceID, src.ControllerID())
		if fn == nil {
			return nil
		}
		g.effects.AddCycleReplacement(&millModifierReplacement{
			sourceID: sourceID,
			duration: WhileOnBattlefield,
			fn:       fn,
		})
		return nil
	}))
}

// DoubleMillForOpponents is a MillModifierFactory for
// "If an opponent would mill one or more cards, they mill twice that many cards instead."
func DoubleMillForOpponents(_, controllerID uuid.UUID) MillModifierFn {
	return func(_ *Game, milledID uuid.UUID, amount int) int {
		if milledID == controllerID || amount < 1 {
			return amount
		}
		return amount * 2
	}
}

// ApplyMillModifiers runs registered mill replacement effects on the proposed
// amount and returns the resulting mill amount.
func (g *Game) ApplyMillModifiers(milledPlayerID uuid.UUID, amount int) int {
	if amount <= 0 {
		return amount
	}
	result := g.effects.ApplyReplacements(NewMillAction(uuid.Nil(), milledPlayerID, amount), g)
	if ma, ok := result.(*MillAction); ok {
		return ma.Amount()
	}
	return 0
}
