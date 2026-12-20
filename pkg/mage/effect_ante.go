package mage

import (
	"uuid"

	"github.com/benprew/mage-go/pkg/mage/core"
)

// AnteCardTarget selects one card in the shared ante zone.
type AnteCardTarget struct {
	BaseTarget
}

// TargetCardInAnte selects one card in the shared ante zone.
func TargetCardInAnte() Target {
	return &AnteCardTarget{BaseTarget: BaseTarget{min: 1, max: 1}}
}

func (t *AnteCardTarget) Possible(_ uuid.UUID, _ *Card, g *Game) []uuid.UUID {
	cards, err := g.AnteCards()
	if err != nil {
		return nil
	}
	possible := make([]uuid.UUID, 0, len(cards))
	for _, card := range cards {
		possible = append(possible, card.ID())
	}
	return possible
}

// AnteLibraryTopEffect antes the top card of selected players' libraries.
type AnteLibraryTopEffect struct {
	selector PlayerSelector
}

// AnteLibraryTop antes the top card of each selected player's library. It
// defaults to the effect controller. A card that player does not own cannot
// be anted, and one failed ante does not prevent later selected players from
// performing the action.
func AnteLibraryTop() *AnteLibraryTopEffect {
	return &AnteLibraryTopEffect{}
}

func (e *AnteLibraryTopEffect) Targeting(selector PlayerSelector) *AnteLibraryTopEffect {
	e.selector = selector
	return e
}

func (*AnteLibraryTopEffect) Text() string                 { return "ante the top card of the library" }
func (*AnteLibraryTopEffect) Properties() EffectProperties { return EffectProperties{} }

func (e *AnteLibraryTopEffect) Apply(ctx *EffectContext) error {
	selector := e.selector
	if selector == nil {
		selector = SelectController()
	}
	for _, playerID := range selector.Select(ctx) {
		player := ctx.Game.GetPlayer(playerID)
		if player == nil || len(player.Library()) == 0 {
			continue
		}
		_ = ctx.Game.MoveToAnte(playerID, player.Library()[0].ID())
	}
	return nil
}

type exchangeTargetAnteCardWithLibraryTopEffect struct{}

// ExchangeTargetAnteCardWithLibraryTop gives the controller ownership of the
// targeted card in the shared ante zone and exchanges that card with the top
// card of the controller's library. If the controller cannot ante the top card
// of the library, ownership still changes without moving either card.
func ExchangeTargetAnteCardWithLibraryTop() Effect {
	return &exchangeTargetAnteCardWithLibraryTopEffect{}
}

func (*exchangeTargetAnteCardWithLibraryTopEffect) Text() string {
	return "you own target card in the ante and exchange that card with the top card of your library"
}
func (*exchangeTargetAnteCardWithLibraryTopEffect) Properties() EffectProperties {
	return EffectProperties{}
}

func (*exchangeTargetAnteCardWithLibraryTopEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 || ctx.legacyTargets()[0] == uuid.Nil() {
		return nil
	}
	targetID := ctx.legacyTargets()[0]
	anteCard := ctx.Game.FindCardAnywhere(targetID)
	if anteCard == nil || ctx.Game.CardZone(targetID) != core.ZoneAnte {
		return nil
	}
	if err := ctx.Game.ChangeOwner(targetID, ctx.Controller); err != nil {
		return err
	}
	player := ctx.Game.GetPlayer(ctx.Controller)
	if player == nil || len(player.Library()) == 0 {
		return nil
	}
	top := player.Library()[0]
	if top.Owner() != ctx.Controller {
		return nil
	}
	if err := ctx.Game.MoveToAnte(ctx.Controller, top.ID()); err != nil {
		return err
	}
	anteCard, err := ctx.Game.RemoveFromAnte(anteCard.ID(), core.ZoneLibrary)
	if err != nil {
		return err
	}
	player.SetLibrary(append([]*Card{anteCard}, player.Library()...))
	return nil
}
