package mage

import (
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// LifeGainModifierFn rewrites the proposed life-gain amount for a given
// gaining player.
type LifeGainModifierFn func(g *Game, gainingPlayerID uuid.UUID, amount int) int

type lifeGainModifierReplacement struct {
	replacementBase
	fn LifeGainModifierFn
}

func (r *lifeGainModifierReplacement) Matches(a Action, g GameReader) bool {
	act, ok := a.(*LifeGainAction)
	if !ok || act.Amount() <= 0 || r.fn == nil {
		return false
	}
	game, ok := g.(*Game)
	if !ok {
		return false
	}
	return r.fn(game, act.PlayerID(), act.Amount()) != act.Amount()
}

func (r *lifeGainModifierReplacement) Replace(a Action, g *Game) Action {
	act := a.(*LifeGainAction)
	next := r.fn(g, act.PlayerID(), act.Amount())
	if next <= 0 {
		return nil
	}
	return act.WithAmount(next)
}

func (r *lifeGainModifierReplacement) IsActive(g GameReader) bool {
	return g.FindPermanent(r.sourceID) != nil
}

func (r *lifeGainModifierReplacement) Clone() ReplacementEffect {
	cp := *r
	return &cp
}

// AddLifeGainModifier registers a life-gain-amount replacement scoped to the
// given source permanent. It clears when the source leaves the battlefield.
func (g *Game) AddLifeGainModifier(sourceID uuid.UUID, fn LifeGainModifierFn) {
	if fn == nil {
		return
	}
	g.effects.AddReplacement(&lifeGainModifierReplacement{
		sourceID: sourceID,
		duration: WhileOnBattlefield,
		fn:       fn,
	})
}

// LifeGainModifierFactory builds a per-instance LifeGainModifierFn given the
// source permanent's ID and current controller.
type LifeGainModifierFactory func(sourceID, controllerID uuid.UUID) LifeGainModifierFn

// WithLifeGainReplacement registers a static life-gain replacement effect on
// this permanent (CR 614.6, CR 616.1).
func WithLifeGainReplacement(factory LifeGainModifierFactory) CardOption {
	return WithStaticAbility(FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		fn := factory(sourceID, src.ControllerID())
		if fn == nil {
			return nil
		}
		g.effects.AddCycleReplacement(&lifeGainModifierReplacement{
			sourceID: sourceID,
			duration: WhileOnBattlefield,
			fn:       fn,
		})
		return nil
	}))
}

// DoubleLifeGainForController is a LifeGainModifierFactory for
// "If you would gain life, you gain twice that much life instead."
func DoubleLifeGainForController(_, controllerID uuid.UUID) LifeGainModifierFn {
	return func(_ *Game, gainingID uuid.UUID, amount int) int {
		if gainingID == controllerID {
			return amount * 2
		}
		return amount
	}
}

// ApplyLifeGainModifiers runs registered life-gain replacement effects on the
// proposed amount and returns the resulting life-gain amount.
func (g *Game) ApplyLifeGainModifiers(gainingPlayerID uuid.UUID, amount int) int {
	if amount <= 0 {
		return amount
	}
	result := g.effects.ApplyReplacements(NewLifeGainAction(uuid.Nil(), gainingPlayerID, amount), g)
	if lga, ok := result.(*LifeGainAction); ok {
		return lga.Amount()
	}
	return 0
}
