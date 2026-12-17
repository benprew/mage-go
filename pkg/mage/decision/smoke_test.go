package decision_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/internal/tui"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai/heuristic"
)

// randomDecider gives random legal-looking answers, so whole games exercise
// every decision the engine asks of a seat.
func randomDecider(rng *rand.Rand, asked map[string]int) decision.DeciderFunc {
	pick := func(ids []uuid.UUID, minimum, maximum int) []uuid.UUID {
		shuffled := slices.Clone(ids)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		maximum = min(maximum, len(shuffled))
		if maximum <= minimum {
			return shuffled[:maximum]
		}
		return shuffled[:minimum+rng.IntN(maximum-minimum+1)]
	}
	return func(r decision.Request) decision.Answer {
		asked[fmt.Sprintf("%T", r.Decision)]++
		switch d := r.Decision.(type) {
		case decision.Priority:
			if r.Problem != nil {
				return decision.Answer{}
			}
			return decision.Answer{Action: randomAction(rng, d.Options)}
		case decision.DeclareAttackers:
			ids := make([]uuid.UUID, len(d.Eligible))
			for i, perm := range d.Eligible {
				ids[i] = perm.ID()
			}
			return decision.Answer{IDs: pick(ids, 0, len(ids))}
		case decision.DeclareBlockers:
			var blocks []mage.BlockAssignment
			for _, blocker := range d.Eligible {
				attacker := d.Attackers[rng.IntN(len(d.Attackers))]
				if rng.IntN(2) == 0 && mage.CanBlock(blocker, attacker, r.Game) {
					blocks = append(blocks, mage.BlockAssignment{BlockerID: blocker.ID(), AttackerID: attacker.ID()})
				}
			}
			if r.Problem != nil {
				blocks = nil
			}
			return decision.Answer{Blocks: blocks}
		case decision.AssignCombatDamage:
			order := make([]uuid.UUID, len(d.Blockers))
			for i, blocker := range d.Blockers {
				order[i] = blocker.ID()
			}
			return decision.Answer{IDs: order, Damage: map[uuid.UUID]int{order[0]: d.Power}}
		case decision.ChooseTargets:
			return decision.Answer{IDs: pick(d.Possible, d.Min, d.Max)}
		case decision.ChooseMode:
			return decision.Answer{Index: rng.IntN(len(d.Modes))}
		case decision.ChoosePermanent:
			return decision.Answer{IDs: []uuid.UUID{d.Candidates[rng.IntN(len(d.Candidates))].ID()}}
		case decision.ChooseCards:
			ids := make([]uuid.UUID, len(d.Candidates))
			for i, card := range d.Candidates {
				ids[i] = card.ID()
			}
			return decision.Answer{IDs: pick(ids, d.Min, d.Max)}
		case decision.ChooseColor:
			return decision.Answer{Color: core.White + core.Color(rng.IntN(5))}
		case decision.ChooseNumber:
			return decision.Answer{Number: d.Min + rng.IntN(d.Max-d.Min+1)}
		case decision.ChooseString:
			return decision.Answer{Text: d.Options[rng.IntN(len(d.Options))]}
		case decision.May:
			return decision.Answer{Yes: rng.IntN(2) == 0}
		case decision.DistributeDamage:
			damage := map[uuid.UUID]int{d.Possible[0]: d.Total}
			return decision.Answer{Damage: damage}
		case decision.ArrangeTop:
			kept := make([]uuid.UUID, len(d.Cards))
			for i, card := range d.Cards {
				kept[i] = card.ID()
			}
			return decision.Answer{IDs: kept}
		}
		return decision.Answer{}
	}
}

func randomAction(rng *rand.Rand, options []interactive.ActionOption) mage.PriorityAction {
	option := options[rng.IntN(len(options))]
	if option.NeedsX || (option.NeedsTarget && len(option.ValidTargets) == 0) {
		return mage.PriorityAction{Type: mage.PriorityPass}
	}
	var targets []uuid.UUID
	if option.NeedsTarget {
		targets = []uuid.UUID{option.ValidTargets[rng.IntN(len(option.ValidTargets))]}
	}
	switch option.Type {
	case interactive.ActionPlayLand:
		return mage.PriorityAction{Type: mage.PriorityPlayLand, CardID: option.CardID}
	case interactive.ActionCastSpell:
		return mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: option.CardID, Targets: targets}
	case interactive.ActionActivateAbility:
		return mage.PriorityAction{Type: mage.PriorityActivateAbility, PermanentID: option.PermanentID, AbilityIdx: option.AbilityIndex, Targets: targets}
	}
	return mage.PriorityAction{Type: mage.PriorityPass}
}

// playRandomGame plays a seat with a random decider against the heuristic AI
// and returns a summary of how the game went.
func playRandomGame(t *testing.T, seed uint64, deckA, deckB int, asked map[string]int) string {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, seed))
	you := decision.NewSeat("You", randomDecider(rng, asked))
	entries := tui.Archetypes[deckB].Entries
	opp := ai.NewAIPlayer("AI", heuristic.New(ai.InferPersonalityFromDeck(deckCards(entries))))
	for _, c := range tui.BuildDeckUnshuffled(tui.Archetypes[deckA].Entries, you.PlayerID()) {
		you.AddToLibrary(c)
	}
	for _, c := range tui.BuildDeckUnshuffled(entries, opp.PlayerID()) {
		opp.AddToLibrary(c)
	}
	g := mage.NewGame(you, opp)
	g.SetSeed(seed)
	you.ShuffleLibrary()
	opp.ShuffleLibrary()
	tui.DrawOpeningHand(you)
	tui.DrawOpeningHand(opp)
	decision.Attach(g, decision.AutoPriority)
	g.Run(12, core.Cleanup, 12)
	if err := you.Err(); err != nil {
		t.Fatalf("seed %d: seat gave up: %v", seed, err)
	}
	board := make([]string, 0, len(g.AllBattlefield()))
	for _, perm := range g.AllBattlefield() {
		board = append(board, fmt.Sprintf("%s:%t:%d", perm.Name(), perm.Tapped, perm.Damage))
	}
	return fmt.Sprintf("turn=%d life=%d/%d hand=%d/%d gy=%d/%d board=%s",
		g.CurrentTurn(), you.Life(), opp.Life(), len(you.Hand()), len(opp.Hand()),
		len(you.Graveyard()), len(opp.Graveyard()), strings.Join(board, ","))
}

func deckCards(entries []tui.DeckEntry) []ai.DeckCard {
	cards := make([]ai.DeckCard, len(entries))
	for i, entry := range entries {
		cards[i] = ai.DeckCard{Name: entry.Name, Count: entry.Count}
	}
	return cards
}

func TestRandomSeatPlaysWholeGamesAgainstAI(t *testing.T) {
	asked := map[string]int{}
	for seed := uint64(1); seed <= 12; seed++ {
		deckA, deckB := int(seed)%len(tui.Archetypes), int(seed/2)%len(tui.Archetypes)
		first := playRandomGame(t, seed, deckA, deckB, asked)
		second := playRandomGame(t, seed, deckA, deckB, map[string]int{})
		if first != second {
			t.Errorf("seed %d diverged:\n%s\n%s", seed, first, second)
		}
	}
	for _, kind := range []string{"decision.Priority", "decision.DeclareAttackers", "decision.DeclareBlockers"} {
		if asked[kind] == 0 {
			t.Errorf("no %s decisions were asked; asked = %v", kind, asked)
		}
	}
	t.Logf("decisions asked: %v", asked)
}
