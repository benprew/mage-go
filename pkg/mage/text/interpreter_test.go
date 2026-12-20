package text_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/text"
)

// script answers questions from a list of lines and keeps a transcript.
type script struct {
	lines      []string
	transcript strings.Builder
}

func (s *script) Tell(lines ...text.Message) {
	for _, line := range lines {
		s.transcript.WriteString(text.Screen.Render(line) + "\n")
	}
}

func (s *script) Ask(prompt text.Message) (string, bool) {
	s.transcript.WriteString("> " + text.Screen.Render(prompt))
	if len(s.lines) == 0 {
		s.transcript.WriteString("\n")
		return "", false
	}
	line := s.lines[0]
	s.lines = s.lines[1:]
	s.transcript.WriteString(" " + line + "\n")
	return line, true
}

func passEverything(decision.Request) decision.Answer { return decision.Answer{} }

// match is a one-turn game between a seat played through the interpreter and
// a scripted opponent.
type match struct {
	t      *testing.T
	game   *mage.Game
	you    *decision.Seat
	bob    *decision.Seat
	script *script
}

// newMatch seats you and Bob; Bob takes the first turn when bobFirst is set.
func newMatch(t *testing.T, lines []string, bob decision.DeciderFunc, bobFirst bool) *match {
	t.Helper()
	s := &script{lines: lines}
	m := &match{t: t, script: s}
	m.you = decision.NewSeat("You", text.NewInterpreter(s))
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
	return m
}

func (m *match) card(name string, owner *decision.Seat) *mage.Card {
	m.t.Helper()
	c, err := mage.CreateCard(name)
	if err != nil {
		m.t.Fatalf("create %s: %v", name, err)
	}
	c.SetOwner(owner.PlayerID())
	return c
}

func (m *match) permanent(name string, owner *decision.Seat) *mage.Permanent {
	m.t.Helper()
	return m.game.PutOnBattlefieldForSetup(m.card(name, owner), owner.PlayerID())
}

func (m *match) hand(name string, owner *decision.Seat) {
	m.t.Helper()
	owner.AddToHand(m.card(name, owner))
}

func (m *match) play() string {
	m.game.SetTurn(1)
	m.game.Run(1, core.Cleanup, 1)
	return m.script.transcript.String()
}

func mustContain(t *testing.T, transcript string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(transcript, part) {
			t.Errorf("transcript lacks %q:\n%s", part, transcript)
		}
	}
}

func TestCastSpellAtOpponent(t *testing.T) {
	m := newMatch(t, []string{"cast bolt", "bob"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	transcript := m.play()
	if got := m.bob.Life(); got != 17 {
		t.Errorf("Bob's life = %d, want 17\n%s", got, transcript)
	}
	mustContain(t, transcript, "> Lightning Bolt: choose a target. bob")
}

func TestPlayLand(t *testing.T) {
	m := newMatch(t, []string{"play forest"}, passEverything, false)
	m.hand("Forest", m.you)
	m.hand("Lightning Bolt", m.you)
	transcript := m.play()
	if len(m.you.Hand()) != 1 {
		t.Errorf("hand = %d cards, want 1 after playing Forest\n%s", len(m.you.Hand()), transcript)
	}
}

func TestAmbiguousNameAsksWhichOne(t *testing.T) {
	m := newMatch(t, []string{"cast giant growth", "grizzly bears", "2"}, passEverything, false)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	mine := m.permanent("Grizzly Bears", m.you)
	theirs := m.permanent("Grizzly Bears", m.bob)
	transcript := m.play()
	mustContain(t, transcript, "Which Grizzly Bears?", "1. Grizzly Bears, ", "2. Grizzly Bears, ")
	chosen, other := mine, theirs
	if strings.Contains(transcript, "2. Grizzly Bears, Bob's") {
		chosen, other = theirs, mine
	}
	if chosen.CurrentPower(m.game) != 5 || other.CurrentPower(m.game) != 2 {
		t.Errorf("powers = chosen %d, other %d; want 5 and 2\n%s", chosen.CurrentPower(m.game), other.CurrentPower(m.game), transcript)
	}
}

func TestIdenticalCandidatesNeedNoQuestion(t *testing.T) {
	m := newMatch(t, []string{"cast bolt", "grizzly bears"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	m.permanent("Grizzly Bears", m.bob)
	m.permanent("Grizzly Bears", m.bob)
	transcript := m.play()
	if strings.Contains(transcript, "Which") {
		t.Errorf("asked which of two identical bears:\n%s", transcript)
	}
	if got := len(m.bob.Graveyard()); got != 1 {
		t.Errorf("Bob's graveyard = %d cards, want 1\n%s", got, transcript)
	}
}

func TestUnknownCardIsExplained(t *testing.T) {
	m := newMatch(t, []string{"cast giant growth"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	transcript := m.play()
	mustContain(t, transcript, `You can't cast "giant growth" now.`)
}

func TestAttackDialogue(t *testing.T) {
	m := newMatch(t, []string{"attack", "grizzly bears", "serra angel", "done"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Serra Angel", m.you).RevokeBaseAttr(core.AttrSummonSick)
	transcript := m.play()
	mustContain(t, transcript, "> Attack with what? grizzly bears", "> Okay. What else? serra angel", "Grizzly Bears and Serra Angel are attacking.")
	if got := m.bob.Life(); got != 14 {
		t.Errorf("Bob's life = %d, want 14\n%s", got, transcript)
	}
}

func TestAttackCancel(t *testing.T) {
	m := newMatch(t, []string{"attack", "grizzly bears", "cancel"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	transcript := m.play()
	mustContain(t, transcript, "Okay. No creatures are attacking.")
	if got := m.bob.Life(); got != 20 {
		t.Errorf("Bob's life = %d, want 20\n%s", got, transcript)
	}
}

func TestBlockDialogue(t *testing.T) {
	var giant *mage.Permanent
	bob := func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); ok {
			return decision.Answer{IDs: []uuid.UUID{giant.ID()}}
		}
		return decision.Answer{}
	}
	m := newMatch(t, []string{"grizzly bears", "done"}, bob, true)
	giant = m.permanent("Hill Giant", m.bob)
	giant.RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	mustContain(t, transcript, "Bob attacks with Hill Giant.", "> Which creature blocks? grizzly bears", "Grizzly Bears blocks Hill Giant.")
	if got := m.you.Life(); got != 20 {
		t.Errorf("your life = %d, want 20\n%s", got, transcript)
	}
	if got := len(m.you.Graveyard()); got != 1 {
		t.Errorf("your graveyard = %d cards, want the blocking bear\n%s", got, transcript)
	}
}

func TestReadShowAndUnknownCommands(t *testing.T) {
	m := newMatch(t, []string{"read lightning bolt", "show my hand", "frobnicate"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	transcript := m.play()
	mustContain(t, transcript,
		"Lightning Bolt deals 3 damage to any target.",
		"Your hand:\n  Lightning Bolt, {R}, instant",
		`I didn't understand "frobnicate". Say help for the commands.`)
	if !m.you.Quitting() {
		t.Error("the seat should quit when the script runs out")
	}
}

func TestEndTurnPassesUntilTheNextTurn(t *testing.T) {
	for _, command := range []string{"end turn", "end", "end my turn"} {
		m := newMatch(t, []string{command}, passEverything, false)
		m.permanent("Forest", m.you)
		m.hand("Giant Growth", m.you)
		m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
		m.game.SetTurn(1)
		m.game.Run(2, core.Cleanup, 2)
		transcript := m.script.transcript.String()
		prompts := strings.Split(strings.TrimSpace(transcript), "\n> ")
		if len(prompts) < 2 || !strings.HasPrefix(prompts[1], "Bob's upkeep.") {
			t.Errorf("%q: next question wasn't on Bob's turn:\n%s", command, transcript)
		}
		if strings.Contains(transcript, "Attack with what?") {
			t.Errorf("%q: asked about attacking after ending the turn:\n%s", command, transcript)
		}
		if got := m.bob.Life(); got != 20 {
			t.Errorf("%q: Bob's life = %d, want 20", command, got)
		}
	}
}

func TestEndTurnStopsForOpponentsSpell(t *testing.T) {
	var bolt *mage.Card
	cast := false
	bob := func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.Priority); ok && !cast && r.Game.GetStep() == core.EndStep {
			cast = true
			return decision.Answer{Action: mage.PriorityAction{
				Type:    mage.PriorityCastSpell,
				CardID:  bolt.ID(),
				Targets: []uuid.UUID{r.Game.PlayerAt(0).PlayerID()},
			}}
		}
		return decision.Answer{}
	}
	m := newMatch(t, []string{"end", "pass"}, bob, false)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	m.permanent("Grizzly Bears", m.you)
	m.permanent("Mountain", m.bob)
	bolt = m.card("Lightning Bolt", m.bob)
	m.bob.AddToHand(bolt)
	transcript := m.play()
	mustContain(t, transcript, "> Your end step. On the stack: Lightning Bolt, Bob's, targeting you. What do you do? pass")
}

func TestEndTurnDuringAttackDeclaration(t *testing.T) {
	m := newMatch(t, []string{"end"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	m.game.SetTurn(1)
	m.game.Run(2, core.Cleanup, 2)
	transcript := m.script.transcript.String()
	if n := strings.Count(transcript, "Attack with what?"); n != 1 {
		t.Errorf("asked to attack %d times, want once:\n%s", n, transcript)
	}
	if m.you.Quitting() {
		t.Errorf("the seat ran out of answers; \"end\" wasn't taken as ending the turn:\n%s", transcript)
	}
	if got := m.bob.Life(); got != 20 {
		t.Errorf("Bob's life = %d, want 20", got)
	}
}

func TestCommandsDuringAttackDeclaration(t *testing.T) {
	m := newMatch(t, []string{"play forest", "pass"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	transcript := m.play()
	mustContain(t, transcript, "You're choosing attackers now. Name a creature, or say done.\n")
	if strings.Count(transcript, "Attack with what?") != 2 || m.you.Quitting() {
		t.Errorf("\"pass\" should end the attack declaration:\n%s", transcript)
	}
}

func TestStepIsAnnouncedWhenAutoPassingStops(t *testing.T) {
	m := newMatch(t, []string{"grizzly bears", "done"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	transcript := m.play()
	mustContain(t, transcript, "Your declare attackers step.\n> Attack with what? grizzly bears")
}

func TestStepIsAnnouncedBeforeBlocking(t *testing.T) {
	var giant *mage.Permanent
	bob := func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); ok {
			return decision.Answer{IDs: []uuid.UUID{giant.ID()}}
		}
		return decision.Answer{}
	}
	m := newMatch(t, []string{"done"}, bob, true)
	giant = m.permanent("Hill Giant", m.bob)
	giant.RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	mustContain(t, transcript, "Bob's declare blockers step.\n")
}

func TestAnnouncedStepIsNotRepeated(t *testing.T) {
	m := newMatch(t, []string{"cast bolt", "bob"}, passEverything, false)
	m.permanent("Mountain", m.you)
	m.hand("Lightning Bolt", m.you)
	transcript := m.play()
	mustNotContain(t, transcript, "\nYour upkeep.\n")
	mustContain(t, transcript, "> Lightning Bolt: choose a target. bob")
}

func TestEndAllPassesThroughOpponentsSpells(t *testing.T) {
	var bolt *mage.Card
	cast := false
	bob := func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.Priority); ok && !cast && r.Game.GetStep() == core.EndStep {
			cast = true
			return decision.Answer{Action: mage.PriorityAction{
				Type:    mage.PriorityCastSpell,
				CardID:  bolt.ID(),
				Targets: []uuid.UUID{r.Game.PlayerAt(0).PlayerID()},
			}}
		}
		return decision.Answer{}
	}
	m := newMatch(t, []string{"end all"}, bob, false)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	m.permanent("Grizzly Bears", m.you)
	m.permanent("Mountain", m.bob)
	bolt = m.card("Lightning Bolt", m.bob)
	m.bob.AddToHand(bolt)
	m.game.SetTurn(1)
	m.game.Run(2, core.Cleanup, 2)
	transcript := m.script.transcript.String()
	if !cast {
		t.Fatal("Bob never cast Lightning Bolt")
	}
	mustNotContain(t, transcript, "On the stack: Lightning Bolt")
	prompts := strings.Split(strings.TrimSpace(transcript), "\n> ")
	if len(prompts) < 2 || !strings.HasPrefix(prompts[1], "Bob's upkeep.") {
		t.Errorf("next question wasn't on Bob's turn:\n%s", transcript)
	}
}

func TestHelpExplainsHowToFinish(t *testing.T) {
	m := newMatch(t, []string{"grizzly bears", "help", "done"}, passEverything, false)
	m.permanent("Grizzly Bears", m.you).RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Serra Angel", m.you).RevokeBaseAttr(core.AttrSummonSick)
	transcript := m.play()
	mustContain(t, transcript, "> Okay. What else? help\nYou're declaring attackers. Name a creature to add it to the attack, or say done to finish,")
}

func TestHelpDuringBlocks(t *testing.T) {
	var giant *mage.Permanent
	bob := func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); ok {
			return decision.Answer{IDs: []uuid.UUID{giant.ID()}}
		}
		return decision.Answer{}
	}
	m := newMatch(t, []string{"help", "done"}, bob, true)
	giant = m.permanent("Hill Giant", m.bob)
	giant.RevokeBaseAttr(core.AttrSummonSick)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	mustContain(t, transcript, "> Which creature blocks? help\nYou're declaring blockers. Name a creature to block with it, or say done to finish")
}

func TestEmptyLinePasses(t *testing.T) {
	m := newMatch(t, []string{""}, passEverything, false)
	m.permanent("Forest", m.you)
	m.hand("Giant Growth", m.you)
	m.permanent("Grizzly Bears", m.you)
	transcript := m.play()
	prompts := strings.Split(strings.TrimSpace(transcript), "\n> ")
	if len(prompts) < 2 || strings.HasPrefix(prompts[1], "Your upkeep.") {
		t.Errorf("an empty line didn't pass priority:\n%s", transcript)
	}
	mustNotContain(t, transcript, "You: 20 life")
}
