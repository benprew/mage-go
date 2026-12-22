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

// narrated is a match whose interpreter also narrates the game to you.
func narrated(t *testing.T, lines []string, bob decision.DeciderFunc, bobFirst bool) *match {
	t.Helper()
	s := &script{lines: lines}
	interp := text.NewInterpreter(s)
	m := &match{t: t, script: s}
	m.you = decision.NewSeat("You", interp)
	m.bob = decision.NewSeat("Bob", bob)
	for _, seat := range []*decision.Seat{m.you, m.bob} {
		for range 10 {
			seat.AddToLibrary(m.card("Island", seat))
		}
	}
	if bobFirst {
		m.game = mage.NewGame(m.bob, m.you)
	} else {
		m.game = mage.NewGame(m.you, m.bob)
	}
	m.game.SetTurn(0)
	decision.Attach(m.game, nil)
	narrator := text.NewNarrator(m.you.PlayerID(), s.Tell)
	interp.SetNarrator(narrator)
	text.Listen(m.game, narrator)
	return m
}

func (m *match) playTurns(n int) string {
	m.game.SetTurn(1)
	m.game.Run(n, core.Cleanup, n)
	return m.script.transcript.String()
}

func mustNotContain(t *testing.T, transcript string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if strings.Contains(transcript, part) {
			t.Errorf("transcript has %q:\n%s", part, transcript)
		}
	}
}

func TestNarrateSpellAndCombat(t *testing.T) {
	m := narrated(t, []string{"cast bolt", "wall", "attack", "grizzly bears", "done"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Wall of Wood", m.bob)
	transcript := m.playTurns(2)
	mustContain(t, transcript,
		"You cast Lightning Bolt, targeting Wall of Wood.\n",
		"Lightning Bolt deals 3 damage to Wall of Wood.\n",
		"Wall of Wood dies.\n",
		"Grizzly Bears is attacking.\n",
		"Bob doesn't block.\n",
		"Grizzly Bears deals 2 damage to Bob. Bob has 18 life.\n",
		"Turn 2, Bob's turn.\n",
		"Bob draws a card.\n")
	mustNotContain(t, transcript, "loses 2 life", "You attack with", "enters the battlefield")
}

func TestNarrateOpponentsTurn(t *testing.T) {
	var giant *mage.Permanent
	played, cast := false, false
	bob := func(r decision.Request) decision.Answer {
		switch d := r.Decision.(type) {
		case decision.Priority:
			for _, opt := range d.Options {
				switch {
				case !played && opt.Type == interactive.ActionPlayLand:
					played = true
					return decision.Answer{Action: mage.PriorityAction{Type: mage.PriorityPlayLand, CardID: opt.CardID}}
				case played && !cast && opt.Type == interactive.ActionCastSpell:
					cast = true
					return decision.Answer{Action: mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: opt.CardID}}
				}
			}
		case decision.DeclareAttackers:
			return decision.Answer{IDs: []uuid.UUID{giant.ID()}}
		}
		return decision.Answer{}
	}
	m := narrated(t, []string{"grizzly bears", "done"}, bob, true)
	m.permanent("Forest", m.bob)
	m.hand("Forest", m.bob)
	m.hand("Grizzly Bears", m.bob)
	giant = m.permanent("Hill Giant", m.bob)
	giant.RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.playTurns(1)
	mustContain(t, transcript,
		"Bob plays Forest.\n",
		"Bob casts Grizzly Bears.\n",
		"Grizzly Bears enters the battlefield.\n",
		"Bob attacks with Hill Giant.\n",
		"> Which creature blocks? grizzly bears\n",
		"Hill Giant deals 3 damage to Grizzly Bears.\n",
		"Grizzly Bears dies.\n")
	mustNotContain(t, transcript, "Forest enters the battlefield")
	if n := strings.Count(transcript, "Bob attacks with Hill Giant."); n != 1 {
		t.Errorf("the attack was announced %d times, want once:\n%s", n, transcript)
	}
}

func TestNarrateYourDraw(t *testing.T) {
	m := narrated(t, nil, passEverything, true)
	transcript := m.playTurns(2)
	mustContain(t, transcript, "Turn 2, your turn.\n", "You draw Island.\n")
}

func TestNarrationTagsTurnsAndCards(t *testing.T) {
	m := narrated(t, []string{"cast bolt", "wall"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	m.permanent("Wall of Wood", m.bob)
	var tagged strings.Builder
	narrator := text.NewNarrator(m.you.PlayerID(), func(ms ...text.Message) {
		tagged.WriteString(text.Tagged(text.Screen).Lines(ms) + "\n")
	})
	text.Listen(m.game, narrator)
	m.playTurns(2)
	mustContain(t, tagged.String(),
		"<turn>Turn 1, your turn.</turn>\n",
		"You cast <card>Lightning Bolt</card>, targeting <card>Wall of Wood</card>.\n",
		"<turn>Turn 2, Bob's turn.</turn>\n")
}

func TestPromptsTagCardNames(t *testing.T) {
	s := &script{lines: []string{"cast bolt", "bob"}}
	tagged := &taggedScript{script: s}
	m := newMatch(t, nil, passEverything, false)
	m.you = decision.NewSeat("You", text.NewInterpreter(tagged))
	m.game = mage.NewGame(m.you, m.bob)
	for range 10 {
		m.you.AddToLibrary(m.card("Island", m.you))
	}
	m.game.SetTurn(0)
	decision.Attach(m.game, nil)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	m.play()
	mustContain(t, tagged.out.String(), "> <card>Lightning Bolt</card>: choose a target. bob")
}

// taggedScript is a script whose output is rendered with tags.
type taggedScript struct {
	script *script
	out    strings.Builder
}

func (s *taggedScript) Tell(lines ...text.Message) {
	s.out.WriteString(text.Tagged(text.Screen).Lines(lines) + "\n")
}

func (s *taggedScript) Ask(prompt text.Message) (string, bool) {
	line, ok := s.script.Ask(prompt)
	s.out.WriteString("> " + text.Tagged(text.Screen).Render(prompt) + " " + line + "\n")
	return line, ok
}
