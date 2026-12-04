package mage

import (
	"fmt"
	"uuid"
)

type applyToRandomEffect struct {
	effect Effect
	label  string
	pick   func(*EffectContext) uuid.UUID
}

func (e *applyToRandomEffect) Text() string {
	return fmt.Sprintf("apply %s to %s", e.effect.Text(), e.label)
}

func (e *applyToRandomEffect) Properties() EffectProperties {
	return e.effect.Properties()
}

func (e *applyToRandomEffect) Apply(ctx *EffectContext) error {
	targetID := e.pick(ctx)
	if targetID == uuid.Nil() {
		return nil
	}
	return ctx.withIterationTargets([]uuid.UUID{targetID}, e.effect)
}

// ApplyToRandomPermanent creates an effect that applies effect to one random
// battlefield permanent matching filter. It does nothing when none match.
func ApplyToRandomPermanent(effect Effect, filter ObjectFilter) Effect {
	return &applyToRandomEffect{
		effect: effect,
		label:  "a random " + filter.Text(),
		pick: func(ctx *EffectContext) uuid.UUID {
			if permanent := ctx.Game.RandomPermanent(filter, ctx.abilityContext()); permanent != nil {
				return permanent.ID()
			}
			return uuid.Nil()
		},
	}
}

// ApplyToRandomSpellOrPermanent creates an effect that applies effect to one
// random spell on the stack or permanent on the battlefield. It does nothing
// when neither kind of object exists.
func ApplyToRandomSpellOrPermanent(effect Effect) Effect {
	return &applyToRandomEffect{
		effect: effect,
		label:  "a random spell or permanent",
		pick: func(ctx *EffectContext) uuid.UUID {
			return ctx.Game.RandomSpellOrPermanent()
		},
	}
}

// ApplyToRandomPlayer creates an effect that applies effect to one random
// player. It does nothing when the game has no players.
func ApplyToRandomPlayer(effect Effect) Effect {
	return &applyToRandomEffect{
		effect: effect,
		label:  "a random player",
		pick: func(ctx *EffectContext) uuid.UUID {
			if player := ctx.Game.RandomPlayer(); player != nil {
				return player.PlayerID()
			}
			return uuid.Nil()
		},
	}
}

// ApplyToRandomDamageTarget creates an effect that applies effect to one
// random creature or player. It does nothing when no candidate exists.
func ApplyToRandomDamageTarget(effect Effect) Effect {
	return &applyToRandomEffect{
		effect: effect,
		label:  "a random creature or player",
		pick: func(ctx *EffectContext) uuid.UUID {
			return ctx.Game.RandomDamageTarget()
		},
	}
}

type setSourceChosenColorAtRandomEffect struct{}

// SetSourceChosenColorAtRandom creates an effect that stores a random color in
// the source permanent's ChosenColor field.
func SetSourceChosenColorAtRandom() Effect { return &setSourceChosenColorAtRandomEffect{} }

func (*setSourceChosenColorAtRandomEffect) Text() string { return "choose a random color" }
func (*setSourceChosenColorAtRandomEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (*setSourceChosenColorAtRandomEffect) Apply(ctx *EffectContext) error {
	source := ctx.Game.MutablePermanent(ctx.SourceID)
	if source == nil {
		return nil
	}
	color := ctx.Game.RandomColor()
	if source.ChosenColor != color {
		source.ChosenColor = color
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

type changeSourceToRandomColorEffect struct{}

// ChangeSourceToRandomColor creates an effect that permanently changes the
// source permanent to one random color.
func ChangeSourceToRandomColor() Effect { return &changeSourceToRandomColorEffect{} }

func (*changeSourceToRandomColorEffect) Text() string {
	return "becomes a random color permanently"
}
func (*changeSourceToRandomColorEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (*changeSourceToRandomColorEffect) Apply(ctx *EffectContext) error {
	if ctx.Game.FindPermanent(ctx.SourceID) == nil {
		return nil
	}
	return ctx.withIterationTargets([]uuid.UUID{ctx.SourceID}, ChangeColorEffect(ctx.Game.RandomColor()))
}
