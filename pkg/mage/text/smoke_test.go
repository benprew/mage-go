package text_test

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/benprew/mage-go/internal/tui"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai/heuristic"
	"github.com/benprew/mage-go/pkg/mage/text"
)

func playAIGame(t *testing.T, seed uint64, deckA, deckB, turns int) *mage.Game {
	t.Helper()
	newAI := func(name string, deck int) *ai.AIPlayer {
		entries := tui.Archetypes[deck].Entries
		cards := make([]ai.DeckCard, len(entries))
		for i, entry := range entries {
			cards[i] = ai.DeckCard{Name: entry.Name, Count: entry.Count}
		}
		p := ai.NewAIPlayer(name, heuristic.New(ai.InferPersonalityFromDeck(cards)))
		for _, c := range tui.BuildDeckUnshuffled(entries, p.PlayerID()) {
			p.AddToLibrary(c)
		}
		return p
	}
	a, b := newAI("Alice", deckA), newAI("Bob", deckB)
	g := mage.NewGame(a, b)
	g.SetSeed(seed)
	a.ShuffleLibrary()
	b.ShuffleLibrary()
	tui.DrawOpeningHand(a)
	tui.DrawOpeningHand(b)
	decision.Attach(g, decision.AutoPriority)
	g.Run(turns, core.Cleanup, turns)
	return g
}

// babbler answers every question with a random line built from verbs,
// card names in the game, numbers, and noise.
type babbler struct {
	rng   *rand.Rand
	game  *mage.Game
	lines int
}

var babble = []string{
	"play", "cast", "tap", "activate", "sacrifice", "attack", "attack with", "pass", "read", "show hand",
	"show their battlefield", "show graveyard", "options", "done", "cancel", "all", "yes", "no", "1", "2",
	"three", "white", "top", "bottom", "none", "block", "target", "xyzzy", "",
}

func (b *babbler) Tell(...text.Message) {}

func (b *babbler) Ask(text.Message) (string, bool) {
	if b.lines == 0 {
		return "", false
	}
	b.lines--
	line := babble[b.rng.IntN(len(babble))]
	if b.rng.IntN(2) == 0 {
		var names []string
		for _, perm := range b.game.AllBattlefield() {
			names = append(names, perm.Name())
		}
		for _, p := range b.game.AllPlayers() {
			for _, c := range p.Hand() {
				names = append(names, c.Name())
			}
			names = append(names, p.Name())
		}
		if len(names) > 0 {
			line = strings.TrimSpace(line + " " + strings.ToLower(names[b.rng.IntN(len(names))]))
		}
	}
	return line, true
}

func TestInterpreterSurvivesBabble(t *testing.T) {
	for seed := uint64(1); seed <= 10; seed++ {
		b := &babbler{rng: rand.New(rand.NewPCG(seed, seed)), lines: 600}
		you := decision.NewSeat("You", text.NewInterpreter(b))
		entries := tui.Archetypes[int(seed)%len(tui.Archetypes)].Entries
		for _, c := range tui.BuildDeckUnshuffled(entries, you.PlayerID()) {
			you.AddToLibrary(c)
		}
		opp := ai.NewAIPlayer("Bob", heuristic.New(ai.MidrangeWeighted))
		for _, c := range tui.BuildDeckUnshuffled(tui.Archetypes[int(seed+1)%len(tui.Archetypes)].Entries, opp.PlayerID()) {
			opp.AddToLibrary(c)
		}
		g := mage.NewGame(you, opp)
		b.game = g
		g.SetSeed(seed)
		you.ShuffleLibrary()
		opp.ShuffleLibrary()
		tui.DrawOpeningHand(you)
		tui.DrawOpeningHand(opp)
		decision.Attach(g, decision.AutoPriority)
		g.Run(15, core.Cleanup, 15)
		if err := you.Err(); err != nil {
			t.Errorf("seed %d: seat gave up: %v", seed, err)
		}
		t.Logf("seed %d: stopped on turn %d with %d lines unused, life %d/%d", seed, g.CurrentTurn(), b.lines, you.Life(), opp.Life())
	}
}

func TestDescribeRealGames(t *testing.T) {
	for seed := uint64(1); seed <= 6; seed++ {
		g := playAIGame(t, seed, int(seed)%len(tui.Archetypes), int(seed+2)%len(tui.Archetypes), 8)
		for _, viewer := range g.AllPlayers() {
			view := text.For(g, viewer.PlayerID())
			doc := view.Summary()
			for _, p := range g.AllPlayers() {
				id := p.PlayerID()
				doc = append(doc, view.Battlefield(id)...)
				doc = append(doc, view.Hand(id)...)
				doc = append(doc, view.Graveyard(id)...)
				doc = append(doc, view.Exile(id)...)
				for _, card := range p.Hand() {
					_, ok := view.Read(card.ID())
					if mine := id == viewer.PlayerID(); ok != mine {
						t.Errorf("seed %d: Read(card in %s's hand) visible = %t for %s", seed, p.Name(), ok, viewer.Name())
					}
				}
				for _, card := range p.Graveyard() {
					if _, ok := view.Read(card.ID()); !ok {
						t.Errorf("seed %d: Read hid %s in a graveyard", seed, card.Name())
					}
				}
			}
			for _, perm := range g.AllBattlefield() {
				lines, ok := view.Read(perm.ID())
				if !ok {
					t.Errorf("seed %d: Read hid permanent %s", seed, perm.Name())
				}
				doc = append(doc, lines...)
			}
			screen, speech := text.Screen.Lines(doc), text.Speech.Lines(doc)
			if seed == 1 && viewer == g.PlayerAt(0) {
				t.Logf("screen:\n%s", text.Screen.Lines(view.Summary()))
				for _, p := range g.AllPlayers() {
					t.Logf("\n%s\n%s", text.Screen.Lines(view.Battlefield(p.PlayerID())), text.Speech.Lines(view.Hand(p.PlayerID())))
				}
			}
			if screen == "" || speech == "" {
				t.Errorf("seed %d: empty description", seed)
			}
		}
	}
}

func TestNarrateRealGames(t *testing.T) {
	for seed := uint64(1); seed <= 6; seed++ {
		newAI := func(name string, deck int) *ai.AIPlayer {
			p := ai.NewAIPlayer(name, heuristic.New(ai.MidrangeWeighted))
			for _, c := range tui.BuildDeckUnshuffled(tui.Archetypes[deck].Entries, p.PlayerID()) {
				p.AddToLibrary(c)
			}
			return p
		}
		a := newAI("Alice", int(seed)%len(tui.Archetypes))
		b := newAI("Bob", int(seed+1)%len(tui.Archetypes))
		g := mage.NewGame(a, b)
		g.SetSeed(seed)
		a.ShuffleLibrary()
		b.ShuffleLibrary()
		tui.DrawOpeningHand(a)
		tui.DrawOpeningHand(b)
		decision.Attach(g, decision.AutoPriority)
		var outA, outB strings.Builder
		collect := func(out *strings.Builder) func(...text.Message) {
			return func(ms ...text.Message) {
				for _, m := range ms {
					out.WriteString(text.Screen.Render(m) + "\n")
				}
			}
		}
		na := text.NewNarrator(a.PlayerID(), collect(&outA))
		nb := text.NewNarrator(b.PlayerID(), collect(&outB))
		text.Listen(g, na, nb)
		g.Run(15, core.Cleanup, 15)
		na.Flush()
		nb.Flush()
		for viewer, out := range map[string]string{"Alice": outA.String(), "Bob": outB.String()} {
			if strings.Contains(out, "something") {
				t.Errorf("seed %d, %s: narration couldn't name an object:\n%s", seed, viewer, out)
			}
			for line := range strings.SplitSeq(out, "\n") {
				if strings.HasPrefix(line, "Alice draws ") || strings.HasPrefix(line, "Bob draws ") {
					if line != "Alice draws a card." && line != "Bob draws a card." {
						t.Errorf("seed %d, %s: revealed an opponent's draw: %q", seed, viewer, line)
					}
				}
			}
			if !strings.Contains(out, "Turn 2") {
				t.Errorf("seed %d, %s: narration is missing turns:\n%s", seed, viewer, out)
			}
		}
	}
}
