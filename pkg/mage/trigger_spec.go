package mage

import (
	"slices"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// TriggerSpec tests an event without storing an ability binding.
type TriggerSpec interface {
	MatchesEventType(EventType) bool
	MatchesEvent(*GameEvent, AbilityContext, GameReader) bool
}

type eventTriggerSpec struct {
	event    EventType
	from, to Zone
	objects  ObjectFilter
	players  PlayerSelector
	spell    bool
}

func (s eventTriggerSpec) MatchesEventType(t EventType) bool { return t == s.event }
func (s eventTriggerSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || !s.MatchesEventType(evt.Type) {
		return false
	}
	if s.event == EvtZoneChange && ((s.from != ZoneAny && evt.FromZone != s.from) || (s.to != ZoneAny && evt.ToZone != s.to)) {
		return false
	}
	if s.players != nil && !slices.Contains(s.players.Select(filterEffectContext(ctx, g)), evt.PlayerID) {
		return false
	}
	if s.event == EvtUpkeep || s.event == EvtDrawStep || s.event == EvtEndStep {
		return true
	}
	if s.spell {
		return s.objects.Match(spellViewForCastEvent(evt, g), g, ctx)
	}
	object := g.LookupObject(evt.SourceID)

	return s.objects.Match(object, g, ctx)
}

// WhenPermanentEntersBattlefield tests the object after entry.
func WhenPermanentEntersBattlefield(filter ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtZoneChange, from: ZoneAny, to: ZoneBattlefield, objects: filter}
}

// WhenPermanentDies tests the object before it leaves the battlefield.
func WhenPermanentDies(filter ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtZoneChange, from: ZoneBattlefield, to: ZoneGraveyard, objects: filter}
}

// WhenPermanentLeavesBattlefield tests the object before it leaves.
func WhenPermanentLeavesBattlefield(filter ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtZoneChange, from: ZoneBattlefield, to: ZoneAny, objects: filter}
}

// WhenCreatureAttacks tests each declared attacking creature.
func WhenCreatureAttacks(filter ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtDeclaredAttacker, objects: ObjectAnd(IsCardType(TypeCreature), filter)}
}

type creatureBlocksSpec struct {
	filter ObjectFilter
}

func (s creatureBlocksSpec) MatchesEventType(t EventType) bool { return t == EvtDeclaredBlocker }
func (s creatureBlocksSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtDeclaredBlocker || !evt.Flag {
		return false
	}
	return ObjectAnd(IsCardType(TypeCreature), s.filter).Match(g.LookupObject(evt.SourceID), g, ctx)
}

// WhenCreatureBlocks tests once per combat when a matching creature blocks (CR 509.3a).
func WhenCreatureBlocks(filter ObjectFilter) TriggerSpec {
	return creatureBlocksSpec{filter: filter}
}

type sourceCombatStateSpec struct {
	filter    ObjectFilter
	unblocked bool
}

func (s sourceCombatStateSpec) MatchesEventType(t EventType) bool { return t == EvtBlockersDecl }
func (s sourceCombatStateSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtBlockersDecl || !g.IsAttackingInCombat(ctx.SourceID) {
		return false
	}
	group := g.CombatGroupFor(ctx.SourceID)
	if group == nil || group.Blocked == s.unblocked {
		return false
	}
	return s.filter.Match(g.LookupObject(ctx.SourceID), g, ctx)
}

// WhenSourceBecomesBlocked tests once per combat when the source becomes blocked.
func WhenSourceBecomesBlocked(filter ObjectFilter) TriggerSpec {
	return sourceCombatStateSpec{filter: filter}
}

// WhenSourceAttacksAndIsntBlocked tests once per combat when the source attacks and is not blocked.
func WhenSourceAttacksAndIsntBlocked(filter ObjectFilter) TriggerSpec {
	return sourceCombatStateSpec{filter: filter, unblocked: true}
}

type blockPairSpec struct {
	blocker  ObjectFilter
	attacker ObjectFilter
}

func (s blockPairSpec) MatchesEventType(t EventType) bool { return t == EvtDeclaredBlocker }
func (s blockPairSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtDeclaredBlocker {
		return false
	}
	return s.blocker.Match(g.LookupObject(evt.SourceID), g, ctx) &&
		s.attacker.Match(g.LookupObject(evt.TargetID), g, ctx)
}

// WhenCreatureBlocksPair tests each blocker-attacker pair as blockers are declared.
func WhenCreatureBlocksPair(blockerFilter, attackerFilter ObjectFilter) TriggerSpec {
	return blockPairSpec{blocker: blockerFilter, attacker: attackerFilter}
}

type permanentTargetEventSpec struct {
	event  EventType
	filter ObjectFilter
	damage bool
}

func (s permanentTargetEventSpec) MatchesEventType(t EventType) bool { return t == s.event }
func (s permanentTargetEventSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != s.event {
		return false
	}
	if s.damage && evt.Amount <= 0 {
		return false
	}
	if g.GetPlayer(evt.TargetID) != nil {
		return false
	}
	return s.filter.Match(g.LookupObject(evt.TargetID), g, ctx)
}

// WhenPermanentBecomesTarget tests when a matching permanent becomes the target of a spell or ability.
func WhenPermanentBecomesTarget(filter ObjectFilter) TriggerSpec {
	return permanentTargetEventSpec{event: EvtBecomesTarget, filter: filter}
}

// WhenPermanentIsDealtDamage tests when a matching permanent is dealt damage.
func WhenPermanentIsDealtDamage(filter ObjectFilter) TriggerSpec {
	return permanentTargetEventSpec{event: EvtDamageDealt, filter: filter, damage: true}
}

type permanentPutIntoGraveyardSpec struct {
	objects ObjectFilter
	owners  PlayerSelector
}

func (s permanentPutIntoGraveyardSpec) MatchesEventType(t EventType) bool { return t == EvtZoneChange }
func (s permanentPutIntoGraveyardSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtZoneChange || evt.FromZone != ZoneBattlefield || evt.ToZone != ZoneGraveyard {
		return false
	}
	obj := g.LookupObject(evt.SourceID)
	if obj == nil || !s.objects.Match(obj, g, ctx) {
		return false
	}
	if s.owners == nil {
		return true
	}
	return slices.Contains(s.owners.Select(filterEffectContext(ctx, g)), obj.ViewOwner())
}

// WhenPermanentPutIntoGraveyard tests when a matching permanent is put into a matching player's graveyard from the battlefield.
func WhenPermanentPutIntoGraveyard(filter ObjectFilter, owners PlayerSelector) TriggerSpec {
	return permanentPutIntoGraveyardSpec{objects: filter, owners: owners}
}

type damageToPlayerTriggerSpec struct {
	objects    ObjectFilter
	players    PlayerSelector
	combatOnly bool
}

func (s damageToPlayerTriggerSpec) MatchesEventType(t EventType) bool { return t == EvtDamageDealt }
func (s damageToPlayerTriggerSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtDamageDealt || evt.Amount <= 0 {
		return false
	}
	if s.combatOnly && !evt.Flag {
		return false
	}
	if g.GetPlayer(evt.TargetID) == nil {
		return false
	}
	if s.players != nil && !slices.Contains(s.players.Select(filterEffectContext(ctx, g)), evt.TargetID) {
		return false
	}
	return s.objects.Match(g.LookupObject(evt.SourceID), g, ctx)
}

// WhenPermanentDealsDamageToPlayer tests damage dealt by a matching permanent to a matching player.
func WhenPermanentDealsDamageToPlayer(filter ObjectFilter, player PlayerSelector, combatOnly bool) TriggerSpec {
	return damageToPlayerTriggerSpec{objects: filter, players: player, combatOnly: combatOnly}
}

// WhenPlayerCastsSpell tests the caster and the spell.
func WhenPlayerCastsSpell(player PlayerSelector, spell ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtSpellCast, players: player, objects: spell, spell: true}
}

// AtBeginningOfUpkeep tests the active player at upkeep.
func AtBeginningOfUpkeep(player PlayerSelector) TriggerSpec {
	return eventTriggerSpec{event: EvtUpkeep, players: player}
}

// AtBeginningOfDrawStep tests the active player at the draw step.
func AtBeginningOfDrawStep(player PlayerSelector) TriggerSpec {
	return eventTriggerSpec{event: EvtDrawStep, players: player}
}

// AtBeginningOfEndStep tests the active player at the end step.
func AtBeginningOfEndStep(player PlayerSelector) TriggerSpec {
	return eventTriggerSpec{event: EvtEndStep, players: player}
}

// WhenLandPlayed tests when a matching player plays a matching land.
func WhenLandPlayed(players PlayerSelector, filter ObjectFilter) TriggerSpec {
	return eventTriggerSpec{event: EvtLandPlayed, players: players, objects: filter}
}

type orTriggerSpec struct{ specs []TriggerSpec }

// TriggerOr matches an event if any child specification matches it.
func TriggerOr(specs ...TriggerSpec) TriggerSpec { return orTriggerSpec{specs: slices.Clone(specs)} }
func (s orTriggerSpec) MatchesEventType(t EventType) bool {
	for _, child := range s.specs {
		if child.MatchesEventType(t) {
			return true
		}
	}
	return false
}
func (s orTriggerSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	for _, child := range s.specs {
		if child.MatchesEvent(evt, ctx, g) {
			return true
		}
	}
	return false
}

// NewTriggeredAbility combines an event specification with effects and targets.
func NewTriggeredAbility(spec TriggerSpec, parts ...any) *GenericTriggered {
	if spec == nil {
		panic("mage: nil trigger specification")
	}
	action := NewAction(ActionSpell, actionPartsToOptions(parts...)...)
	trigger := NewTriggered(0, false, action.effects...)
	trigger.spec = spec
	trigger.targets = action.targets
	return trigger
}
