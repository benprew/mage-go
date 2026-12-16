package mage

import (
	"fmt"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// WithGraveyardActivatedAbility attaches a graveyard-zone activated ability to
// a card (CR 113.6). The ability defaults to sorcery speed and runs through
// the shared activated-ability pipeline.
func WithGraveyardActivatedAbility(effect Effect, cost Cost, opts ...AbilityOption) CardOption {
	return func(c *Card) {
		allOpts := make([]AbilityOption, 0, len(opts)+2)
		allOpts = append(allOpts, WithSorcerySpeed())
		allOpts = append(allOpts, opts...)
		allOpts = append(allOpts, WithActivationZone(ZoneGraveyard))
		c.AddAbility(NewActivatedAbility(effect, cost, allOpts...))
	}
}

func graveyardActivatedAction(a Ability) (*ActionDefinition, bool) {
	if action, ok := UnwrapAbility(a).(*ActionDefinition); ok && action.Kind() == ActionActivated && action.ActivationZone() == ZoneGraveyard {
		return action, true
	}
	return nil, false
}

// ExileSelfFromGraveyardCost exiles the source card from its owner's graveyard.
func ExileSelfFromGraveyardCost() Cost { return &exileSelfFromGraveyardCost{} }

type exileSelfFromGraveyardCost struct{}

func (c *exileSelfFromGraveyardCost) CanPay(sourceID, _ uuid.UUID, g *Game) bool {
	for _, p := range g.AllPlayers() {
		for _, card := range p.Graveyard() {
			if card.ID() == sourceID {
				return true
			}
		}
	}
	return false
}

func (c *exileSelfFromGraveyardCost) Pay(sourceID, _ uuid.UUID, g *Game) error {
	for _, p := range g.AllPlayers() {
		for _, card := range p.Graveyard() {
			if card.ID() == sourceID {
				if removed, ok := g.MoveFromGraveyard(p.PlayerID(), sourceID, ZoneExile); ok {
					g.ExileCard(removed, sourceID)
					return nil
				}
			}
		}
	}
	return fmt.Errorf("source card not found in any graveyard")
}

func (c *exileSelfFromGraveyardCost) Text() string { return "Exile this card from your graveyard" }

// ActivateGraveyardAbility activates the indexed graveyard-zone ability of
// cardID controlled by playerID through the shared activation pipeline.
func (g *Game) ActivateGraveyardAbility(playerID, cardID uuid.UUID, abilityIdx int, targets []uuid.UUID) error {
	if g.GetPlayer(playerID) == nil {
		return ErrPlayerNotFound
	}
	card := g.findCardInZone(playerID, cardID, ZoneGraveyard)
	if card == nil {
		return fmt.Errorf("card %s not in %s graveyard", cardID, playerID)
	}
	if abilityIdx < 0 || abilityIdx >= len(card.abilities) {
		return fmt.Errorf("invalid ability index %d", abilityIdx)
	}
	gaa, ok := graveyardActivatedAction(card.abilities[abilityIdx])
	if !ok {
		return fmt.Errorf("ability %d is not a graveyard-zone activated ability", abilityIdx)
	}
	return g.activateAction(playerID, cardID, card, uuid.Nil(), abilityIdx, gaa, targets, nil)
}

// FindGraveyardActivatableCard returns (cardID, abilityIdx) for the first card
// in playerID's graveyard whose graveyard-zone activated ability matches name
// and is currently activatable.
func (g *Game) FindGraveyardActivatableCard(playerID uuid.UUID, name string) (uuid.UUID, int, bool) {
	pl := g.GetPlayer(playerID)
	if pl == nil {
		return uuid.Nil(), -1, false
	}
	for _, c := range pl.Graveyard() {
		if name != "" && c.Name() != name {
			continue
		}
		for i, a := range c.abilities {
			gaa, ok := graveyardActivatedAction(a)
			if !ok {
				continue
			}
			if gaa.CanActivate(AbilityContext{SourceID: c.ID(), Controller: playerID, AbilityIndex: i}, g) {
				return c.ID(), i, true
			}
		}
	}
	return uuid.Nil(), -1, false
}
