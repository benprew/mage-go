package mage

import (
	"fmt"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// TriggeredAbility checks events and produces effects.
type TriggeredAbility interface {
	Ability
	CheckEventType(EventType) bool
	CheckTrigger(*GameEvent, AbilityContext, GameReader) bool
	IsOptional() bool
	Effects() []Effect
	Targets() []Target
	// TriggerSourceZone reports the zone the source must be in for this
	// ability to listen for events. Defaults to ZoneBattlefield. Override
	// (e.g. via FromGraveyard) for cards whose triggers function in another
	// zone, like Nether Shadow.
	TriggerSourceZone() Zone
	// IsStateTrigger reports whether this is a state-triggered ability
	// (CR 603.8): one whose condition is checked alongside state-based
	// actions, not in response to events. State triggers fire once per
	// false→true transition of the condition.
	IsStateTrigger() bool
}

// TriggerCondition is a predicate that determines whether a triggered ability
// should fire for a given event. It receives the event, a read-only game view,
// the source permanent's ID, and the controller's ID. Return true to trigger.
// A nil condition always triggers.
type TriggerCondition func(evt *GameEvent, g GameReader, sourceID, controllerID uuid.UUID) bool

// GenericTriggered is a universal triggered ability that replaces bespoke trigger
// types. It listens for a single EventType and applies an optional condition
// function to decide whether to fire. All existing trigger constructors
// (AttacksTrigger, BeginningOfUpkeepTrigger, etc.) are thin wrappers that
// create a GenericTriggered with the appropriate condition.
//
// Most triggered abilities function only while the source is on the battlefield
// (CR 113.6). For abilities that function while the source is in another zone
// — e.g. Pia Nalaar's "at the beginning of your end step ... return ~ from your
// graveyard to the battlefield" — set the active zone via [GenericTriggered.InZone]
// or use [WhileInZoneTrigger]. The zone list defaults to [ZoneBattlefield] so
// existing behavior is preserved.
type GenericTriggered struct {
	attribute Attr
	BaseAbility
	spec                    TriggerSpec
	eventType               EventType
	sourceZone              Zone
	Optional                bool
	Condition               TriggerCondition
	interveningSourceFilter *ObjectFilter
	interveningCondition    GameCondition
	effects                 []Effect
	targets                 []Target
	isStateTrigger          bool
	zones                   []Zone
	modes                   []Mode
}

// Attribute returns the attribute that identifies this ability, or zero.
func (t *GenericTriggered) Attribute() Attr { return t.attribute }

// NewTriggered creates a GenericTriggered ability that fires on the given event type.
// Use SetCondition to add a predicate that filters which events actually trigger it.
func NewTriggered(eventType EventType, optional bool, effects ...Effect) *GenericTriggered {
	return &GenericTriggered{
		id:          uuid.New(),
		abilityType: AbilityTriggered,
		eventType:   eventType,
		sourceZone:  ZoneBattlefield,
		Optional:    optional,
		effects:     effects,
	}
}

// FromGraveyard marks this trigger as functioning while the source card is in
// its owner's graveyard (e.g. Nether Shadow). Returns the trigger for chaining.
func (t *GenericTriggered) FromGraveyard() *GenericTriggered {
	t.sourceZone = ZoneGraveyard
	return t
}

func (t *GenericTriggered) TriggerSourceZone() Zone { return t.sourceZone }

// SetCondition sets the trigger condition and returns the trigger for chaining.
func (t *GenericTriggered) SetCondition(cond TriggerCondition) *GenericTriggered {
	t.Condition = cond
	return t
}

// WithInterveningSourceFilter tests the source when the ability triggers and resolves.
func (t *GenericTriggered) WithInterveningSourceFilter(filter ObjectFilter) *GenericTriggered {
	t.interveningSourceFilter = &filter
	return t
}

// WithInterveningCondition tests cond when the ability triggers and resolves (CR 603.4).
func (t *GenericTriggered) WithInterveningCondition(cond GameCondition) *GenericTriggered {
	t.interveningCondition = cond
	return t
}

// InZone declares an additional zone in which this trigger functions. By
// default a GenericTriggered is active only on the battlefield; calling InZone
// adds another zone (e.g. ZoneGraveyard for Pia Nalaar). Multiple calls are
// additive. CR 113.6 governs which abilities of an object function in each
// zone; this hook is for "while in graveyard / hand / exile" Oracle wording.
func (t *GenericTriggered) InZone(z Zone) *GenericTriggered {
	t.zones = append(t.zones, z)
	return t
}

// ActiveZones returns the zones in which this trigger functions. The base
// zone comes from sourceZone (default ZoneBattlefield, overridden by
// FromGraveyard et al.). Any zones added via InZone are appended.
func (t *GenericTriggered) ActiveZones() []Zone {
	base := t.sourceZone
	if base == 0 {
		base = ZoneBattlefield
	}
	zones := []Zone{base}
	for _, z := range t.zones {
		if z != base {
			zones = append(zones, z)
		}
	}
	return zones
}

// FunctionsInZone reports whether this trigger functions while its source is
// in the given zone.
func (t *GenericTriggered) FunctionsInZone(z Zone) bool {
	return slices.Contains(t.ActiveZones(), z)
}

// SetConditionData sets the trigger condition from a composable TriggerConditionData
// and returns the trigger for chaining.
func (t *GenericTriggered) SetConditionData(cond TriggerConditionData) *GenericTriggered {
	t.Condition = AsTriggerCondition(cond)
	return t
}

// AndConditionData composes the given predicate with any existing trigger
// condition (logical AND). If no condition is set, this becomes the
// condition. Use AndConditionData (rather than SetConditionData) when adding
// a refinement on top of a constructor-provided filter — for example when
// WheneverPermanentEntersBattlefieldTrigger has already installed the filter
// check, and you want to additionally require the source not to be self.
func (t *GenericTriggered) AndConditionData(cond TriggerConditionData) *GenericTriggered {
	if t.Condition == nil {
		t.Condition = AsTriggerCondition(cond)
		return t
	}
	prev := t.Condition
	added := AsTriggerCondition(cond)
	t.Condition = func(evt *GameEvent, g GameReader, sourceID, controllerID uuid.UUID) bool {
		return prev(evt, g, sourceID, controllerID) && added(evt, g, sourceID, controllerID)
	}
	return t
}

// AddEffect appends an effect to the trigger. Returns the trigger for chaining.
func (t *GenericTriggered) AddEffect(e Effect) *GenericTriggered {
	t.effects = append(t.effects, e)
	return t
}

// AddTarget appends a target requirement. Returns the trigger for chaining.
func (t *GenericTriggered) AddTarget(tgt Target) *GenericTriggered {
	t.targets = append(t.targets, tgt)
	return t
}

// WithModes declares the trigger as modal (CR 603.1f). When the trigger is put
// on the stack, the engine prompts Player.ChooseMode for the mode index
// (CR 603.1f) and then gathers targets only for that mode's Targets list
// (CR 603.3d). Only the chosen mode's Effects are pushed onto the stack
// object, so resolution runs only the selected mode.
//
// At least two modes are required ("Choose one — …" implies >= 2 options
// per CR 700.2). Calling WithModes with fewer than two panics.
//
// Modes and the legacy AddTarget/AddEffect path are mutually exclusive:
// when modes are present, targets/effects declared via AddEffect/AddTarget
// are ignored in favor of the chosen mode's lists.
func (t *GenericTriggered) WithModes(modes ...Mode) *GenericTriggered {
	if len(modes) < 2 {
		panic("WithModes: a modal trigger needs at least two modes (CR 700.2)")
	}
	t.modes = cloneModes(modes)
	return t
}

// Modes returns the configured modes for a modal trigger (empty for non-modal).
func (t *GenericTriggered) Modes() []Mode { return cloneModes(t.modes) }

// IsModal reports whether the trigger has been declared modal via WithModes.
func (t *GenericTriggered) IsModal() bool { return len(t.modes) > 0 }

func (t *GenericTriggered) CheckEventType(et EventType) bool {
	if t.spec != nil {
		return t.spec.MatchesEventType(et)
	}
	return et == t.eventType
}

func (t *GenericTriggered) CheckTrigger(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if t.spec != nil && !t.spec.MatchesEvent(evt, ctx, g) {
		return false
	}
	if t.interveningSourceFilter != nil && !t.interveningSourceFilter.Match(g.LookupObject(ctx.SourceID), g, ctx) {
		return false
	}
	if t.interveningCondition != nil {
		game, ok := g.(*Game)
		if !ok {
			return false
		}
		ec := NewEffectContext(game, ctx.SourceID, ctx.Controller, nil)
		ec.TriggerEvent = evt
		if !t.interveningCondition.Check(ec) {
			return false
		}
	}
	if t.Condition == nil {
		return true
	}
	return t.Condition(evt, g, ctx.SourceID, ctx.Controller)
}

func (t *GenericTriggered) IsOptional() bool     { return t.Optional }
func (t *GenericTriggered) Effects() []Effect    { return slices.Clone(t.effects) }
func (t *GenericTriggered) Targets() []Target    { return slices.Clone(t.targets) }
func (t *GenericTriggered) IsStateTrigger() bool { return t.isStateTrigger }

// AsStateTrigger marks this as a state-triggered ability (CR 603.8). State
// triggers don't listen for events — instead, the condition is checked
// alongside state-based actions, and the trigger fires once per false→true
// transition. Returns the trigger for chaining. Pair with a condition that
// checks game state directly (e.g. NoBattlefieldPermanentMatching), and the
// EventType passed to NewTriggered is ignored.
func (t *GenericTriggered) AsStateTrigger() *GenericTriggered {
	t.isStateTrigger = true
	return t
}

// NewStateTriggered is a convenience constructor for state-triggered abilities.
// The condition is evaluated against game state alone (no event), so callers
// typically supply a TriggerConditionData that ignores its event argument.
func NewStateTriggered(optional bool, effects ...Effect) *GenericTriggered {
	return NewTriggered(0, optional, effects...).AsStateTrigger()
}

// ---------------------------------------------------------------------------
// Convenience constructors: thin wrappers around NewTriggered that use
// composable TriggerConditionData predicates instead of closures.
// ---------------------------------------------------------------------------

// WheneverOneOrMoreCreaturesAttackTrigger fires once per combat after all
// attackers have been declared (CR 506.4 / 603.6e), if any creature attacked.
// evt.PlayerID is the attacking (active) player; evt.Amount is the attacker
// count. Used by Duelist's Heritage and similar "whenever one or more
// creatures attack" effects that should resolve once per combat regardless
// of attacker count.
func WheneverOneOrMoreCreaturesAttackTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtAttackersDeclared, optional, effect)
}

// WheneverOneOrMoreCreaturesYouControlAttackTrigger restricts the once-per-
// combat trigger to combats in which the controller is the attacking player.
func WheneverOneOrMoreCreaturesYouControlAttackTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtAttackersDeclared, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// WheneverOneOrMoreCreaturesYouControlDealCombatDamageToPlayerTrigger fires
// once per combat damage step (CR 510.2) for each opposing player that took
// any combat damage from creatures controlled by the source's controller.
// Used by Keeper of Fables and other "whenever one or more creatures you
// control deal combat damage to a player" triggers. evt.PlayerID is the
// damaging-creatures' controller, evt.TargetID is the player taking damage,
// evt.Amount is the total combat damage dealt to that player by that
// controller's creatures this step.
func WheneverOneOrMoreCreaturesYouControlDealCombatDamageToPlayerTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtCombatDamageDealt, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// AttacksTrigger fires when the source creature is declared as an attacker.
func AttacksTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDeclaredAttacker, optional, effect).
		SetConditionData(EventSourceIsSelf{})
}

// BlocksTrigger fires once per combat when the source creature blocks one or
// more attackers (CR 509.3a). For "Whenever [creature] blocks a creature"
// (per-attacker) triggers, construct a NewTriggered on EvtDeclaredBlocker
// directly without the Flag predicate.
func BlocksTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDeclaredBlocker, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventSourceIsSelf{},
			EventFlagIsTrue{},
		}})
}

// BlocksOrBlockedByDamagedCreatureTrigger fires when the source creature blocks
// or becomes blocked by a creature that has been dealt damage this turn (Giant Shark).
func BlocksOrBlockedByDamagedCreatureTrigger(effect Effect) *GenericTriggered {
	return NewTriggered(EvtDeclaredBlocker, false, effect).
		SetConditionData(EventBlocksOrBlockedByDamagedCreature{})
}

// BlocksOrBecomesBlockedTrigger fires when the source creature blocks or becomes blocked (Spitting Slug).
func BlocksOrBecomesBlockedTrigger(effect Effect) *GenericTriggered {
	return NewTriggered(EvtDeclaredBlocker, false, effect).
		SetConditionData(EventBlocksOrBecomesBlocked{})
}

// DiesCreatureTrigger fires when another creature you control dies.
// The filter parameter is reserved for future use.
// Fires on EvtZoneChange (BF -> GY) with a was-creature LKI predicate
// (CR 700.4 / 603.6c).
func DiesCreatureTrigger(effect Effect, optional bool, filter ObjectFilter) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventZoneChangeMatches{From: ZoneBattlefield, To: ZoneGraveyard},
			EventSourceWasOfType{Type: TypeCreature},
			EventSourceNotSelf{},
			EventPlayerIsController{},
		}})
}

// OnEnterZone fires when the source permanent enters `to`. Generic
// zone-change trigger over EvtZoneChange (CR 603.10): a single zone change
// is one event, so any "when ~ enters X" can be expressed this way. For the
// common ZoneBattlefield case prefer EntersBattlefieldTrigger which is a
// thin alias.
func OnEnterZone(to Zone, effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{[]TriggerConditionData{
			EventSourceIsSelf{},
			EventZoneChangeMatches{From: ZoneAny, To: to},
		}})
}

// OnLeaveZone fires when the source permanent leaves `from`, optionally
// constrained to also entering `to`. Pass ZoneAny for `to` to fire on any
// destination (CR 603.6c — leaves-the-battlefield triggers consult LKI;
// the destination is irrelevant to whether the event fired).
//
// The engine captures the source's runtime abilities into the LKI snapshot
// at RemoveFromBattlefield time, so this trigger fires uniformly regardless
// of which leave path (destroy / sacrifice / SBA / bounce / exile) moved
// the permanent.
func OnLeaveZone(from, to Zone, effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventSourceIsSelf{},
			EventZoneChangeMatches{From: from, To: to},
		}})
}

// EntersBattlefieldTrigger fires when the source permanent enters the
// battlefield. Implemented as an OnEnterZone(ZoneBattlefield) — fires on
// EvtZoneChange with ToZone=Battlefield (CR 603.6d).
func EntersBattlefieldTrigger(effect Effect, optional bool) *GenericTriggered {
	return OnEnterZone(ZoneBattlefield, effect, optional)
}

// PutIntoGraveyardFromBattlefieldTrigger fires when the source goes to graveyard
// from the battlefield (e.g. Rancor). Battlefield-only — does not fire on
// the Sacrifice path. Use LeavesBattlefieldToGraveyardTrigger if you want
// "when ~ is put into a graveyard from the battlefield" Oracle wording that
// catches sacrifices too.
func PutIntoGraveyardFromBattlefieldTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventSourceIsSelf{},
			EventZoneChangeMatches{From: ZoneBattlefield, To: ZoneGraveyard},
		}})
}

// DiesTrigger fires when the source goes to the graveyard from the
// battlefield via any path (lethal damage, destroy, sacrifice, SBA).
// Implements Oracle wording "When CARDNAME dies..." for creatures
// (CR 700.4) and "When CARDNAME is put into a graveyard from the
// battlefield..." for non-creatures (Terrarion-style artifacts). The
// engine consults LKI per CR 603.6c so the trigger fires after the
// permanent has left the battlefield.
func DiesTrigger(effect Effect, optional bool) *GenericTriggered {
	return OnLeaveZone(ZoneBattlefield, ZoneGraveyard, effect, optional)
}

// WheneverOneOrMoreCardsLeaveYourGraveyardTrigger fires once per "leave-
// graveyard burst" when one or more cards leave the controller's graveyard
// for any other zone. Implemented over EvtCardsLeftGraveyard, which the
// engine emits exactly once per resolution that moves cards out of a
// graveyard (CR 603.10 — multiple cards moving via the same effect form a
// single zone-change event group). Used by Spirit Mascot, Strixhaven
// Stadium, and similar "Whenever one or more cards leave your graveyard..."
// abilities.
func WheneverOneOrMoreCardsLeaveYourGraveyardTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtCardsLeftGraveyard, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// ChooseOpponentOnETB sets the permanent's ChosenPlayer to the opponent on ETB.
// Used by Black Vise, The Rack, and similar "as this enters, choose an opponent" cards.
func ChooseOpponentOnETB() *GenericTriggered {
	return EntersBattlefieldTrigger(FuncEffect(
		"choose an opponent",
		EffectProperties{},
		func(g *Game, sourceID, controller uuid.UUID, _ []uuid.UUID) error {
			perm := g.FindPermanent(sourceID)
			if perm == nil {
				return nil
			}
			opponent := g.GetOpponent(controller)
			if opponent != nil {
				perm.ChosenPlayer = opponent.PlayerID()
			}
			return nil
		}), false)
}

// ChosenPlayerUpkeepTrigger fires at the beginning of the chosen player's upkeep.
// Requires ChooseOpponentOnETB to have set ChosenPlayer.
func ChosenPlayerUpkeepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtUpkeep, optional, effect).
		SetConditionData(EventIsChosenPlayerUpkeep{})
}

// BeginningOfUpkeepTrigger fires at the beginning of the controller's upkeep.
func BeginningOfUpkeepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtUpkeep, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// BeginningOfFirstMainPhaseTrigger fires at the beginning of the controller's
// precombat (first) main phase (CR 505). Used by cards like Black Market that
// say "at the beginning of your first main phase". Per CR 505, EvtMainPhase
// has Flag=true for precombat and Flag=false for postcombat.
func BeginningOfFirstMainPhaseTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtMainPhase, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventPlayerIsController{},
			EventFlagIsTrue{},
		}})
}

// BeginningOfPostcombatMainPhaseTrigger fires at the beginning of the
// controller's postcombat main phase.
func BeginningOfPostcombatMainPhaseTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtMainPhase, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventPlayerIsController{},
			EventFlagIsFalse{},
		}})
}

// BeginningOfEachUpkeepTrigger fires at the beginning of every player's upkeep.
func BeginningOfEachUpkeepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtUpkeep, optional, effect)
	// nil condition = always fires
}

// BeginningOfEachDrawStepTrigger fires at the beginning of every player's draw step.
// Only triggers while the source permanent is untapped.
func BeginningOfEachDrawStepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDrawStep, optional, effect).
		SetConditionData(SourceIsUntapped{})
}

// BeginningOfEachEndStepTrigger fires at the beginning of every player's end step.
func BeginningOfEachEndStepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtEndStep, optional, effect)
}

// BeginningOfEachCleanupStepTrigger fires at the beginning of every player's
// cleanup step (CR 514). Per CR 514.3a, a trigger that fires during cleanup
// causes players to receive priority and a new cleanup step to begin after
// the triggered ability resolves.
func BeginningOfEachCleanupStepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtCleanup, optional, effect)
}

// DealsDamageToOpponentTrigger fires when the source deals damage to an opponent.
func DealsDamageToOpponentTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDamageDealt, optional, effect).
		SetConditionData(EventSourceIsSelfDamageToOpponent{})
}

// WheneverSpellCastTrigger fires whenever any player casts a spell matching the
// given ObjectFilter predicates. Pass no filters to trigger on any spell.
func WheneverSpellCastTrigger(effect Effect, optional bool, filters ...ObjectFilter) *GenericTriggered {
	if len(filters) == 0 {
		return NewTriggered(EvtSpellCast, optional, effect)
	}
	return NewTriggered(EvtSpellCast, optional, effect).
		SetConditionData(SpellCastMatchesObjectFilters{Filters: filters})
}

// WheneverYouCastSpellTrigger fires whenever the controller casts a spell matching
// the given ObjectFilter predicates. Pass no filters to trigger on any of your spells.
func WheneverYouCastSpellTrigger(effect Effect, optional bool, filters ...ObjectFilter) *GenericTriggered {
	conds := []TriggerConditionData{EventPlayerIsController{}}
	if len(filters) > 0 {
		conds = append(conds, SpellCastMatchesObjectFilters{Filters: filters})
	}
	return NewTriggered(EvtSpellCast, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: conds})
}

// WheneverEnchantmentCastTrigger fires whenever the controller casts an enchantment.
func WheneverEnchantmentCastTrigger(effect Effect, optional bool) *GenericTriggered {
	return WheneverYouCastSpellTrigger(effect, optional, IsEnchantmentCard)
}

// WhenDamageDealtToThisTrigger fires when damage is dealt to the source creature.
func WhenDamageDealtToThisTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDamageDealt, optional, effect).
		SetConditionData(EventTargetIsSelf{})
}

// BeginningOfAttachedControllerUpkeepTrigger fires at the beginning of the
// upkeep of the player who controls the permanent this aura is attached to.
func BeginningOfAttachedControllerUpkeepTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtUpkeep, optional, effect).
		SetConditionData(EventIsAttachedControllerUpkeep{})
}

// WheneverPermanentEntersBattlefieldTrigger fires whenever a permanent matching
// the filter enters the battlefield. Fires on EvtZoneChange (To=Battlefield)
// — see CR 603.10 / 603.6d.
func WheneverPermanentEntersBattlefieldTrigger(effect Effect, optional bool, filter ObjectFilter) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventZoneChangeMatches{From: ZoneAny, To: ZoneBattlefield},
			EventSourceMatchesObjectFilter{Filter: filter},
		}})
}

// WheneverLandEntersBattlefieldTrigger fires whenever any land enters the battlefield.
func WheneverLandEntersBattlefieldTrigger(effect Effect, optional bool) *GenericTriggered {
	return WheneverPermanentEntersBattlefieldTrigger(effect, optional, IsLand)
}

// AnyCreatureDiesTrigger fires when any creature dies (regardless of controller).
// Fires on EvtZoneChange (BF -> GY) with a was-creature LKI predicate
// (CR 700.4 / 603.6c).
func AnyCreatureDiesTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventZoneChangeMatches{From: ZoneBattlefield, To: ZoneGraveyard},
			EventSourceWasOfType{Type: TypeCreature},
		}})
}

// CreatureDealtDamageBySourceDiesTrigger fires when a creature that was dealt
// damage by the source permanent this turn dies (e.g. Sengir Vampire).
func CreatureDealtDamageBySourceDiesTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtZoneChange, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventZoneChangeMatches{From: ZoneBattlefield, To: ZoneGraveyard},
			EventSourceWasOfType{Type: TypeCreature},
			EventSourceDamagedBySource{},
		}})
}

// SacrificeAtUpkeepUnlessPay creates a trigger that sacrifices the source at
// the beginning of the controller's upkeep unless the mana cost can be paid.
func SacrificeAtUpkeepUnlessPay(cost string) *GenericTriggered {
	return NewTriggered(EvtUpkeep, false,
		SacrificeUnlessPayMana(cost),
	).SetConditionData(EventPlayerIsController{})
}

// WhenAttachedBecomesTappedTrigger fires when the permanent this aura is
// attached to becomes tapped (e.g. Psychic Venom, Kudzu).
func WhenAttachedBecomesTappedTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtTapped, optional, effect).
		SetConditionData(SourceIsAttachedToEventSource{})
}

// RampageTrigger creates a triggered ability for Rampage N.
func RampageTrigger(n int) *GenericTriggered {
	return NewTriggered(EvtBlockersDecl, false,
		RampageEffect(n),
	).SetConditionData(SourceIsBlockedAttacker{})
}

type flankingBlockSpec struct{}

func (flankingBlockSpec) MatchesEventType(t EventType) bool { return t == EvtDeclaredBlocker }
func (flankingBlockSpec) MatchesEvent(evt *GameEvent, ctx AbilityContext, g GameReader) bool {
	if evt == nil || evt.Type != EvtDeclaredBlocker || evt.TargetID != ctx.SourceID {
		return false
	}
	attacker := g.LookupObject(ctx.SourceID)
	if attacker == nil || !attacker.ViewHasKeyword(Flanking) {
		return false
	}
	blocker := g.LookupObject(evt.SourceID)
	return blocker != nil && !blocker.ViewHasKeyword(Flanking)
}

// FlankingTrigger creates the triggered ability for Flanking (CR 702.25).
// Each instance triggers separately when blocked by a creature without flanking.
func FlankingTrigger() *GenericTriggered {
	trigger := NewTriggeredAbility(flankingBlockSpec{},
		Boost(Fixed(-1), Fixed(-1)).Targeting(EventSource()).Until(EndOfTurn),
	)
	trigger.attribute = Flanking
	return trigger
}

// CumulativeUpkeepTrigger creates the triggered ability for Cumulative Upkeep (CR 702.24).
// It supports fixed mana and fixed life payments per age counter.
func CumulativeUpkeepTrigger(perAge Cost) *GenericTriggered {
	effect := FuncEffect(
		"cumulative upkeep "+perAge.Text(),
		EffectProperties{Outcome: OutcomeDetriment},
		func(g *Game, sourceID, controller uuid.UUID, _ []uuid.UUID) error {
			perm := g.MutablePermanent(sourceID)
			if perm == nil {
				return nil
			}
			perm.AddCounter(Age, 1)
			age := int(perm.Counters[Age])
			var scaled Cost
			switch c := perAge.(type) {
			case *ManaCostPayment:
				scaled = &ManaCostPayment{MC: multiplyManaCost(c.MC, age)}
			case *lifePayCost:
				scaled = LifePayCost(c.amount * age)
			default:
				return fmt.Errorf("unsupported cumulative upkeep cost: %T", perAge)
			}
			p := g.GetPlayer(controller)
			if p != nil && scaled.CanPay(sourceID, controller, g) && p.ChooseMayAbility(fmt.Sprintf("Pay %s for %s cumulative upkeep?", scaled.Text(), perm.Name())) {
				if err := scaled.Pay(sourceID, controller, g); err == nil {
					return nil
				}
			}
			if live := g.FindPermanent(sourceID); live != nil && live.ControllerID() == controller {
				g.DoSacrifice(live)
			}
			return nil
		},
	)
	return NewTriggeredAbility(AtBeginningOfUpkeep(SelectController()), effect)
}

// WheneverYouGainLifeTrigger fires whenever the controller gains life
// (CR 119.9). evt.Amount is the amount gained.
func WheneverYouGainLifeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtLifeGained, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// WheneverPlayerGainsLifeTrigger fires whenever any player gains life.
// evt.PlayerID identifies the gaining player; evt.Amount is the amount gained.
func WheneverPlayerGainsLifeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtLifeGained, optional, effect)
}

// WheneverYouLoseLifeTrigger fires whenever the controller loses life
// (CR 119.9). evt.Amount is the amount lost.
func WheneverYouLoseLifeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtLifeLost, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// WheneverOpponentLosesLifeTrigger fires whenever an opponent loses life
// (CR 119.9; used by Exquisite Blood). evt.Amount is the amount lost.
func WheneverOpponentLosesLifeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtLifeLost, optional, effect).
		SetConditionData(EventPlayerIsOpponent{})
}

// WheneverPlayerLosesLifeTrigger fires whenever any player loses life.
// evt.PlayerID identifies the losing player; evt.Amount is the amount lost.
func WheneverPlayerLosesLifeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtLifeLost, optional, effect)
}

// WheneverPlayerDiscardsTrigger fires whenever any player discards a card.
// evt.PlayerID is the discarding player; evt.SourceID is the discarded card ID.
func WheneverPlayerDiscardsTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDiscard, optional, effect)
}

// WheneverOpponentDiscardsTrigger fires whenever an opponent discards a card
// (used by Fell Specter, Sangromancer).
func WheneverOpponentDiscardsTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDiscard, optional, effect).
		SetConditionData(EventPlayerIsOpponent{})
}

// WheneverYouDiscardTrigger fires whenever the controller discards a card.
func WheneverYouDiscardTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDiscard, optional, effect).
		SetConditionData(EventPlayerIsController{})
}

// WheneverYouSacrificeAnotherCreatureTrigger fires whenever the controller
// sacrifices a creature other than the source permanent. The sacrificed
// permanent's identity is reported via evt.SourceID, the controller via
// evt.PlayerID, and creature-ness via evt.Flag.
func WheneverYouSacrificeAnotherCreatureTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtSacrifice, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventPlayerIsController{},
			EventSacrificedPermanentIsCreature{},
			EventSourceNotSelf{},
		}})
}

// WheneverYouSacrificeCreatureTrigger fires whenever the controller sacrifices
// a creature, including the source itself (e.g. Kels, Fight Fixer).
func WheneverYouSacrificeCreatureTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtSacrifice, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventPlayerIsController{},
			EventSacrificedPermanentIsCreature{},
		}})
}

// WheneverYouSacrificeTrigger fires whenever the controller sacrifices any
// permanent (creature or otherwise), excluding the source itself.
func WheneverYouSacrificeTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtSacrifice, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventPlayerIsController{},
			EventSourceNotSelf{},
		}})
}

// WheneverBecomesTargetTrigger fires when the source permanent becomes the
// target of a spell or activated ability (CR 603.6c, 119.5). Used by cards
// like Departed Deckhand ("When this creature becomes the target of a spell
// or ability, sacrifice it").
func WheneverBecomesTargetTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtBecomesTarget, optional, effect).
		SetConditionData(EventTargetIsSelf{})
}

// WheneverBecomesTargetFirstTimeEachTurnTrigger fires the first time each turn
// the source permanent becomes the target of a spell or activated ability
// (CR 603.6c, 119.5). Used by Kira, Great Glass-Spinner.
func WheneverBecomesTargetFirstTimeEachTurnTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtBecomesTarget, optional, effect).
		SetConditionData(EventTargetIsSelfFirstTimeThisTurn{})
}

// WheneverDealsCombatDamageToPlayerTrigger fires when the source permanent
// deals combat damage to any player (CR 119.5). Used by Coastal Piracy-style
// "whenever a creature you control deals combat damage to a player" cards
// when targeted at the source itself; for filter-based triggers see
// WheneverPermanentDealsCombatDamageToPlayerTrigger.
func WheneverDealsCombatDamageToPlayerTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDamageDealt, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventSourceIsSelf{},
			EventTargetIsPlayer{},
			EventIsCombatDamage{},
		}})
}

// WheneverPermanentDealsCombatDamageToPlayerTrigger fires whenever any
// permanent matching the given filter (and controlled by the trigger's
// controller) deals combat damage to a player. Used by Coastal Piracy
// ("whenever a creature you control deals combat damage to a player") and
// Sharding Sphinx ("whenever an artifact creature you control deals combat
// damage to a player").
func WheneverPermanentDealsCombatDamageToPlayerTrigger(effect Effect, optional bool, filter ObjectFilter) *GenericTriggered {
	return NewTriggered(EvtDamageDealt, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventTargetIsPlayer{},
			EventIsCombatDamage{},
			EventSourceControlledByController{},
			EventSourceMatchesObjectFilter{Filter: filter},
		}})
}

// WheneverEnchantedPermanentDealsDamageToPlayerTrigger fires whenever the
// permanent this aura is attached to deals damage (combat or otherwise) to a
// player. Used by Curiosity ("when enchanted creature deals damage to a
// player, draw a card").
func WheneverEnchantedPermanentDealsDamageToPlayerTrigger(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtDamageDealt, optional, effect).
		SetConditionData(AndTriggerCond{Conditions: []TriggerConditionData{
			EventTargetIsPlayer{},
			EventSourceIsAttachedTo{},
		}})
}

// WhenOpponentPermanentBecomesTappedTrigger fires when a permanent matching the
// filter that an opponent controls becomes tapped.
func WhenOpponentPermanentBecomesTappedTrigger(effect Effect, optional bool, filter ObjectFilter) *GenericTriggered {
	return NewTriggered(EvtTapped, optional, effect).
		SetConditionData(AndTriggerCond{[]TriggerConditionData{
			EventSourceControlledByOpponent{},
			EventSourceMatchesObjectFilter{Filter: filter},
		}})
}

// WhileInZoneTrigger creates a triggered ability that functions while its
// source card is in the given zone (rather than the default battlefield).
// Used by Pia Nalaar (graveyard), Squee-style hand triggers, and flashback-
// adjacent registrations. The zone defaults to ZoneBattlefield if zone is the
// zero value.
//
// Per CR 113.6, an ability of an object only functions in the zones the rules
// of that ability or the object's text specify. Wrap the inner condition with
// AndTriggerCond if you need to add e.g. EventPlayerIsController.
func WhileInZoneTrigger(zone Zone, evtType EventType, effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(evtType, optional, effect).InZone(zone)
}

// BeginningOfYourEndStepFromGraveyard fires at the beginning of the
// controller's (i.e. owner's) end step while the source card is in its
// owner's graveyard. Used by Pia Nalaar, Consul of Revival ("At the beginning
// of your end step, if an opponent was dealt 3 or more damage this turn, you
// may pay {R}. If you do, return this card from your graveyard to the
// battlefield.").
//
// The trigger sets EventPlayerIsController so it only fires on the source
// owner's end step. Composing additional conditions (e.g. "if an opponent was
// dealt 3 or more damage this turn") should be added with AndConditionData.
func BeginningOfYourEndStepFromGraveyard(effect Effect, optional bool) *GenericTriggered {
	return NewTriggered(EvtEndStep, optional, effect).
		SetConditionData(EventPlayerIsController{}).
		InZone(ZoneGraveyard)
}
