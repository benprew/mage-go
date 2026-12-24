package mage

import (
	"maps"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Clone creates an independent simulation branch with the same object IDs.
// Definitions are shared. Mutable card and game state is private.
// Interactive callbacks are cleared, and players
// use SearchPlayer to make choices without user input.
func (g *Game) Clone() *Game {
	return newGameCloneContextForGame(g).game(g)
}

func (ctx *gameCloneContext) game(g *Game) *Game {
	if g == nil {
		return nil
	}
	if cloned, ok := ctx.games[g]; ok {
		return cloned
	}
	c := &Game{
		anteEnabled: g.anteEnabled,
		anteSettled: g.anteSettled,
		stopped:     g.stopped,
	}
	if ctx.games == nil {
		ctx.games = make(map[*Game]*Game)
	}
	ctx.games[g] = c
	c.abilityActivations = maps.Clone(g.abilityActivations)
	c.abilityZoneIncarnations = maps.Clone(g.abilityZoneIncarnations)
	c.turns = g.turns.Clone()
	c.zones = g.zones.clone(ctx)
	c.resolution = g.resolution.clone(ctx)
	c.trackers = g.trackers.Clone()
	c.random = g.random.Clone()
	c.triggers = g.triggers.clone(ctx)
	c.mana = g.mana.Clone()
	c.damage = g.damage.Clone()
	c.originalOwners = cloneNonNilMap(g.originalOwners)
	c.anteResult = slices.Clone(g.anteResult)

	// Deep copy players, wrapping in SearchPlayer for non-interactive choices.
	c.players = make([]Player, len(g.players))
	for i, p := range g.players {
		c.players[i] = ctx.player(p)
	}
	c.attachPlayerRandomSources()

	// Deep copy stack.
	c.stack = ctx.stack(g.stack)

	// Deep copy combat.
	c.combat = cloneCombat(g.combat)

	// Deep copy effect manager.
	c.effects = ctx.effectManager(g.effects)

	c.customState = cloneCustomState(g.customState)

	// Interactive callbacks are nil'd — search clones don't call back to UI.
	// OnPriority, AfterPriorityAction, BeforeStackResolve all remain nil.

	return c
}

// player copies player state and uses automatic choices.
func (ctx *gameCloneContext) player(p Player) *SearchPlayer {
	if sp, ok := p.(*SearchPlayer); ok {
		return NewSearchPlayer(ctx.basePlayer(sp.BasePlayer))
	}
	if bp, ok := p.(*BasePlayer); ok {
		return NewSearchPlayer(ctx.basePlayer(bp))
	}
	return NewSearchPlayer(ctx.playerFromInterface(p))
}

func (ctx *gameCloneContext) basePlayer(bp *BasePlayer) *BasePlayer {
	return ctx.clonePlayerState(bp, bp.lost)
}

func (ctx *gameCloneContext) playerFromInterface(p Player) *BasePlayer {
	lost := false
	if loss, ok := p.(interface{ hasLost() bool }); ok {
		lost = loss.hasLost()
	} else if !p.IsAlive() && p.Life() > 0 {
		lost = true
	}
	return ctx.clonePlayerState(p, lost)
}

func (ctx *gameCloneContext) clonePlayerState(p Player, lost bool) *BasePlayer {
	clone := &BasePlayer{
		id:              p.PlayerID(),
		name:            p.Name(),
		life:            p.Life(),
		lost:            lost,
		drewFromEmpty:   p.DrewFromEmpty(),
		lastDrawnCardID: p.LastDrawnCardID(),
		poisonCounters:  p.PoisonCounters(),
		manaPool:        NewManaPool(),
		hand:            ctx.cardList(p.Hand()),
		graveyard:       ctx.cardList(p.Graveyard()),
		library:         ctx.cardList(p.Library()),
		ante:            ctx.cardList(p.Ante()),
	}
	pool := p.ManaPool()
	clone.manaPool.RestorePool(pool.SnapshotPool())
	if len(pool.ManaConversions) > 0 {
		clone.manaPool.ManaConversions = maps.Clone(pool.ManaConversions)
	}
	return clone
}

// clonePermanentInto copies permanent state and shares card and ability references.
// A game clone or LKI snapshot must copy those references with its clone context.
func clonePermanentInto(dst, src *Permanent) {
	*dst = Permanent{
		Card:                       src.Card, // shared
		incarnationID:              src.incarnationID,
		computedController:         src.computedController,
		baseController:             src.baseController,
		Tapped:                     src.Tapped,
		PhasedOut:                  src.PhasedOut,
		PhasedOutIndirectly:        src.PhasedOutIndirectly,
		PhasedOutUntilSourceLeaves: src.PhasedOutUntilSourceLeaves,
		Damage:                     src.Damage,
		deathtouchDamage:           src.deathtouchDamage,
		worldSince:                 src.worldSince,
		AttachedTo:                 src.AttachedTo,
		IsToken:                    src.IsToken,
		FaceDown:                   src.FaceDown,
		Flipped:                    src.Flipped,
		ChosenColor:                src.ChosenColor,
		ChosenPlayer:               src.ChosenPlayer,
		ChosenSubtype:              src.ChosenSubtype,
		ControlledPermanent:        src.ControlledPermanent,
		turnControlGained:          src.turnControlGained,
		StoredValue:                src.StoredValue,
		CreatedBy:                  src.CreatedBy,
		printedAbilitiesSuppressed: src.printedAbilitiesSuppressed,
		powerBonus:                 src.powerBonus,
		toughBonus:                 src.toughBonus,
		Counters:                   src.Counters, // fixed-size array: value copy
		baseAttrs:                  src.baseAttrs,
		printedAbilityAttrs:        src.printedAbilityAttrs,
		grantedAttrs:               src.grantedAttrs,
	}
	for family := range subtypeFamilyCount {
		dst.subtypeFamilyOverrideSet[family] = src.subtypeFamilyOverrideSet[family]
		dst.subtypeFamilyOverrides[family] = slices.Clone(src.subtypeFamilyOverrides[family])
		dst.subtypeFamilyAdditions[family] = slices.Clone(src.subtypeFamilyAdditions[family])
	}
	// Deep copy attachments.
	if len(src.Attachments) > 0 {
		dst.Attachments = slices.Clone(src.Attachments)
	}
	// A full slice expression prevents append from changing the source slice.
	if n := len(src.RuntimeAbilities); n > 0 {
		dst.RuntimeAbilities = src.RuntimeAbilities[:n:n]
	}
	// Deep copy subtype override.
	if len(src.SubTypeOverride) > 0 {
		dst.SubTypeOverride = slices.Clone(src.SubTypeOverride)
	}
	if len(src.SubTypeAdditions) > 0 {
		dst.SubTypeAdditions = slices.Clone(src.SubTypeAdditions)
	}
	// Deep copy BasePTOverride if non-nil (it's a *[2]int).
	if src.BasePTOverride != nil {
		v := *src.BasePTOverride
		dst.BasePTOverride = &v
	}
	// Deep copy ColorOverride if non-nil.
	if src.ColorOverride != nil {
		colors := slices.Clone(*src.ColorOverride)
		dst.ColorOverride = &colors
	}
}

// stack copies stack objects through the same clone context.
func (ctx *gameCloneContext) stack(s *Stack) *Stack {
	if s == nil {
		return NewStack()
	}
	clone := &Stack{}
	if len(s.objects) > 0 {
		clone.objects = make([]*StackObject, len(s.objects))
		for i, obj := range s.objects {
			clone.objects[i] = ctx.stackObject(obj)
		}
	}
	return clone
}

// cloneStackObject deep copies a StackObject.
func cloneStackObject(obj *StackObject) *StackObject {
	return newGameCloneContext().stackObject(obj)
}

func cloneStackObjectBase(obj *StackObject) *StackObject {
	clone := &StackObject{
		stateKey:                obj.stateKey,
		ExileOnLeaveStack:       obj.ExileOnLeaveStack,
		BuybackPaid:             obj.BuybackPaid,
		ID:                      obj.ID,
		Controller:              obj.Controller,
		SourceID:                obj.SourceID,
		SourceIncarnation:       obj.SourceIncarnation,
		IsAbility:               obj.IsAbility,
		XValue:                  obj.XValue,
		ModeChoice:              obj.ModeChoice,
		EventAmount:             obj.EventAmount,
		EventSourceID:           obj.EventSourceID,
		damageTotal:             obj.damageTotal,
		counterTotal:            obj.counterTotal,
		IsCopy:                  obj.IsCopy,
		CastZone:                obj.CastZone,
		FlashSacrifice:          obj.FlashSacrifice,
		TargetGroups:            cloneTargetGroups(obj.TargetGroups),
		RememberedObjects:       slices.Clone(obj.RememberedObjects),
		rememberedZones:         maps.Clone(obj.rememberedZones),
		rememberedIncarnations:  maps.Clone(obj.rememberedIncarnations),
		declaredTargets:         obj.declaredTargets,
		interveningSourceFilter: obj.interveningSourceFilter,
		interveningCondition:    obj.interveningCondition,
		Effects:                 slices.Clone(obj.Effects),
		Targets:                 slices.Clone(obj.Targets),
		TargetSpecs:             slices.Clone(obj.TargetSpecs),
		DamageDistribution:      maps.Clone(obj.DamageDistribution),
		CounterDistribution:     maps.Clone(obj.CounterDistribution),
		TargetIncarnations:      maps.Clone(obj.TargetIncarnations),
		TargetZones:             maps.Clone(obj.TargetZones),
		ModalTargets:            cloneTargetGroups(obj.ModalTargets),
	}
	if obj.ColorOverride != nil {
		colors := slices.Clone(*obj.ColorOverride)
		clone.ColorOverride = &colors
	}
	return clone
}

func (ctx *gameCloneContext) stackObject(obj *StackObject) *StackObject {
	clone := cloneStackObjectBase(obj)
	clone.Card = ctx.card(obj.Card)
	clone.TargetSource = ctx.card(obj.TargetSource)
	clone.CastContext = ctx.castContext(obj.CastContext)
	clone.TriggerEvent = ctx.event(obj.TriggerEvent)
	return clone
}

// cloneCombat deep copies the Combat struct.
func cloneCombat(c *Combat) *Combat {
	if c == nil {
		return nil
	}
	clone := &Combat{
		Attackers:     cloneNonNilMap(c.Attackers),
		FirstStruck:   cloneNonNilMap(c.FirstStruck),
		AttackedAlone: c.AttackedAlone,
		BlockedAlone:  c.BlockedAlone,
	}
	if len(c.Groups) > 0 {
		clone.Groups = make([]*CombatGroup, len(c.Groups))
		for i, g := range c.Groups {
			cg := &CombatGroup{
				AttackerID:             g.AttackerID,
				DefenderID:             g.DefenderID,
				Blocked:                g.Blocked,
				soleBlockerWhenBlocked: g.soleBlockerWhenBlocked,
				BlockerIDs:             slices.Clone(g.BlockerIDs),
			}
			clone.Groups[i] = cg
		}
	}
	clone.Bands = cloneSliceMap(c.Bands)
	return clone
}

// effectManager copies effect state and preserves definition references.
func (ctx *gameCloneContext) effectManager(em *EffectManager) *EffectManager {
	clone := &EffectManager{
		attrDeltas:                 make(map[uuid.UUID]map[Attr]int),
		blockPairRestrictions:      cloneNestedMap(em.blockPairRestrictions),
		minBlockers:                cloneNonNilMap(em.minBlockers),
		cantBeBlockedExceptByRules: cloneSliceMapOrNil(em.cantBeBlockedExceptByRules),
		canBlockOnlyRules:          cloneSliceMapOrNil(em.canBlockOnlyRules),
		attackCosts:                cloneSliceMapOrNil(em.attackCosts),
	}
	// Active effects retain private bindings and execution state.
	if len(em.effects) > 0 {
		clone.effects = make([]*activeContinuousEffect, len(em.effects))
		for i, e := range em.effects {
			copied := *e
			clone.effects[i] = &copied
		}
	}
	// Deep copy replacement effects (they hold mutable state).
	clone.replacements = cloneReplacementSlice(em.replacements)
	clone.cycleReplacements = cloneReplacementSlice(em.cycleReplacements)
	clone.Rules = em.Rules.Clone()
	return clone
}

// cloneReplacementSlice deep copies a slice of ReplacementEffect using Clone().
func cloneReplacementSlice(src []ReplacementEffect) []ReplacementEffect {
	if len(src) == 0 {
		return nil
	}
	dst := make([]ReplacementEffect, len(src))
	for i, r := range src {
		dst[i] = r.Clone()
	}
	return dst
}

// --- Map clone helpers ---

func cloneNonNilMap[K comparable, V any](src map[K]V) map[K]V {
	if src == nil {
		return make(map[K]V)
	}
	return maps.Clone(src)
}

func cloneNestedMap[K1, K2 comparable, V any](src map[K1]map[K2]V) map[K1]map[K2]V {
	if src == nil {
		return make(map[K1]map[K2]V)
	}
	dst := make(map[K1]map[K2]V, len(src))
	for k, inner := range src {
		dst[k] = cloneNonNilMap(inner)
	}
	return dst
}

func cloneNestedMapOrNil[K1, K2 comparable, V any](src map[K1]map[K2]V) map[K1]map[K2]V {
	if len(src) == 0 {
		return nil
	}
	return cloneNestedMap(src)
}

func cloneSliceMap[K comparable, E any](src map[K][]E) map[K][]E {
	if src == nil {
		return make(map[K][]E)
	}
	dst := make(map[K][]E, len(src))
	for k, v := range src {
		dst[k] = slices.Clone(v)
	}
	return dst
}

func cloneSliceMapOrNil[K comparable, E any](src map[K][]E) map[K][]E {
	if len(src) == 0 {
		return nil
	}
	return cloneSliceMap(src)
}

func cloneCustomState(src map[string]any) map[string]any {
	if src == nil {
		return make(map[string]any)
	}
	dst := make(map[string]any, len(src))
	for k, v := range src {
		if st, ok := v.(cloneableCustomState); ok {
			dst[k] = st.cloneCustomState()
			continue
		}
		dst[k] = v
	}
	return dst
}

type cloneableCustomState interface {
	cloneCustomState() any
}

func cloneParadigmState(src *paradigmState) *paradigmState {
	if src == nil {
		return nil
	}
	return &paradigmState{
		Resolved:            cloneNestedMap(src.Resolved),
		ExiledIDs:           cloneNestedMap(src.ExiledIDs),
		RecurringRegistered: cloneNestedMap(src.RecurringRegistered),
	}
}
