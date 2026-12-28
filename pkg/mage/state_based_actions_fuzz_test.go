package mage

import (
	"testing"

	"github.com/benprew/mage-go/pkg/mage/core"
)

// FuzzCreatureStateBasedActions checks CR 704.5f, 704.5g, 704.5q, and 704.8.
func FuzzCreatureStateBasedActions(f *testing.F) {
	seed := func(toughness, damage, plus, minus uint8, indestructible, shield bool) {
		f.Add(toughness, damage, plus, minus, indestructible, shield)
	}
	seed(2, 1, 0, 0, false, false)
	seed(2, 2, 0, 0, false, false)
	seed(2, 3, 0, 0, true, true)
	seed(2, 2, 1, 1, false, true)
	seed(2, 1, 1, 3, false, true)
	seed(1, 0, 1, 3, true, true)
	seed(2, 2, 2, 1, false, false)
	seed(3, 2, 1, 2, false, false)

	f.Fuzz(func(t *testing.T, baseToughness, damage, plus, minus uint8, indestructible, shield bool) {
		wantToughness := int(baseToughness) + int(plus) - int(minus)
		lethal := wantToughness > 0 && int(damage) >= wantToughness
		canBeDestroyed := lethal && !indestructible
		wantGraveyard := wantToughness <= 0 || canBeDestroyed && !shield
		wantTapped := canBeDestroyed && shield
		wantDamage := int(damage)
		if wantTapped {
			wantDamage = 0
		}
		// CR 704.8 uses the counters from before the state-based actions for a creature that dies.
		wantPlus, wantMinus := plus, minus
		if !wantGraveyard {
			pairs := min(plus, minus)
			wantPlus -= pairs
			wantMinus -= pairs
		}

		owner, controller := NewBasePlayer("Owner"), NewBasePlayer("Controller")
		g := NewGame(owner, controller)
		var options []CardOption
		if indestructible {
			options = append(options, WithKeyword(core.Indestructible))
		}
		card := NewCreature("Test Creature", "{G}", 1, int(baseToughness), options...)
		card.SetOwner(owner.PlayerID())
		p := g.PutOnBattlefield(card, controller.PlayerID())
		id := p.ID()
		p.AddCounter(core.P1P1, int(plus))
		p.AddCounter(core.M1M1, int(minus))
		p.Damage = int(damage)
		if shield {
			g.AddRegenerationShield(id)
		}

		g.CheckStateBasedActions()

		p = g.FindPermanent(id)
		if got := p == nil; got != wantGraveyard {
			t.Fatalf("creature left battlefield = %t, want %t", got, wantGraveyard)
		}
		if n := len(controller.Graveyard()); n != 0 {
			t.Errorf("controller's graveyard has %d cards, want 0", n)
		}
		graveyard := owner.Graveyard()
		if wantGraveyard {
			if len(graveyard) != 1 || graveyard[0].ID() != card.ID() {
				t.Errorf("owner's graveyard has %d cards, want only the test creature", len(graveyard))
			}
			lki := g.LKI(id)
			if lki == nil || lki.Snapshot == nil {
				t.Fatal("missing last known information for creature that died")
			}
			p = lki.Snapshot
		} else if len(graveyard) != 0 {
			t.Errorf("owner's graveyard has %d cards, want 0", len(graveyard))
		}

		if p.Tapped != wantTapped || p.Damage != wantDamage {
			t.Errorf("tapped/damage = %t/%d, want %t/%d", p.Tapped, p.Damage, wantTapped, wantDamage)
		}
		if gotPlus, gotMinus := p.Counters[core.P1P1], p.Counters[core.M1M1]; gotPlus != wantPlus || gotMinus != wantMinus {
			t.Errorf("+1/+1 and -1/-1 counters = %d and %d, want %d and %d", gotPlus, gotMinus, wantPlus, wantMinus)
		}
		if got := g.LookupObject(id).ViewToughness(); got != wantToughness {
			t.Errorf("toughness = %d, want %d", got, wantToughness)
		}
	})
}
