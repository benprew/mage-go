package mage

import (
	"testing"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

type branchMarkerEffect struct {
	called *bool
}

func (e branchMarkerEffect) Text() string { return "mark branch" }
func (e branchMarkerEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (e branchMarkerEffect) Apply(*EffectContext) error {
	*e.called = true
	return nil
}

func TestIfPlayerPaysBranchesAndVarPlayer(t *testing.T) {
	t.Run("paid", func(t *testing.T) {
		payer := &acceptingMayPlayer{NewBasePlayer("payer")}
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Controller: opponent.PlayerID(), Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(
			VarPlayer("payer"),
			LifePayCost(2),
			"pay 2 life",
			branchMarkerEffect{called: &paid},
			branchMarkerEffect{called: &unpaid},
		)
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if !paid || unpaid || payer.Life() != 18 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})

	t.Run("declined", func(t *testing.T) {
		payer := NewBasePlayer("payer")
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(VarPlayer("payer"), LifePayCost(2), "pay", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if paid || !unpaid || payer.Life() != 20 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})

	t.Run("unpayable", func(t *testing.T) {
		payer := &acceptingMayPlayer{NewBasePlayer("payer")}
		payer.SetLife(2)
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(VarPlayer("payer"), LifePayCost(2), "pay", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if paid || !unpaid || payer.Life() != 2 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})
}

func TestIfPlayerPaysRequiresExactlyOnePayer(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	effect := IfPlayerPays(SelectEachPlayer(), LifePayCost(1), "pay", nil, nil)
	if err := effect.Apply(&EffectContext{Game: g, Vars: map[string]any{}}); err == nil {
		t.Fatal("multiple payers were accepted")
	}
	effect = IfPlayerPays(VarPlayer("missing"), LifePayCost(1), "pay", nil, nil)
	if err := effect.Apply(&EffectContext{Game: g, Vars: map[string]any{}}); err == nil {
		t.Fatal("missing payer was accepted")
	}
}

type countingPaymentPlayer struct {
	*BasePlayer
	offers int
}

func (p *countingPaymentPlayer) ChooseMayAbility(string) bool {
	p.offers++
	return true
}

func TestIfPlayerPaysUsesFullManaCostAtResolution(t *testing.T) {
	for _, tt := range []struct {
		name string
		mana int
		paid bool
	}{
		{"insufficient mana", 1, false},
		{"full cost", 3, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &countingPaymentPlayer{BasePlayer: NewBasePlayer("A")}
			g := NewGame(a, NewBasePlayer("B"))
			source := g.PutOnBattlefield(NewArtifact("Test Artifact", "{1}"), a.PlayerID())
			g.AddActivationCostReduction(source.ID(), 2)
			a.ManaPool().Add(Colorless, tt.mana)
			paid, unpaid := false, false
			effect := IfPlayerPays(SelectController(), ManaCostOf("{3}"), "pay {3}", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
			if err := ApplyEffect(g, effect, source.ID(), a.PlayerID(), nil); err != nil {
				t.Fatal(err)
			}
			if paid != tt.paid || unpaid == tt.paid {
				t.Errorf("paid = %t, unpaid = %t, want paid = %t", paid, unpaid, tt.paid)
			}
			want := tt.mana
			wantOffers := 0
			if tt.paid {
				want -= 3
				wantOffers = 1
			}
			if a.offers != wantOffers {
				t.Errorf("payment offers = %d, want %d", a.offers, wantOffers)
			}
			if got := a.ManaPool().TotalMana(); got != want {
				t.Errorf("remaining mana = %d, want %d", got, want)
			}
		})
	}
}

func TestPipelineOwnershipEffects(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g, err := NewGameWithAnte(a, b, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	card := ownedTestCard(a.PlayerID(), "exiled")
	g.ExileCard(card, uuid.Nil())
	ctx := &EffectContext{Game: g, Controller: b.PlayerID(), Vars: map[string]any{"card": card.ID(), "newOwner": b.PlayerID()}}
	if err := ChangeOwnerGathered("card", VarPlayer("newOwner")).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := g.FindCardAnywhere(card.ID()); got == nil || got.Owner() != b.PlayerID() || g.CardZone(card.ID()) != ZoneExile {
		t.Fatal("ChangeOwnerGathered did not preserve exile")
	}
	if err := MoveExiledGatheredToGraveyard("card").Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(b.Graveyard()) != 1 || b.Graveyard()[0].ID() != card.ID() || g.CardZone(card.ID()) != ZoneGraveyard {
		t.Fatal("MoveExiledGatheredToGraveyard used the wrong destination")
	}
}

func TestSnapshotPermanentStoresOwner(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	card := ownedTestCard(a.PlayerID(), "controlled by B")
	perm := g.PutOnBattlefield(card, b.PlayerID())
	ctx := &EffectContext{Game: g, Targets: []uuid.UUID{perm.ID()}, Vars: map[string]any{}}
	if err := SnapshotPermanent(SelectTarget, "target").Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ctx.TryGetUUID("target.owner"); got != a.PlayerID() {
		t.Fatalf("target.owner = %s, want %s", got, a.PlayerID())
	}
}
