package text_test

import (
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
