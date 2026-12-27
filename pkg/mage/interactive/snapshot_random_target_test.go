package interactive

import (
	"testing"

	_ "github.com/benprew/mage-go/cards/astral"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestAvailableActionsRandomTargets_OrcishCatapult(t *testing.T) {
	t.Run("does_not_prompt_for_targets_with_creatures", func(t *testing.T) {
		a, b := mage.NewBasePlayer("A"), mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		a.ManaPool().Add(core.Red, 2)
		a.ManaPool().Add(core.Colorless, 3)

		c1 := mage.NewCreature("First", "{1}", 4, 4)
		c1.SetOwner(b.PlayerID())
		g.PutOnBattlefield(c1, b.PlayerID())
		c2 := mage.NewCreature("Second", "{1}", 4, 4)
		c2.SetOwner(b.PlayerID())
		g.PutOnBattlefield(c2, b.PlayerID())

		catapult, err := mage.CreateCard("Orcish Catapult")
		if err != nil {
			t.Fatalf("CreateCard(Orcish Catapult): %v", err)
		}
		catapult.SetOwner(a.PlayerID())
		a.AddToHand(catapult)

		for _, includeLabels := range []bool{false, true} {
			var found *ActionOption
			for _, action := range getAvailableActions(g, a.PlayerID(), includeLabels) {
				if action.CardID == catapult.ID() {
					aCopy := action
					found = &aCopy
					break
				}
			}
			if found == nil {
				t.Fatalf("labels %t: Orcish Catapult missing from available actions", includeLabels)
			}
			if found.NeedsTarget {
				t.Fatalf("labels %t: NeedsTarget = true, want false for random targets", includeLabels)
			}
			if found.TargetType != nil || len(found.ValidTargets) != 0 || len(found.XTargetOptions) != 0 {
				t.Fatalf("labels %t: unexpected target prompt fields: %+v", includeLabels, found)
			}
			if !found.NeedsX || found.MaxXValue != 3 {
				t.Fatalf("labels %t: NeedsX=%t MaxXValue=%d, want true and 3", includeLabels, found.NeedsX, found.MaxXValue)
			}
		}
	})

	t.Run("allows_zero_x_with_no_creatures", func(t *testing.T) {
		a, b := mage.NewBasePlayer("A"), mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		a.ManaPool().Add(core.Red, 2)
		a.ManaPool().Add(core.Colorless, 3)

		catapult, err := mage.CreateCard("Orcish Catapult")
		if err != nil {
			t.Fatalf("CreateCard(Orcish Catapult): %v", err)
		}
		catapult.SetOwner(a.PlayerID())
		a.AddToHand(catapult)

		var found *ActionOption
		for _, action := range GetAvailableActions(g, a.PlayerID()) {
			if action.CardID == catapult.ID() {
				aCopy := action
				found = &aCopy
				break
			}
		}
		if found == nil {
			t.Fatal("Orcish Catapult with X=0 missing when no creatures exist")
		}
		if found.NeedsTarget {
			t.Fatal("NeedsTarget = true, want false")
		}
		if !found.NeedsX || found.MaxXValue != 0 {
			t.Fatalf("NeedsX=%t MaxXValue=%d, want true and 0", found.NeedsX, found.MaxXValue)
		}
	})
}

func TestAvailableActionsRandomTargets_NonXSpellAndActivatedAbility(t *testing.T) {
	t.Run("non_x_random_target_spell_requires_legal_candidate_without_prompt", func(t *testing.T) {
		a, b := mage.NewBasePlayer("A"), mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		a.ManaPool().Add(core.Red, 1)

		spell := mage.NewInstant("Random Bolt", "{R}",
			mage.NewTargetedSpell(mage.TargetRandom(mage.TargetCreature()), mage.DealDamage(mage.Fixed(2))),
		)
		spell.SetOwner(a.PlayerID())
		a.AddToHand(spell)

		for _, action := range GetAvailableActions(g, a.PlayerID()) {
			if action.CardID == spell.ID() {
				t.Fatal("random-target spell should not be castable with no legal targets")
			}
		}

		c := mage.NewCreature("Target", "{1}", 2, 2)
		c.SetOwner(b.PlayerID())
		g.PutOnBattlefield(c, b.PlayerID())

		var found *ActionOption
		for _, action := range GetAvailableActions(g, a.PlayerID()) {
			if action.CardID == spell.ID() {
				aCopy := action
				found = &aCopy
				break
			}
		}
		if found == nil {
			t.Fatal("random-target spell missing once a legal target exists")
		}
		if found.NeedsTarget || found.TargetType != nil || len(found.ValidTargets) != 0 {
			t.Fatalf("unexpected target prompt on random-target spell: %+v", found)
		}
	})

	t.Run("random_target_activated_ability_does_not_prompt", func(t *testing.T) {
		a, b := mage.NewBasePlayer("A"), mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		a.ManaPool().Add(core.Colorless, 2)
		a.ManaPool().Add(core.Red, 1)

		band, err := mage.CreateCard("Goblin Polka Band")
		if err != nil {
			t.Fatalf("CreateCard(Goblin Polka Band): %v", err)
		}
		band.SetOwner(a.PlayerID())
		bandPerm := g.PutOnBattlefield(band, a.PlayerID())
		bandPerm.RevokeBaseAttr(core.AttrSummonSick)

		c := mage.NewCreature("Dancer", "{1}", 2, 2)
		c.SetOwner(b.PlayerID())
		g.PutOnBattlefield(c, b.PlayerID())

		var found *ActionOption
		for _, action := range GetAvailableActions(g, a.PlayerID()) {
			if action.Type == ActionActivateAbility && action.PermanentID == bandPerm.ID() {
				aCopy := action
				found = &aCopy
				break
			}
		}
		if found == nil {
			t.Fatal("Goblin Polka Band ability missing from available actions")
		}
		if found.NeedsTarget || found.TargetType != nil || len(found.ValidTargets) != 0 {
			t.Fatalf("unexpected target prompt on random-target ability: %+v", found)
		}
	})
}
