package mage

import (
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Random-card primitives. These cover effects that pick a card uniformly at
// random from a zone (Goblin Lore's "discard three cards at random",
// Charmbreaker Devils' "instant or sorcery card chosen at random from your
// graveyard", Ghoulraiser's "Zombie card at random").

// RandIntn returns a random integer in [0, n). For n <= 0 it returns 0 and
// does not consume a scripted result. SetRandomResults can supply deterministic
// raw values for tests; each value is normalized into range with mathematical
// modulo, so negative scripted values wrap from the end of the range. Once the
// scripted values are exhausted, RandIntn uses the process random source.
func (g *Game) RandIntn(n int) int {
	return g.random.RandIntn(n)
}

// Shuffle pseudo-randomizes the order of elements using the game's random source.
func (g *Game) Shuffle(n int, swap func(i, j int)) {
	g.random.Shuffle(n, swap)
}

// RandomPlayer returns one player chosen uniformly at random using the game's
// deterministic random source. It returns nil when the game has no players.
func (g *Game) RandomPlayer() Player {
	if len(g.players) == 0 {
		return nil
	}
	return g.players[g.RandIntn(len(g.players))]
}

// RandomPermanent returns one battlefield permanent chosen uniformly at random
// from those matching filter. A zero-value filter matches every permanent. It
// returns nil without consuming randomness when no permanent matches.
func (g *Game) RandomPermanent(filter ObjectFilter, contexts ...AbilityContext) *Permanent {
	var candidates []*Permanent
	for _, permanent := range g.AllBattlefield() {
		if filter.Match(permanent, g, contexts...) {
			candidates = append(candidates, permanent)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[g.RandIntn(len(candidates))]
}

// RandomDamageTarget returns one creature or player chosen uniformly at random
// from all legal object kinds represented by "any target" in this engine. It
// returns uuid.Nil() without consuming randomness when there are no candidates.
func (g *Game) RandomDamageTarget() uuid.UUID {
	var candidates []uuid.UUID
	for _, permanent := range g.AllBattlefield() {
		if IsCreature.Match(permanent, g) {
			candidates = append(candidates, permanent.ID())
		}
	}
	for _, player := range g.AllPlayers() {
		candidates = append(candidates, player.PlayerID())
	}
	if len(candidates) == 0 {
		return uuid.Nil()
	}
	return candidates[g.RandIntn(len(candidates))]
}

// RandomColor returns one of Magic's five colors chosen uniformly at random
// using the game's deterministic random source.
func (g *Game) RandomColor() Color {
	colors := Colors()
	return colors[g.RandIntn(len(colors))]
}

// RandomSpellOrPermanent returns the source ID of one spell on the stack or
// the ID of one battlefield permanent, chosen uniformly from the combined
// candidates. Abilities on the stack are excluded. It returns uuid.Nil() without
// consuming randomness when there are no candidates.
func (g *Game) RandomSpellOrPermanent() uuid.UUID {
	var candidates []uuid.UUID
	for _, permanent := range g.AllBattlefield() {
		candidates = append(candidates, permanent.ID())
	}
	for _, object := range g.StackObjects() {
		if object.Card != nil && !object.IsAbility {
			candidates = append(candidates, object.SourceID)
		}
	}
	if len(candidates) == 0 {
		return uuid.Nil()
	}
	return candidates[g.RandIntn(len(candidates))]
}

// DiscardAtRandom forces `p` to discard up to n cards from their hand,
// chosen uniformly at random. Returns the discarded cards in the order they
// were discarded. Stops early if the hand empties. Each discard fires
// EvtDiscard via Game.PlayerDiscard, so triggers like Liliana's Caress see
// every card individually.
//
// Unlike the existing DiscardRandom Effect (which targets an opponent),
// this primitive operates on a specific player and is suitable for self-
// discard ("you discard ... at random", as on Goblin Lore).
func (g *Game) DiscardAtRandom(p Player, n int, sources ...uuid.UUID) []*Card {
	var source uuid.UUID
	if len(sources) > 0 {
		source = sources[0]
	}
	if p == nil || n <= 0 {
		return nil
	}
	var discarded []*Card
	for range n {
		hand := p.Hand()
		if len(hand) == 0 {
			break
		}
		idx := g.RandIntn(len(hand))
		card := hand[idx]
		if c, ok := g.PlayerDiscardByEffect(p, card.ID(), source); ok {
			discarded = append(discarded, c)
		} else {
			break
		}
	}
	return discarded
}

// RandomCardFromGraveyard returns one card chosen uniformly at random from
// `p`'s graveyard that matches `filter`. Returns nil if no card matches or
// the graveyard is empty. The card is NOT removed from the graveyard;
// callers that need to move it use p.RemoveFromGraveyard(card.ID()).
//
// Use a zero-value ObjectFilter (or one whose Match always returns true) for
// "any card" — Charmbreaker Devils and similar specify a card type, while
// Ghoulraiser-style filters narrow further by subtype.
func (g *Game) RandomCardFromGraveyard(p Player, filter ObjectFilter) *Card {
	if p == nil {
		return nil
	}
	var candidates []*Card
	for _, c := range p.Graveyard() {
		if filter.Match(c, g) {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[g.RandIntn(len(candidates))]
}

// RandomCardFromHand returns one card chosen uniformly at random from `p`'s
// hand that matches `filter`. Returns nil if no card matches. The card is
// NOT removed from the hand; callers move it themselves. Useful for "reveal
// a card at random from your hand" patterns and AI heuristics that need a
// random hand card.
func (g *Game) RandomCardFromHand(p Player, filter ObjectFilter) *Card {
	if p == nil {
		return nil
	}
	var candidates []*Card
	for _, c := range p.Hand() {
		if filter.Match(c, g) {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	return candidates[g.RandIntn(len(candidates))]
}
