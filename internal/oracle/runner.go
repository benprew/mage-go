package oracle

import (
	"errors"
	"fmt"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type runner struct {
	observation
	script   Script
	next     int
	pending  *Decision
	manaUsed bool
	modeUsed bool
}

func Run(script Script) Trace {
	r := &runner{observation: newObservation(script), script: script}
	if err := script.validate(); err != nil {
		r.stop(Rejected, "%v", err)
		return r.trace
	}
	r.setup()
	if r.trace.Status != Complete {
		return r.trace
	}
	r.game.Run(script.Turns, core.Cleanup, script.Turns)
	if r.trace.Status == Complete && r.next != len(script.Decisions) {
		r.stop(Rejected, "game ended before decision %d (%s)", r.next+1, script.Decisions[r.next])
	}
	if r.trace.Status == Complete {
		r.recordFinal(r.next, r.script.Turns)
	}
	return r.trace
}

func (r *runner) setup() {
	var players [2]*scriptPlayer
	for i, setup := range r.script.Players {
		p := &scriptPlayer{BasePlayer: mage.NewBasePlayer(setup.ID), run: r}
		p.SetLife(setup.Life)
		p.SetStartingLife(setup.Life)
		players[i] = p
		r.bind(setup.ID, p.PlayerID())
		for _, entry := range setup.Hand {
			if card := r.makeCard(entry, p.PlayerID()); card != nil {
				p.AddToHand(card)
			}
		}
		for _, entry := range setup.Library {
			if card := r.makeCard(entry, p.PlayerID()); card != nil {
				p.AddToLibrary(card)
			}
		}
	}
	r.game = mage.NewGame(players[0], players[1])
	r.game.SetTurn(0)
	for i, setup := range r.script.Players {
		for _, entry := range setup.Battlefield {
			if card := r.makeCard(entry, players[i].PlayerID()); card != nil {
				r.game.PutOnBattlefieldForSetup(card, players[i].PlayerID())
			}
		}
	}
	r.game.SetTurn(1)
	r.game.SetOnPriority(r.priority)
	r.game.SetAfterPriorityAction(r.afterAction)
	r.game.SetOnPriorityActionError(func(err error) {
		r.stop(Rejected, "%s: %v", r.pending, err)
	})
	r.game.SetManaPaymentPlanner(r.planPayment)
	r.game.SetOnRandom(func() {
		r.stop(Unsupported, "T%d %s requires a random result outside a library shuffle", r.game.CurrentTurn(), stepName(r.game.GetStep()))
	})
}

func (r *runner) makeCard(entry SetupCard, owner uuid.UUID) *mage.Card {
	card, err := mage.CreateCard(entry.Name)
	if err != nil {
		r.stop(Unsupported, "card %q: %v", entry.Name, err)
		return nil
	}
	card.SetOwner(owner)
	r.bind(entry.ID, card.ID())
	return card
}

func (r *runner) peek() *Decision {
	if r.next < len(r.script.Decisions) {
		return &r.script.Decisions[r.next]
	}
	return nil
}

func (r *runner) matches(d *Decision, player, kind string) bool {
	return d != nil && d.Kind == kind && d.Player == player &&
		d.Turn == r.game.CurrentTurn() && d.Step == stepName(r.game.GetStep())
}

func (r *runner) choose(player, kind string) *Decision {
	if r.trace.Status != Complete {
		return nil
	}
	d := r.peek()
	if !r.matches(d, player, kind) {
		r.stop(Unsupported, "T%d %s %s requires %s at decision %d. Next decision %v",
			r.game.CurrentTurn(), stepName(r.game.GetStep()), player, kind, r.next+1, d)
		return nil
	}
	r.next++
	return d
}

func (r *runner) priority(g *mage.Game, idx int, _ bool) mage.PriorityAction {
	abort := mage.PriorityAction{Type: mage.PriorityAbort}
	if r.trace.Status != Complete {
		return abort
	}
	player := g.PlayerAt(idx).Name()
	r.record(r.next, r.script.Turns, player, "")
	if r.trace.Status != Complete {
		return abort
	}
	d := r.peek()
	if d == nil || d.Player != player || d.Turn != g.CurrentTurn() || d.Step != stepName(g.GetStep()) {
		r.stop(Rejected, "T%d %s %s has priority at decision %d. Next decision %v",
			g.CurrentTurn(), stepName(g.GetStep()), player, r.next+1, d)
		return abort
	}
	r.next++
	if d.Kind == "pass" {
		return mage.PriorityAction{Type: mage.PriorityPass}
	}
	if d.Kind != "land" && d.Kind != "cast" && d.Kind != "activate" {
		r.stop(Unsupported, "%s requires an unsupported priority action", d)
		return abort
	}
	r.pending, r.manaUsed, r.modeUsed = d, false, false
	source := r.objects[d.Source]
	if source == uuid.Nil() {
		r.stop(Rejected, "%s: unknown source ID %q", d, d.Source)
		return abort
	}
	switch d.Kind {
	case "land":
		return mage.PriorityAction{Type: mage.PriorityPlayLand, CardID: source}
	case "cast":
		for _, card := range g.PlayerAt(idx).Hand() {
			if card.ID() == source && card.ManaCost().HasX && d.X == nil {
				r.stop(Unsupported, "%s requires an X value", d)
				return abort
			}
		}
		choices := r.announcement(d)
		if r.trace.Status != Complete {
			return abort
		}
		return mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: source, Choices: choices}
	}
	ability, ok := activationIndex(g.FindPermanent(source), d.Ability)
	if !ok || d.Stack == "" {
		r.stop(Unsupported, "%s requires an identified permanent ability and stack ID", d)
		return abort
	}
	choices := r.announcement(d)
	if r.trace.Status != Complete {
		return abort
	}
	return mage.PriorityAction{Type: mage.PriorityActivateAbility, PermanentID: source, AbilityIdx: ability, Choices: choices}
}

func (r *runner) announcement(d *Decision) *mage.SpellChoices {
	choices := mage.SpellChoices{Mode: d.Mode, TargetGroups: make([][]uuid.UUID, len(d.Targets))}
	if d.X != nil {
		choices.XValue = *d.X
	}
	for i, group := range d.Targets {
		choices.TargetGroups[i] = r.ids(group)
	}
	return &choices
}

func activationIndex(perm *mage.Permanent, index int) (int, bool) {
	if perm != nil {
		for i, ability := range perm.RuntimeAbilities {
			inner := mage.UnwrapAbility(ability)
			if inner.Type() != core.AbilityActivated {
				continue
			}
			if index == 0 {
				return i, true
			}
			index--
		}
	}
	return 0, false
}

func (r *runner) afterAction(_ *mage.Game, _ int, _ mage.PriorityAction) {
	d := r.pending
	r.pending = nil
	if d == nil || r.trace.Status != Complete {
		return
	}
	if len(d.Mana) > 0 && !r.manaUsed {
		r.stop(Rejected, "%s did not use the scripted mana payment", d)
	}
	if d.Kind == "activate" && d.Mode != nil && !r.modeUsed {
		r.stop(Rejected, "%s did not use the scripted mode", d)
	}
	if d.Stack == "" {
		return
	}
	if item := r.bindStack(d.Stack, r.objects[d.Source], d.Kind == "activate"); item == nil {
		r.stop(Rejected, "%s did not produce its stack object", d)
	}
}

func (r *runner) planPayment(payer uuid.UUID, _ core.ManaCost) ([]mage.ManaTap, error) {
	if r.trace.Status != Complete {
		return nil, errors.New(r.trace.Detail)
	}
	player := r.game.GetPlayer(payer)
	var mana []Payment
	switch {
	case r.pending != nil && r.pending.Player == player.Name() && !r.manaUsed && len(r.pending.Mana) > 0:
		r.manaUsed = true
		mana = r.pending.Mana
	case r.matches(r.peek(), player.Name(), "mana"):
		mana = r.choose(player.Name(), "mana").Mana
	}
	var taps []mage.ManaTap
	for _, payment := range mana {
		tap, err := r.manaTap(payment)
		if err != nil {
			return nil, err
		}
		taps = append(taps, tap)
	}
	return taps, nil
}

func (r *runner) manaTap(payment Payment) (mage.ManaTap, error) {
	source := r.game.FindPermanent(r.objects[payment.Source])
	if source == nil {
		return mage.ManaTap{}, fmt.Errorf("mana source %q is not on the battlefield", payment.Source)
	}
	color, err := core.ColorString(payment.Color)
	if err != nil || color == core.AnyColor {
		return mage.ManaTap{}, fmt.Errorf("invalid mana color %q", payment.Color)
	}
	for i, ability := range source.RuntimeAbilities {
		producer, ok := mage.UnwrapAbility(ability).(mage.ManaProducer)
		if !ok {
			continue
		}
		productions := producer.ManaProfile(r.game, source.ID()).Productions
		if len(productions) != 1 || productions[0].Color != color || productions[0].Restriction != nil {
			continue
		}
		return mage.ManaTap{PermanentID: source.ID(), AbilityIndex: i, Productions: productions}, nil
	}
	r.stop(Unsupported, "%s has no supported fixed %s mana ability", payment.Source, color)
	return mage.ManaTap{}, fmt.Errorf("unsupported mana ability on %s", payment.Source)
}

func (r *runner) ids(labels []string) []uuid.UUID {
	ids := make([]uuid.UUID, len(labels))
	for i, label := range labels {
		id := r.objects[label]
		if id == uuid.Nil() {
			r.stop(Rejected, "unknown object ID %q at decision %d", label, r.next)
		} else if r.stackIDs[label] {
			stack := r.game.FindStackObject(id)
			if stack == nil || stack.ID != id {
				r.stop(Rejected, "stack object %q has left the stack", label)
			} else if !stack.IsAbility {
				id = stack.SourceID
			}
		}
		ids[i] = id
	}
	return ids
}
