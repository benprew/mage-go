package mage

import (
	"slices"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage/core"
)

func anteEffectTestGame(t *testing.T) (*Game, *BasePlayer, *BasePlayer) {
	t.Helper()
	a := NewBasePlayer("A")
	b := NewBasePlayer("B")
	g, err := NewGameWithAnte(a, b, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g, a, b
}

func TestTargetCardInAnteIncludesAllSharedAnteCards(t *testing.T) {
	g, a, b := anteEffectTestGame(t)
	ownCard := ownedTestCard(a.PlayerID(), "own ante")
	oppCard := ownedTestCard(b.PlayerID(), "opp ante")
	a.SetAnte([]*Card{ownCard})
	b.SetAnte([]*Card{oppCard})

	target := TargetCardInAnte()
	possible := target.Possible(a.PlayerID(), ownedTestCard(a.PlayerID(), "source"), g)
	if len(possible) != 2 || !slices.Contains(possible, ownCard.ID()) || !slices.Contains(possible, oppCard.ID()) {
		t.Fatalf("possible targets = %v, want both ante cards", possible)
	}
}

func TestAnteLibraryTopTargetsControllerOrEachPlayer(t *testing.T) {
	t.Run("controller", func(t *testing.T) {
		g, a, b := anteEffectTestGame(t)
		aTop := ownedTestCard(a.PlayerID(), "A top")
		bTop := ownedTestCard(b.PlayerID(), "B top")
		a.SetLibrary([]*Card{aTop})
		b.SetLibrary([]*Card{bTop})

		if err := AnteLibraryTop().Apply(&EffectContext{Game: g, Controller: a.PlayerID()}); err != nil {
			t.Fatal(err)
		}
		if g.CardZone(aTop.ID()) != core.ZoneAnte || g.CardZone(bTop.ID()) != core.ZoneLibrary {
			t.Fatal("controller selection anted the wrong library top")
		}
	})

	t.Run("each player", func(t *testing.T) {
		g, a, b := anteEffectTestGame(t)
		aTop := ownedTestCard(a.PlayerID(), "A top")
		bTop := ownedTestCard(b.PlayerID(), "B top")
		a.SetLibrary([]*Card{aTop})
		b.SetLibrary([]*Card{bTop})

		if err := AnteLibraryTop().Targeting(SelectEachPlayer()).Apply(&EffectContext{Game: g}); err != nil {
			t.Fatal(err)
		}
		if g.CardZone(aTop.ID()) != core.ZoneAnte || g.CardZone(bTop.ID()) != core.ZoneAnte {
			t.Fatal("each-player selection did not ante both library tops")
		}
	})

	t.Run("one player unable", func(t *testing.T) {
		g, a, b := anteEffectTestGame(t)
		aTop := ownedTestCard(b.PlayerID(), "opponent-owned A top")
		bTop := ownedTestCard(b.PlayerID(), "B top")
		a.SetLibrary([]*Card{aTop})
		b.SetLibrary([]*Card{bTop})

		if err := AnteLibraryTop().Targeting(SelectEachPlayer()).Apply(&EffectContext{Game: g}); err != nil {
			t.Fatal(err)
		}
		if g.CardZone(aTop.ID()) != core.ZoneLibrary || g.CardZone(bTop.ID()) != core.ZoneAnte {
			t.Fatal("one failed ante prevented another selected player from anteing")
		}
	})
}

func TestExchangeTargetAnteCardWithLibraryTop(t *testing.T) {
	g, a, b := anteEffectTestGame(t)
	anteCard := ownedTestCard(b.PlayerID(), "ante card")
	b.SetAnte([]*Card{anteCard})
	top := ownedTestCard(a.PlayerID(), "library top")
	next := ownedTestCard(a.PlayerID(), "next")
	a.SetLibrary([]*Card{top, next})

	effect := ExchangeTargetAnteCardWithLibraryTop()
	if err := effect.Apply(&EffectContext{Game: g, Controller: a.PlayerID(), Targets: []uuid.UUID{anteCard.ID()}}); err != nil {
		t.Fatal(err)
	}
	if anteCard.Owner() != a.PlayerID() {
		t.Fatalf("owner = %v, want %v", anteCard.Owner(), a.PlayerID())
	}
	if len(a.Library()) != 2 || a.Library()[0].ID() != anteCard.ID() || a.Library()[1].ID() != next.ID() {
		t.Fatal("target ante card was not put on top of the library")
	}
	if g.CardZone(top.ID()) != core.ZoneAnte || g.CardZone(anteCard.ID()) != core.ZoneLibrary {
		t.Fatal("exchange did not preserve both card identities and destinations")
	}
}

func TestExchangeTargetAnteCardEmptyLibraryStillChangesOwner(t *testing.T) {
	g, a, b := anteEffectTestGame(t)
	oppCard := ownedTestCard(b.PlayerID(), "opp ante")
	b.SetAnte([]*Card{oppCard})

	if err := ExchangeTargetAnteCardWithLibraryTop().Apply(&EffectContext{Game: g, Controller: a.PlayerID(), Targets: []uuid.UUID{oppCard.ID()}}); err != nil {
		t.Fatal(err)
	}
	if oppCard.Owner() != a.PlayerID() {
		t.Fatalf("owner = %v, want %v", oppCard.Owner(), a.PlayerID())
	}
	if g.CardZone(oppCard.ID()) != core.ZoneAnte {
		t.Fatalf("zone = %s, want Ante", g.CardZone(oppCard.ID()))
	}
}

func TestExchangeTargetAnteCardRequiresBothSides(t *testing.T) {
	g, a, b := anteEffectTestGame(t)
	anteCard := ownedTestCard(a.PlayerID(), "ante card")
	a.SetAnte([]*Card{anteCard})
	opponentOwnedTop := ownedTestCard(b.PlayerID(), "opponent-owned top")
	a.SetLibrary([]*Card{opponentOwnedTop})

	if err := ExchangeTargetAnteCardWithLibraryTop().Apply(&EffectContext{Game: g, Controller: a.PlayerID(), Targets: []uuid.UUID{anteCard.ID()}}); err != nil {
		t.Fatal(err)
	}
	if g.CardZone(anteCard.ID()) != core.ZoneAnte || g.CardZone(opponentOwnedTop.ID()) != core.ZoneLibrary {
		t.Fatal("partial exchange occurred when the controller could not ante the library top")
	}
}
