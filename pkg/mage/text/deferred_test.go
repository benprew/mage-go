package text_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive"
	"github.com/benprew/mage-go/pkg/mage/text"
)

func TestTapLandForManaThenSpendIt(t *testing.T) {
	m := newMatch(t, []string{"tap forest", "cast elves"}, passEverything, false)
	f1 := m.permanent("Forest", m.you)
	f2 := m.permanent("Forest", m.you)
	m.hand("Llanowar Elves", m.you)
	m.hand("Giant Growth", m.you)
	transcript := m.play()
	mustContain(t, transcript, "You add 1 green. Your mana pool: 1 green.\n")
	if f1.Tapped == f2.Tapped {
		t.Errorf("forests tapped = %t and %t; casting should have used the floating mana, not a second forest\n%s", f1.Tapped, f2.Tapped, transcript)
	}
}

func TestTapDualLandForAColor(t *testing.T) {
	m := newMatch(t, []string{"tap taiga for red"}, passEverything, false)
	m.permanent("Taiga", m.you)
	m.hand("Giant Growth", m.you)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	mustContain(t, transcript, "You add 1 red. Your mana pool: 1 red.\n")
}

func TestPassingWithFloatingManaAsksFirst(t *testing.T) {
	m := newMatch(t, []string{"tap forest", "pass", "no", "pass", "yes"}, passEverything, false)
	m.permanent("Forest", m.you)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	question := "You have 1 green floating, and it empties when this step ends. Pass anyway? Yes or no."
	if n := strings.Count(transcript, question); n != 2 {
		t.Errorf("asked %d times about floating mana, want 2:\n%s", n, transcript)
	}
	mustContain(t, transcript, "Yes or no. yes\n> Your precombat main phase.")
}

func TestNarrateResolutionCounterTokenAndCounters(t *testing.T) {
	var bears *mage.Permanent
	countered, extras := false, false
	bob := func(r decision.Request) decision.Answer {
		d, ok := r.Decision.(decision.Priority)
		if !ok {
			return decision.Answer{}
		}
		g := r.Game
		if stack := g.StackObjects(); !countered && len(stack) > 0 && stack[0].Controller != r.Seat.PlayerID() {
			for _, opt := range d.Options {
				if opt.Type == interactive.ActionCastSpell && opt.CardName == "Counterspell" {
					countered = true
					target := stack[len(stack)-1].Card.ID()
					return decision.Answer{Action: mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: opt.CardID,
						Choices: &mage.SpellChoices{TargetGroups: [][]uuid.UUID{{target}}}}}
				}
			}
		}
		if countered && !extras && len(g.StackObjects()) == 0 && g.GetStep() == core.EndStep {
			extras = true
			g.PutTokenOnBattlefield(mage.NewCreature("Saproling", "", 1, 1), r.Seat.PlayerID())
			g.AddCountersWithReplacement(bears, core.P1P1, 1, uuid.Nil(), false)
		}
		return decision.Answer{}
	}
	m := narrated(t, []string{"cast giant growth", "pass", "cast giant growth", "done"}, bob, false)
	m.permanent("Forest", m.you)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	m.hand("Giant Growth", m.you)
	bears = m.permanent("Grizzly Bears", m.you)
	m.permanent("Island", m.bob)
	m.permanent("Island", m.bob)
	m.hand("Counterspell", m.bob)
	transcript := m.playTurns(1)
	mustContain(t, transcript,
		"Bob casts Counterspell, targeting Giant Growth.\n",
		"Counterspell resolves.\n",
		"Giant Growth is countered.\n",
		"Giant Growth resolves.\n",
		"Bob creates a Saproling token.\n",
		"Grizzly Bears gets a +1/+1 counter.\n")
	mustNotContain(t, transcript, "Saproling enters the battlefield")
}

func TestReorderCardsKeptOnTop(t *testing.T) {
	s := &script{lines: []string{"top", "top", "island"}}
	interp := text.NewInterpreter(s)
	m := newMatch(t, nil, passEverything, false)
	forest, island := m.card("Forest", m.you), m.card("Island", m.you)
	a := interp.Decide(decision.Request{Game: m.game, Seat: m.you, Decision: decision.ArrangeTop{Cards: []*mage.Card{forest, island}}})
	if len(a.IDs) != 2 || a.IDs[0] != island.ID() || a.IDs[1] != forest.ID() {
		t.Errorf("kept order = %v, want Island then Forest\n%s", a.IDs, s.transcript.String())
	}
	mustContain(t, s.transcript.String(), "> Which card goes on top? island")
}
