package thedark

import (
	"testing"

	_ "github.com/benprew/mage-go/cards/limited"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/gametest"
)

func TestEternalFlame(t *testing.T) {
	t.Run("even_mountains_deals_X_to_opponent_and_half_to_controller", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mountain", 4)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Eternal Flame")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Eternal Flame", "PlayerB")
		g.StopAt(1, core.BeginCombat)
		g.Execute()

		g.AssertLife(gametest.PlayerB, 16)
		g.AssertLife(gametest.PlayerA, 18)
	})

	t.Run("odd_mountains_rounds_self_damage_up", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mountain", 5)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Eternal Flame")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Eternal Flame", "PlayerB")
		g.StopAt(1, core.BeginCombat)
		g.Execute()

		g.AssertLife(gametest.PlayerB, 15)
		g.AssertLife(gametest.PlayerA, 17)
	})

	t.Run("zero_mountains_deals_no_damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Eternal Flame")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Eternal Flame", "PlayerB")
		g.StopAt(1, core.BeginCombat)
		g.Execute()

		g.AssertLife(gametest.PlayerB, 20)
		g.AssertLife(gametest.PlayerA, 20)
	})

	t.Run("counts_nonbasic_mountains_and_ignores_opponent_mountains", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mountain", 2)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Taiga")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Mountain", 4)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Eternal Flame")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Eternal Flame", "PlayerB")
		g.StopAt(1, core.BeginCombat)
		g.Execute()

		g.AssertLife(gametest.PlayerB, 17)
		g.AssertLife(gametest.PlayerA, 18)
	})

	t.Run("can_target_planeswalker", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mountain", 3)
		walkerCard := mage.NewPlaneswalker("Test Walker", "{3}", 5)
		walkerCard.SetOwner(g.GetPlayer(gametest.PlayerB).PlayerID())
		walker := g.PutOnBattlefield(walkerCard, g.GetPlayer(gametest.PlayerB).PlayerID())
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Eternal Flame")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Eternal Flame", "Test Walker")
		g.StopAt(1, core.BeginCombat)
		g.Execute()

		if got := walker.Counters[core.Loyalty]; got != 2 {
			t.Fatalf("planeswalker loyalty = %d, want 2", got)
		}
		g.AssertLife(gametest.PlayerB, 20)
		g.AssertLife(gametest.PlayerA, 18)
	})

	t.Run("cannot_target_controller", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mountain", 4)
		playerA := g.GetPlayer(gametest.PlayerA)
		playerB := g.GetPlayer(gametest.PlayerB)
		card, err := mage.CreateCard("Eternal Flame")
		if err != nil {
			t.Fatalf("CreateCard(Eternal Flame): %v", err)
		}
		targets := card.CastTargets()
		if len(targets) != 1 {
			t.Fatalf("CastTargets count = %d, want 1", len(targets))
		}
		possible := targets[0].Possible(playerA.PlayerID(), card, g.Game)
		if len(possible) != 1 || possible[0] != playerB.PlayerID() {
			t.Fatalf("possible targets = %v, want only opponent %v", possible, playerB.PlayerID())
		}
	})
}
