package mage

import (
	"fmt"
	. "github.com/benprew/mage-go/pkg/mage/core"
	"uuid"
)

// EffectContext carries runtime state through a pipeline of effects. It is
// constructed by ApplyEffect (or pipeline steps) and threaded through executor
// dispatch so intermediate values (snapshotted permanent properties, chosen
// IDs, etc.) can flow between steps without closures.
type EffectContext struct {
	RememberedObjects []uuid.UUID
	continuous        *activeContinuousEffect
	latchExpiration   bool
	SourceCard        *Card
	SourcePerm        *Permanent
	ModesChosen       []int
	TargetGroups      [][]uuid.UUID
	TriggerEvent      *GameEvent
	declaredTargets   bool

	XValue     int
	Game       *Game
	SourceID   uuid.UUID
	Controller uuid.UUID
	Targets    []uuid.UUID
	Vars       map[string]any

	// DamageDistribution is set when the resolving stack object carries a
	// pre-chosen damage distribution (divided-damage spells/abilities).
	DamageDistribution map[uuid.UUID]int

	// CounterDistribution is set when the resolving stack object carries a
	// cast-time random counter assignment.
	CounterDistribution map[uuid.UUID]int
}

func (ctx *EffectContext) abilityContext() AbilityContext {
	ability := AbilityContext{SourceID: ctx.SourceID, Controller: ctx.Controller}
	if ctx.SourcePerm != nil {
		ability.sourceIncarnation = ctx.SourcePerm.incarnationID
	}
	return ability
}

// SetInt stores an integer variable in the context.
func (ctx *EffectContext) SetInt(name string, val int) {
	if ctx.Vars == nil {
		ctx.Vars = make(map[string]any)
	}
	ctx.Vars[name] = val
}

// GetInt retrieves an integer variable. Panics if the variable is missing or
// not an int — this is a programming error in the effect definition, and should
// be caught during testing.
func (ctx *EffectContext) GetInt(name string) int {
	v, ok := ctx.Vars[name]
	if !ok {
		panic(fmt.Sprintf("EffectContext: missing int variable %q", name))
	}
	n, ok := v.(int)
	if !ok {
		panic(fmt.Sprintf("EffectContext: variable %q is %T, not int", name, v))
	}
	return n
}

// SetUUID stores a UUID variable in the context.
func (ctx *EffectContext) SetUUID(name string, val uuid.UUID) {
	if ctx.Vars == nil {
		ctx.Vars = make(map[string]any)
	}
	ctx.Vars[name] = val
}

// GetUUID retrieves a UUID variable. Panics on missing or wrong type.
func (ctx *EffectContext) GetUUID(name string) uuid.UUID {
	v, ok := ctx.Vars[name]
	if !ok {
		panic(fmt.Sprintf("EffectContext: missing UUID variable %q", name))
	}
	id, ok := v.(uuid.UUID)
	if !ok {
		panic(fmt.Sprintf("EffectContext: variable %q is %T, not uuid.UUID", name, v))
	}
	return id
}

// TryGetUUID retrieves a UUID variable, returning uuid.Nil() if missing.
func (ctx *EffectContext) TryGetUUID(name string) uuid.UUID {
	v, ok := ctx.Vars[name]
	if !ok {
		return uuid.Nil()
	}
	id, ok := v.(uuid.UUID)
	if !ok {
		return uuid.Nil()
	}
	return id
}

// SetBool stores a boolean variable in the context.
func (ctx *EffectContext) SetBool(name string, val bool) {
	if ctx.Vars == nil {
		ctx.Vars = make(map[string]any)
	}
	ctx.Vars[name] = val
}

// GetBool retrieves a boolean variable. Returns false if missing.
func (ctx *EffectContext) GetBool(name string) bool {
	v, ok := ctx.Vars[name]
	if !ok {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		return false
	}
	return b
}

// NewEffectContext captures the execution values for an effect query.
func NewEffectContext(g *Game, sourceID, controller uuid.UUID, targets []uuid.UUID) *EffectContext {
	ctx := &EffectContext{Game: g, SourceID: sourceID, Controller: controller, Targets: targets}
	if g != nil {
		ctx.XValue = g.XValue()
		if sourceID != uuid.Nil() {
			ctx.SourcePerm = g.FindPermanent(sourceID)
			if g.resolution.resolvingSourceID == sourceID {
				ctx.SourcePerm = g.ResolvingSourcePermanent(sourceID)
				if ctx.SourcePerm == nil && g.resolution.resolvingSourceIncarnation != uuid.Nil() {
					if lki := g.zones.lkiForIncarnation(sourceID, g.resolution.resolvingSourceIncarnation); lki != nil {
						ctx.SourcePerm = lki.Snapshot
					}
				}
			}
			if ctx.SourcePerm != nil {
				ctx.SourceCard = ctx.SourcePerm.Card
			} else {
				ctx.SourceCard = g.FindCardAnywhere(sourceID)
			}
		}
	}
	return ctx
}
