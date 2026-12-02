package mage

import (
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// GameCondition tests a boolean condition in an effect context.
type GameCondition interface {
	Check(ctx *EffectContext) bool
	Text() string
}

// PlayerCondition tests a boolean predicate against one player.
type PlayerCondition interface {
	CheckPlayer(playerID uuid.UUID, ctx *EffectContext) bool
	Text() string
}

type condAll struct{ conds []GameCondition }

// CondAll succeeds when every child condition succeeds.
func CondAll(conds ...GameCondition) GameCondition {
	return condAll{conds: slices.Clone(conds)}
}

func (c condAll) Text() string { return "all conditions hold" }
func (c condAll) Check(ctx *EffectContext) bool {
	for _, child := range c.conds {
		if !child.Check(ctx) {
			return false
		}
	}
	return true
}

type condObjectMatches struct {
	sel    ObjectSelector
	filter ObjectFilter
}

// CondObjectMatches tests whether any selected object matches filter.
func CondObjectMatches(sel ObjectSelector, filter ObjectFilter) GameCondition {
	return condObjectMatches{sel: sel, filter: filter}
}

func (c condObjectMatches) Text() string { return c.sel.Text() + " is " + c.filter.Text() }
func (c condObjectMatches) Check(ctx *EffectContext) bool {
	if ctx == nil || ctx.Game == nil {
		return false
	}
	ability := ctx.abilityContext()
	for _, id := range c.sel.Select(ctx) {
		obj := ctx.Game.LookupObject(id)
		if obj != nil && c.filter.Match(obj, ctx.Game, ability) {
			return true
		}
	}
	return false
}

type condSpellMatches struct {
	sel    ObjectSelector
	filter ObjectFilter
}

// CondSpellMatches tests whether any selected stack spell matches filter.
func CondSpellMatches(sel ObjectSelector, filter ObjectFilter) GameCondition {
	return condSpellMatches{sel: sel, filter: filter}
}

func (c condSpellMatches) Text() string { return c.sel.Text() + " is " + c.filter.Text() }
func (c condSpellMatches) Check(ctx *EffectContext) bool {
	if ctx == nil || ctx.Game == nil {
		return false
	}
	ability := ctx.abilityContext()
	for _, id := range c.sel.Select(ctx) {
		if spell := ctx.Game.findStackSpell(id); spell != nil && spell.Card != nil {
			view := stackObjectView{Card: spell.Card, object: spell}
			if c.filter.Match(view, ctx.Game, ability) {
				return true
			}
		}
	}
	return false
}

type condPlayerMatches struct {
	players PlayerSelector
	pred    PlayerCondition
}

// CondPlayerMatches tests whether any selected player satisfies pred.
func CondPlayerMatches(players PlayerSelector, pred PlayerCondition) GameCondition {
	return condPlayerMatches{players: players, pred: pred}
}

func (c condPlayerMatches) Text() string { return c.players.Text() + " " + c.pred.Text() }
func (c condPlayerMatches) Check(ctx *EffectContext) bool {
	if ctx == nil || ctx.Game == nil {
		return false
	}
	for _, pid := range c.players.Select(ctx) {
		if c.pred.CheckPlayer(pid, ctx) {
			return true
		}
	}
	return false
}

type condStep struct {
	check func(PhaseStep) bool
	label string
}

// CondStepIs tests whether the game is in the given step.
func CondStepIs(step PhaseStep) GameCondition {
	return condStep{
		check: func(cur PhaseStep) bool { return cur == step },
		label: "during " + step.String(),
	}
}

// CondBeforeAttackersDeclared tests whether the current step is before attackers are declared.
func CondBeforeAttackersDeclared() GameCondition {
	return condStep{
		check: func(cur PhaseStep) bool { return cur < DeclareAttackers },
		label: "before attackers are declared",
	}
}

// CondDuringCombat tests whether the game is in the combat phase.
func CondDuringCombat() GameCondition {
	return condStep{
		check: func(cur PhaseStep) bool { return cur >= BeginCombat && cur <= EndCombat },
		label: "during combat",
	}
}

// CondBeforeCombatDamage tests whether the current step is before combat damage.
func CondBeforeCombatDamage() GameCondition {
	return condStep{
		check: func(cur PhaseStep) bool { return cur < CombatDamage },
		label: "before the combat damage step",
	}
}

func (c condStep) Text() string { return c.label }
func (c condStep) Check(ctx *EffectContext) bool {
	if ctx == nil || ctx.Game == nil {
		return false
	}
	return c.check(ctx.Game.GetStep())
}

func compareInt(actual int, op string, target int) bool {
	switch op {
	case "EqualTo":
		return actual == target
	case "LessThan":
		return actual < target
	case "LessThanOrEqualTo":
		return actual <= target
	case "GreaterThan":
		return actual > target
	case "GreaterThanOrEqualTo":
		return actual >= target
	default:
		return false
	}
}

type playerMetricCompare struct {
	op    string
	val   ValueSource
	hand  bool
	label string
}

// PlayerLifeCompare compares a player's life total with val using op.
func PlayerLifeCompare(op string, val ValueSource) PlayerCondition {
	return playerMetricCompare{op: op, val: val, label: "life total"}
}

// PlayerHandSizeCompare compares a player's hand size with val using op.
func PlayerHandSizeCompare(op string, val ValueSource) PlayerCondition {
	return playerMetricCompare{op: op, val: val, hand: true, label: "cards in hand"}
}

func (c playerMetricCompare) Text() string { return c.label }
func (c playerMetricCompare) CheckPlayer(playerID uuid.UUID, ctx *EffectContext) bool {
	p := ctx.Game.GetPlayer(playerID)
	if p == nil {
		return false
	}
	actual := p.Life()
	if c.hand {
		actual = len(p.Hand())
	}
	return compareInt(actual, c.op, c.val.Resolve(ctx))
}

type playerControlsA struct{ filter ObjectFilter }

// PlayerControlsA tests whether the player controls a permanent matching filter.
func PlayerControlsA(filter ObjectFilter) PlayerCondition {
	return playerControlsA{filter: filter}
}

func (c playerControlsA) Text() string { return "controls a " + c.filter.Text() }
func (c playerControlsA) CheckPlayer(playerID uuid.UUID, ctx *EffectContext) bool {
	return ctx.Game.CountBattlefield(And(ControlledBy(playerID), c.filter), ctx.abilityContext()) > 0
}

type playerControlsMoreThan struct {
	other  PlayerSelector
	filter ObjectFilter
}

// PlayerControlsMoreThan tests whether the player controls more matching permanents than other.
func PlayerControlsMoreThan(other PlayerSelector, filter ObjectFilter) PlayerCondition {
	return playerControlsMoreThan{other: other, filter: filter}
}

func (c playerControlsMoreThan) Text() string {
	return "controls more " + c.filter.Text() + " than " + c.other.Text()
}
func (c playerControlsMoreThan) CheckPlayer(playerID uuid.UUID, ctx *EffectContext) bool {
	ability := ctx.abilityContext()
	mine := ctx.Game.CountBattlefield(And(ControlledBy(playerID), c.filter), ability)
	for _, otherID := range c.other.Select(ctx) {
		theirs := ctx.Game.CountBattlefield(And(ControlledBy(otherID), c.filter), ability)
		if mine > theirs {
			return true
		}
	}
	return false
}

type playerFlagCond int

const (
	playerFlagActiveTurn playerFlagCond = iota
	playerFlagUpkeep
	playerFlagAttacked
	playerFlagAttacking
	playerFlagDefending
)

// PlayerIsActiveTurn tests whether it is the player's turn.
func PlayerIsActiveTurn() PlayerCondition { return playerFlagActiveTurn }

// PlayerIsUpkeep tests whether it is the player's upkeep step.
func PlayerIsUpkeep() PlayerCondition { return playerFlagUpkeep }

// PlayerIsAttacked tests whether the player is currently being attacked.
func PlayerIsAttacked() PlayerCondition { return playerFlagAttacked }

// PlayerIsAttacking tests whether the player controls an attacking creature.
func PlayerIsAttacking() PlayerCondition { return playerFlagAttacking }

// PlayerIsDefending tests whether the player is the defending player in combat.
func PlayerIsDefending() PlayerCondition { return playerFlagDefending }

func (c playerFlagCond) Text() string { return "player state" }
func (c playerFlagCond) CheckPlayer(playerID uuid.UUID, ctx *EffectContext) bool {
	g := ctx.Game
	active := g.ActivePlayerObj()
	switch c {
	case playerFlagActiveTurn:
		return active != nil && active.PlayerID() == playerID
	case playerFlagUpkeep:
		return g.GetStep() == Upkeep && active != nil && active.PlayerID() == playerID
	case playerFlagAttacked:
		for _, grp := range g.CombatGroups() {
			if grp.DefenderID == playerID {
				return true
			}
		}
		return false
	case playerFlagAttacking:
		for _, grp := range g.CombatGroups() {
			if atk := g.FindPermanent(grp.AttackerID); atk != nil && atk.ControllerID() == playerID {
				return true
			}
		}
		return false
	case playerFlagDefending:
		step := g.GetStep()
		return step >= BeginCombat && step <= EndCombat && active != nil && active.PlayerID() != playerID
	default:
		return false
	}
}

type conditionalEffect struct {
	cond    GameCondition
	effects []Effect
}

// ConditionalEffect applies effects only when cond succeeds at resolution.
func ConditionalEffect(cond GameCondition, effects ...Effect) Effect {
	return &conditionalEffect{cond: cond, effects: slices.Clone(effects)}
}

func (e *conditionalEffect) Text() string { return "if " + e.cond.Text() }
func (e *conditionalEffect) Properties() EffectProperties {
	if len(e.effects) > 0 {
		return e.effects[0].Properties()
	}
	return EffectProperties{}
}
func (e *conditionalEffect) Apply(ctx *EffectContext) error {
	if !e.cond.Check(ctx) {
		return nil
	}
	for _, eff := range e.effects {
		if err := eff.Apply(ctx); err != nil {
			return err
		}
	}
	return nil
}

// ConditionalContinuousEffect applies inner only while cond succeeds.
func ConditionalContinuousEffect(cond GameCondition, inner ContinuousEffect) ContinuousEffect {
	return FuncContinuousEffect(inner.GetLayer(), inner.GetDuration(), func(g *Game, sourceID uuid.UUID) error {
		perm := g.FindPermanent(sourceID)
		if perm == nil {
			return nil
		}
		ctx := NewEffectContext(g, sourceID, perm.ControllerID(), nil)
		if !cond.Check(ctx) {
			return nil
		}
		return inner.Apply(ctx)
	})
}
