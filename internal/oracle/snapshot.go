package oracle

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type observation struct {
	game         *mage.Game
	trace        Trace
	objects      map[string]uuid.UUID
	labels       map[uuid.UUID]string
	stackIDs     map[string]bool
	stackTargets map[uuid.UUID]map[uuid.UUID]string
}

func newObservation(script Script) observation {
	return observation{
		trace: Trace{
			Version: Version, Engine: "mage-go", Script: script.digest, Status: Complete,
			Checkpoints: make([]Checkpoint, 0, len(script.Decisions)+1),
		},
		objects:      make(map[string]uuid.UUID),
		labels:       make(map[uuid.UUID]string),
		stackIDs:     make(map[string]bool),
		stackTargets: make(map[uuid.UUID]map[uuid.UUID]string),
	}
}

func (r *observation) bind(label string, id uuid.UUID) {
	r.objects[label] = id
	r.labels[id] = label
}

func (r *observation) stop(status, format string, args ...any) {
	if r.trace.Status == Complete {
		r.trace.Status = status
		r.trace.Detail = fmt.Sprintf(format, args...)
	}
}

func (r *observation) bindStack(label string, source uuid.UUID, isAbility bool) *mage.StackObject {
	for _, item := range slices.Backward(r.game.StackObjects()) {
		if item.SourceID != source || r.labels[item.ID] != "" || item.IsAbility != isAbility {
			continue
		}
		r.bind(label, item.ID)
		r.stackIDs[label] = true
		for target, zone := range item.TargetZones {
			if zone != core.ZoneStack {
				continue
			}
			if aimedAt := r.game.FindStackObject(target); aimedAt != nil {
				if r.stackTargets[item.ID] == nil {
					r.stackTargets[item.ID] = make(map[uuid.UUID]string)
				}
				r.stackTargets[item.ID][target] = r.label(aimedAt.ID)
			}
		}
		return item
	}
	return nil
}

func (r *observation) recordFinal(decision, turnLimit int) {
	if !r.game.IsGameOver() {
		r.record(decision, turnLimit, "", TurnLimit)
		return
	}
	result := "draw"
	if winner := r.game.Winner(); winner != "" {
		result = "winner:" + winner
	}
	r.record(decision, turnLimit, "", result)
}

func (r *observation) record(decision, turnLimit int, priority, result string) {
	c := Checkpoint{
		Turn: r.game.CurrentTurn(), Step: stepName(r.game.GetStep()),
		Active: r.game.ActivePlayerObj().Name(), Priority: priority,
		Decision: decision, Result: result, State: r.snapshot(),
	}
	if result == TurnLimit {
		c.Turn, c.Step, c.Active = turnLimit, "cleanup", ""
	}
	if r.trace.Status == Complete {
		r.trace.Checkpoints = append(r.trace.Checkpoints, c)
	}
}

func (r *observation) snapshot() State {
	state := State{
		Players:     make([]PlayerState, 0, r.game.PlayerCount()),
		Battlefield: []PermanentState{},
		Exile:       []string{},
		Stack:       []StackState{},
		Combat:      []CombatState{},
	}
	for _, player := range r.game.AllPlayers() {
		mana := make(map[string]int)
		for color := range core.AnyColor {
			if count := player.ManaPool().Count(color); count > 0 {
				mana[color.String()] = count
			}
		}
		p := PlayerState{
			ID: player.Name(), Life: player.Life(), Poison: player.PoisonCounters(),
			Hand: r.cardLabels(player.Hand()), Library: r.cardLabels(player.Library()),
			Graveyard: r.cardLabels(player.Graveyard()), Mana: mana,
		}
		slices.Sort(p.Hand)
		state.Players = append(state.Players, p)
	}
	for _, perm := range r.game.AllBattlefield() {
		state.Battlefield = append(state.Battlefield, r.permanent(perm))
	}
	slices.SortFunc(state.Battlefield, func(a, b PermanentState) int { return cmp.Compare(a.ID, b.ID) })
	for _, card := range r.game.GetExile() {
		if card.FaceDown {
			r.stop(Unsupported, "face-down exile is unsupported")
		}
		state.Exile = append(state.Exile, r.label(card.Card.ID()))
	}
	slices.Sort(state.Exile)
	for _, item := range r.game.StackObjects() {
		state.Stack = append(state.Stack, r.stack(item))
	}
	for _, group := range r.game.CombatGroups() {
		blockers := r.objectLabels(group.BlockerIDs)
		slices.Sort(blockers)
		state.Combat = append(state.Combat, CombatState{
			Attacker: r.label(group.AttackerID), Defender: r.label(group.DefenderID),
			Blockers: blockers, Blocked: group.Blocked,
		})
	}
	slices.SortFunc(state.Combat, func(a, b CombatState) int { return cmp.Compare(a.Attacker, b.Attacker) })
	return state
}

func (r *observation) permanent(perm *mage.Permanent) PermanentState {
	value := PermanentState{
		ID: r.label(perm.ID()), Name: perm.Name(),
		Owner: r.label(perm.Card.Owner()), Controller: r.label(perm.ControllerID()),
		Tapped: perm.Tapped, PhasedOut: perm.PhasedOut, Damage: perm.Damage, FaceDown: perm.FaceDown,
		Counters: make(map[string]int), Types: []string{}, Subtypes: []string{}, Colors: []string{},
		AttachedTo: r.label(perm.AttachedTo),
	}
	if perm.HasType(core.TypeCreature) {
		power, toughness := perm.CurrentPower(r.game), perm.CurrentToughness(r.game)
		value.Power, value.Toughness = &power, &toughness
	}
	for _, typ := range core.CardTypeValues() {
		if perm.HasType(typ) {
			value.Types = append(value.Types, strings.ToLower(strings.TrimPrefix(typ.String(), "Type")))
		}
	}
	for _, sub := range perm.SubTypes() {
		value.Subtypes = append(value.Subtypes, strings.ToLower(sub))
	}
	for _, color := range r.game.EffectiveColors(perm.ID()) {
		if color != core.Colorless {
			value.Colors = append(value.Colors, color.String())
		}
	}
	for index, amount := range perm.Counters {
		if amount != 0 {
			value.Counters[strings.ToLower(core.CounterType(index).String())] = int(amount)
		}
	}
	slices.Sort(value.Types)
	slices.Sort(value.Subtypes)
	slices.Sort(value.Colors)
	return value
}

func (r *observation) stack(item *mage.StackObject) StackState {
	state := StackState{
		ID: r.label(item.ID), Kind: "ability", Source: r.label(item.SourceID),
		Controller: r.label(item.Controller), X: item.XValue,
		Targets: make([][]string, 0, len(item.TargetGroups)),
	}
	if item.Card != nil {
		state.Name, state.Kind = item.Card.Name(), "spell"
	}
	for _, group := range item.TargetGroups {
		targets := make([]string, 0, len(group))
		for _, id := range group {
			label := r.stackTargets[item.ID][id]
			if label == "" {
				label = r.label(id)
			}
			targets = append(targets, label)
		}
		state.Targets = append(state.Targets, targets)
	}
	if len(item.ModalTargets) > 0 {
		mode := item.ModeChoice
		state.Mode = &mode
	}
	return state
}

func (r *observation) cardLabels(cards []*mage.Card) []string {
	labels := make([]string, 0, len(cards))
	for _, c := range cards {
		labels = append(labels, r.label(c.ID()))
	}
	return labels
}

func (r *observation) objectLabels(ids []uuid.UUID) []string {
	labels := make([]string, 0, len(ids))
	for _, id := range ids {
		labels = append(labels, r.label(id))
	}
	return labels
}

func (r *observation) label(id uuid.UUID) string {
	label := r.labels[id]
	if id != uuid.Nil() && label == "" {
		r.stop(Unsupported, "T%d %s has an object without a script ID",
			r.game.CurrentTurn(), stepName(r.game.GetStep()))
	}
	return label
}
