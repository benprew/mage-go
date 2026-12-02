package mage

import (
	"maps"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// DelayedTrigger represents a one-shot triggered ability that fires when
// a specific event occurs (e.g., "destroy this creature at end of turn").
type DelayedTrigger struct {
	EventType     EventType
	TargetID      uuid.UUID
	Effects       []Effect
	SourceID      uuid.UUID
	Controller    uuid.UUID
	MatchEventID  uuid.UUID // if set, only fire when evt.SourceID matches
	MatchPlayerID uuid.UUID // if set, only fire when evt.PlayerID matches
	MatchTargetID uuid.UUID // if set, only fire when evt.TargetID matches
	MatchFromZone Zone      // for EvtZoneChange: ZoneAny to skip the from check
	MatchToZone   Zone      // for EvtZoneChange: ZoneAny to skip the to check
	MatchFlag     bool      // if true, only fire when evt.Flag is true (e.g. combat damage)
	Persistent    bool      // if true, trigger is not consumed after firing
}

type pendingTrigger struct {
	stateKey          stateTriggerKey
	ability           TriggeredAbility
	event             *GameEvent
	sourceID          uuid.UUID
	sourceIncarnation uuid.UUID
	controller        uuid.UUID
}

type stateTriggerKey struct {
	grantID       uuid.UUID
	occurrence    int
	sourceID      uuid.UUID
	abilityID     uuid.UUID
	incarnationID uuid.UUID
}

// TriggerSystem encapsulates pending triggers, delayed triggers, and armed state triggers.
type TriggerSystem struct {
	stateChecksPaused bool
	zoneBatch         *zoneChangeBatch
	resolvingState    stateTriggerKey
	pending           []*pendingTrigger
	delayed           []*DelayedTrigger
	armedState        map[stateTriggerKey]bool
}

// NewTriggerSystem returns an initialized TriggerSystem.
func NewTriggerSystem() TriggerSystem {
	return TriggerSystem{
		armedState: make(map[stateTriggerKey]bool),
	}
}

// RegisterDelayed registers a delayed trigger.
func (ts *TriggerSystem) RegisterDelayed(dt *DelayedTrigger) {
	if dt != nil {
		ts.delayed = append(ts.delayed, dt)
	}
}

// Delayed returns the active delayed triggers.
func (ts *TriggerSystem) Delayed() []*DelayedTrigger {
	return ts.delayed
}

type createDelayedTriggerEffect struct {
	eventType       EventType
	effects         []Effect
	matchController bool
	remember        ObjectSelector
}

// CreateDelayedTrigger creates an effect that registers a one-shot delayed trigger.
func CreateDelayedTrigger(eventType EventType, effects []Effect, matchController bool) Effect {
	return &createDelayedTriggerEffect{
		eventType:       eventType,
		effects:         append([]Effect(nil), effects...),
		matchController: matchController,
	}
}

// CreateDelayedTriggerForObject creates a delayed trigger that retains the selected object.
func CreateDelayedTriggerForObject(eventType EventType, effects []Effect, matchController bool, remember ObjectSelector) Effect {
	return &createDelayedTriggerEffect{
		eventType:       eventType,
		effects:         append([]Effect(nil), effects...),
		matchController: matchController,
		remember:        remember,
	}
}

func (e *createDelayedTriggerEffect) Text() string { return "create delayed trigger" }
func (e *createDelayedTriggerEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (e *createDelayedTriggerEffect) Apply(ctx *EffectContext) error {
	dt := &DelayedTrigger{
		EventType:  e.eventType,
		Effects:    e.effects,
		SourceID:   ctx.SourceID,
		Controller: ctx.Controller,
	}
	if e.matchController {
		dt.MatchPlayerID = ctx.Controller
	}
	if e.remember != nil {
		if ids := e.remember.Select(ctx); len(ids) > 0 {
			dt.TargetID = ids[0]
		}
	}
	ctx.Game.RegisterDelayedTrigger(dt)
	return nil
}

// SetDelayed replaces the delayed triggers slice.
func (ts *TriggerSystem) SetDelayed(delayed []*DelayedTrigger) {
	ts.delayed = delayed
}

// AddPending adds a pending trigger.
func (ts *TriggerSystem) AddPending(pt *pendingTrigger) {
	if pt != nil {
		ts.pending = append(ts.pending, pt)
	}
}

// Pending returns the active pending triggers.
func (ts *TriggerSystem) Pending() []*pendingTrigger {
	return ts.pending
}

// SetPending sets the pending triggers slice.
func (ts *TriggerSystem) SetPending(pending []*pendingTrigger) {
	ts.pending = pending
}

// ClearPending clears all pending triggers.
func (ts *TriggerSystem) ClearPending() {
	ts.pending = nil
}

// ArmedState returns the map of armed state triggers.
func (ts *TriggerSystem) ArmedState() map[stateTriggerKey]bool {
	return ts.armedState
}

// IsStateTriggerArmed reports whether the given state trigger is already armed.
func (ts *TriggerSystem) IsStateTriggerArmed(key stateTriggerKey) bool {
	return ts.armedState[key]
}

// ArmStateTrigger marks a state trigger as armed.
func (ts *TriggerSystem) ArmStateTrigger(key stateTriggerKey) {
	if ts.armedState == nil {
		ts.armedState = make(map[stateTriggerKey]bool)
	}
	ts.armedState[key] = true
}

// DisarmStateTrigger removes an armed state trigger.
func (ts *TriggerSystem) DisarmStateTrigger(key stateTriggerKey) {
	if ts.armedState != nil {
		delete(ts.armedState, key)
	}
}

// ClearUnseenArmed removes armed state triggers whose sources are no longer seen.
func (ts *TriggerSystem) ClearUnseenArmed(seen map[stateTriggerKey]bool) {
	for key := range ts.armedState {
		if !seen[key] {
			delete(ts.armedState, key)
		}
	}
}

// ClearEndOfTurn removes persistent (turn-scoped) delayed triggers.
func (ts *TriggerSystem) ClearEndOfTurn() {
	kept := ts.delayed[:0]
	for _, dt := range ts.delayed {
		if !dt.Persistent {
			kept = append(kept, dt)
		}
	}
	ts.delayed = kept
}

// Clone creates an independent deep copy of TriggerSystem.
func (ts *TriggerSystem) Clone() TriggerSystem {
	return ts.clone(newGameCloneContext())
}

func (ts *TriggerSystem) clone(ctx *gameCloneContext) TriggerSystem {
	var clonedPending []*pendingTrigger
	if len(ts.pending) > 0 {
		clonedPending = make([]*pendingTrigger, len(ts.pending))
		for i, pt := range ts.pending {
			clone := *pt
			if pt.ability != nil {
				clone.ability = pt.ability
			}
			clone.event = ctx.event(pt.event)
			clonedPending[i] = &clone
		}
	}

	var clonedDelayed []*DelayedTrigger
	if len(ts.delayed) > 0 {
		clonedDelayed = make([]*DelayedTrigger, len(ts.delayed))
		for i, dt := range ts.delayed {
			clone := *dt
			if len(dt.Effects) > 0 {
				clone.Effects = append([]Effect(nil), dt.Effects...)
			}
			clonedDelayed[i] = &clone
		}
	}

	var clonedArmed map[stateTriggerKey]bool
	if len(ts.armedState) > 0 {
		clonedArmed = make(map[stateTriggerKey]bool, len(ts.armedState))
		maps.Copy(clonedArmed, ts.armedState)
	}

	var batch *zoneChangeBatch
	if ts.zoneBatch != nil {
		batch = &zoneChangeBatch{before: ctx.game(ts.zoneBatch.before), events: append([]GameEvent(nil), ts.zoneBatch.events...)}
	}
	return TriggerSystem{
		stateChecksPaused: ts.stateChecksPaused,
		zoneBatch:         batch,
		resolvingState:    ts.resolvingState,
		pending:           clonedPending,
		delayed:           clonedDelayed,
		armedState:        clonedArmed,
	}
}
