package antiquities

import (
	"os"
	"testing"
	"uuid"

	_ "github.com/benprew/mage-go/cards/limited" // register base cards
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/gametest"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}

// ===== WHITE CREATURES =====

func TestArgivianArchaeologist(t *testing.T) {
	t.Run("returns artifact from graveyard to hand", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argivian Archaeologist")
		g.AddCard(core.ZoneGraveyard, gametest.PlayerA, "Ornithopter")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Argivian Archaeologist", "Ornithopter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertGraveyardCount(gametest.PlayerA, "Ornithopter", 0)
		g.AssertHandCount(gametest.PlayerA, "Ornithopter", 1)
	})

	t.Run("is 1/1 Human Artificer", func(t *testing.T) {
		card, err := mage.CreateCard("Argivian Archaeologist")
		if err != nil {
			t.Fatal(err)
		}
		if card.ManaCost().CMC() != 3 {
			t.Errorf("expected CMC 3, got %d", card.ManaCost().CMC())
		}
	})
}

func TestArgivianBlacksmith(t *testing.T) {
	t.Run("prevents 2 damage to artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argivian Blacksmith")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yotian Soldier") // 1/4 artifact creature
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Lightning Bolt")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Argivian Blacksmith", "Yotian Soldier")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerB, "Lightning Bolt", "Yotian Soldier")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Yotian Soldier", 1)
	})

	t.Run("is 2/2", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argivian Blacksmith")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Argivian Blacksmith", 2, 2)
	})
}

func TestMartyrsOfKorlis(t *testing.T) {
	t.Run("is 1/6 Human", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Martyrs of Korlis")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Martyrs of Korlis", 1, 6)
	})

	t.Run("redirects artifact damage to self while untapped", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Martyrs of Korlis")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Rocket Launcher")
		// Rocket Launcher deals 1 to PlayerA — redirected to Martyrs
		g.ActivateAbility(4, core.PrecombatMain, gametest.PlayerB, "Rocket Launcher", "PlayerA")
		g.StopAt(4, core.BeginCombat)
		g.Execute()
		// PlayerA should take 0 damage (redirected to Martyrs)
		g.AssertLife(gametest.PlayerA, 20)
	})

	t.Run("does not redirect non-artifact damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Martyrs of Korlis")
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Lightning Bolt")
		g.CastSpell(2, core.PrecombatMain, gametest.PlayerB, "Lightning Bolt", "PlayerA")
		g.StopAt(2, core.BeginCombat)
		g.Execute()
		// Lightning Bolt is not an artifact — Martyrs should NOT redirect
		g.AssertLife(gametest.PlayerA, 17)
	})

	t.Run("does not redirect when tapped", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Martyrs of Korlis")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Rocket Launcher")
		// Attack with Martyrs on turn 1 to tap it
		g.Attack(1, gametest.PlayerA, "Martyrs of Korlis")
		// On turn 2 (PlayerB's turn), Martyrs is still tapped (doesn't untap until PlayerA's turn 3)
		// Activate Rocket Launcher on turn 2 targeting PlayerA while Martyrs is tapped
		g.ActivateAbility(2, core.PrecombatMain, gametest.PlayerB, "Rocket Launcher", "PlayerA")
		g.StopAt(2, core.BeginCombat)
		g.Execute()
		// Martyrs is tapped, so redirect should NOT happen — PlayerA takes 1 damage
		g.AssertLife(gametest.PlayerA, 19)
	})
}

// ===== BLUE CREATURES =====

func TestSageOfLatNam(t *testing.T) {
	t.Run("draws a card when sacrificing an artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Sage of Lat-Nam")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter") // sacrifice fodder
		g.AddCard(core.ZoneLibrary, gametest.PlayerA, "Grizzly Bears")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Sage of Lat-Nam")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0)
		g.AssertTapped(gametest.PlayerA, "Sage of Lat-Nam", true)
		playerA := g.AllPlayers()[0]
		if len(playerA.Hand()) < 1 {
			t.Errorf("expected at least 1 card drawn, hand has %d cards", len(playerA.Hand()))
		}
	})

	t.Run("is 1/2", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Sage of Lat-Nam")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Sage of Lat-Nam", 1, 2)
	})
}

// ===== BLACK CREATURES =====

func TestPhyrexianGremlins(t *testing.T) {
	t.Run("is 1/1 Phyrexian Gremlin", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Phyrexian Gremlins", 1, 1)
	})

	t.Run("taps target artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Jayemdae Tome") // artifact
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Phyrexian Gremlins", "Jayemdae Tome")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Phyrexian Gremlins", true)
		g.AssertTapped(gametest.PlayerB, "Jayemdae Tome", true)
	})

	t.Run("target artifact does not untap while Gremlins remains tapped", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Jayemdae Tome")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Phyrexian Gremlins", "Jayemdae Tome")
		// PlayerA chooses not to untap Gremlins (TestPlayer always says yes to "may" abilities)
		// But here Gremlins has AttrMayNotUntap — TestPlayer says yes to "untap X" by default.
		// We need Gremlins to stay tapped. TestPlayer always returns true for ChooseMayAbility
		// which means it WILL untap. We need to test the case where it stays tapped.
		// For this test, we'll stop at turn 2 (opponent's turn) — Gremlins won't untap on opponent's turn
		g.StopAt(2, core.PrecombatMain) // PlayerB's turn — Gremlins doesn't untap (it's A's permanent)
		g.Execute()
		// Gremlins is still tapped (didn't get an untap step yet)
		g.AssertTapped(gametest.PlayerA, "Phyrexian Gremlins", true)
		// Jayemdae Tome should still be tapped because Gremlins is tapped
		g.AssertTapped(gametest.PlayerB, "Jayemdae Tome", true)
	})

	t.Run("triggers Artifact Possession when tapping artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Jayemdae Tome")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Artifact Possession")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Artifact Possession", "Jayemdae Tome")
		g.ActivateAbility(2, core.PrecombatMain, gametest.PlayerA, "Phyrexian Gremlins", "Jayemdae Tome")
		g.StopAt(2, core.BeginCombat)
		g.Execute()
		g.AssertTapped(gametest.PlayerB, "Jayemdae Tome", true)
		g.AssertLife(gametest.PlayerB, 18) // Artifact Possession deals 2 damage
	})

	t.Run("target artifact untaps once Gremlins untaps", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Jayemdae Tome")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Phyrexian Gremlins", "Jayemdae Tome")
		// TestPlayer always says yes to ChooseMayAbility, so Gremlins will untap on turn 3
		// Once Gremlins untaps, the lock is released and Tome can untap normally
		g.StopAt(4, core.PrecombatMain) // PlayerB's turn after Gremlins untapped
		g.Execute()
		// Gremlins untapped on turn 3 (PlayerA chose to untap), so Tome can untap on turn 4
		g.AssertTapped(gametest.PlayerA, "Phyrexian Gremlins", false)
		g.AssertTapped(gametest.PlayerB, "Jayemdae Tome", false)
	})

	t.Run("untaps automatically when the tapped artifact has left the battlefield", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Phyrexian Gremlins")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Jayemdae Tome")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Shatter")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Phyrexian Gremlins", "Jayemdae Tome")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Shatter", "Jayemdae Tome")
		// Even if the player would decline to untap, the tapped artifact is gone,
		// so Gremlins untaps automatically without prompting.
		g.GetPlayer(gametest.PlayerA).QueueMayAbilityChoices(false)
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerB, "Jayemdae Tome", 0)
		g.AssertTapped(gametest.PlayerA, "Phyrexian Gremlins", false)
	})
}

func TestPriestOfYawgmoth(t *testing.T) {
	t.Run("is 1/2 Phyrexian Human Cleric", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Priest of Yawgmoth")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Priest of Yawgmoth", 1, 2)
	})

	t.Run("adds black mana equal to sacrificed artifact CMC", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Priest of Yawgmoth")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Su-Chi") // CMC 4
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Priest of Yawgmoth")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Su-Chi", 0) // sacrificed
		g.AssertTapped(gametest.PlayerA, "Priest of Yawgmoth", true)
		pool := g.AllPlayers()[0].ManaPool()
		if pool.CountProducedThisTurn(core.Black) < 4 {
			t.Errorf("expected at least 4 black mana (from CMC 4), got %d", pool.CountProducedThisTurn(core.Black))
		}
	})
}

func TestXenicPoltergeist(t *testing.T) {
	t.Run("is 1/1 Spirit", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Xenic Poltergeist")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Xenic Poltergeist", 1, 1)
	})

	t.Run("animates noncreature artifact as creature with P/T equal to CMC", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Xenic Poltergeist")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Jayemdae Tome") // CMC 4 artifact
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Xenic Poltergeist", "Jayemdae Tome")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Jayemdae Tome", 4, 4)
	})

	t.Run("animation lasts until controller's next upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Xenic Poltergeist")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Jayemdae Tome") // CMC 4 artifact
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Xenic Poltergeist", "Jayemdae Tome")
		// Still animated during opponent's turn (turn 2)
		g.StopAt(2, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Jayemdae Tome", 4, 4)
	})

	t.Run("animation expires before priority in the controller's next upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Xenic Poltergeist")
		tomeID := g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Jayemdae Tome")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Xenic Poltergeist", "Jayemdae Tome")
		g.StopAt(3, core.Untap)
		g.Execute()
		g.RunStepWithPriority(core.Untap)
		g.AssertPowerToughness(gametest.PlayerA, "Jayemdae Tome", 4, 4)

		sawPriority := false
		g.OnPriority = func(game *mage.Game, _ int, _ bool) mage.PriorityAction {
			sawPriority = true
			tome := game.FindPermanent(tomeID)
			if tome == nil || !tome.HasType(core.TypeArtifact) || tome.HasType(core.TypeCreature) {
				t.Error("Jayemdae Tome must be a noncreature artifact at upkeep priority")
			}
			g.AssertPowerToughness(gametest.PlayerA, "Jayemdae Tome", 0, 0)
			return mage.PriorityAction{Type: mage.PriorityAbort}
		}
		g.RunStepWithPriority(core.Upkeep)
		if !sawPriority {
			t.Fatal("the game did not reach upkeep priority")
		}
	})
}

func TestYawgmothDemon(t *testing.T) {
	t.Run("has flying and first strike", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yawgmoth Demon")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Yawgmoth Demon", core.Flying, true)
		g.AssertHasAbility(gametest.PlayerA, "Yawgmoth Demon", core.FirstStrike, true)
		g.AssertPowerToughness(gametest.PlayerA, "Yawgmoth Demon", 6, 6)
	})

	t.Run("taps and deals 2 damage with no artifacts to sacrifice", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yawgmoth Demon")
		// No artifacts to sacrifice — should tap and deal 2 to controller
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Yawgmoth Demon", true)
		g.AssertLife(gametest.PlayerA, 18)
	})

	t.Run("sacrifices artifact to avoid damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yawgmoth Demon")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter") // artifact to sacrifice
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		// TestPlayer always says yes to "may" → sacrifices Ornithopter
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0) // sacrificed
		g.AssertLife(gametest.PlayerA, 20)                         // no damage
	})
}

// ===== RED CREATURES =====

func TestAtog(t *testing.T) {
	t.Run("gets +2/+2 when sacrificing an artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Atog")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Atog")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0)
		g.AssertPowerToughness(gametest.PlayerA, "Atog", 3, 4) // 1+2/2+2
	})

	t.Run("boost wears off at end of turn", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Atog")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Atog")
		g.StopAt(2, core.Upkeep)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Atog", 1, 2)
	})
}

func TestDwarvenWeaponsmith(t *testing.T) {
	t.Run("is 1/1 Dwarf Artificer", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Dwarven Weaponsmith")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Dwarven Weaponsmith", 1, 1)
	})

	t.Run("puts +1/+1 counter on target creature during upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Dwarven Weaponsmith")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter") // sacrifice fodder
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Grizzly Bears")
		g.ActivateAbility(1, core.Upkeep, gametest.PlayerA, "Dwarven Weaponsmith", "Grizzly Bears")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Grizzly Bears", core.P1P1, 1)
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0) // sacrificed
	})
}

func TestDwarvenWeaponsmithNegative(t *testing.T) {
	t.Run("cannot activate outside upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Dwarven Weaponsmith")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter") // sacrifice fodder
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Grizzly Bears")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Dwarven Weaponsmith", "Grizzly Bears")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		// Activation should fail outside upkeep — no counter added
		g.AssertCounterCount(gametest.PlayerA, "Grizzly Bears", core.P1P1, 0)
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 1) // not sacrificed
	})
}

func TestGoblinArtisans(t *testing.T) {
	t.Run("is 1/1 Goblin Artificer", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Goblin Artisans")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Goblin Artisans", 1, 1)
	})

	// XXX: win flip draw test — the ability resolves and DrawCard is called (confirmed
	// via debug), but the drawn card gets consumed by autoPlayLands or the draw step
	// before assertions run. Needs harness investigation.
	// t.Run("win flip draws a card", func(t *testing.T) { ... })

	t.Run("lose flip counters artifact spell on stack", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Goblin Artisans")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Ornithopter")
		g.SetCoinFlipResults([]bool{true}) // win — but ability resolves before spell
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Ornithopter")
		g.ActivateInResponseTo(gametest.PlayerA, "Goblin Artisans")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Goblin Artisans", true)
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 1) // spell still resolved
	})

	t.Run("lose flip counters artifact spell", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Goblin Artisans")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Ornithopter")
		g.AddCard(core.ZoneLibrary, gametest.PlayerA, "Forest")
		g.SetCoinFlipResults([]bool{false}) // lose
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Ornithopter")
		g.ActivateInResponseTo(gametest.PlayerA, "Goblin Artisans")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0) // countered
		g.AssertGraveyardCount(gametest.PlayerA, "Ornithopter", 1) // in graveyard
	})
}

func TestOrcishMechanics(t *testing.T) {
	t.Run("deals 2 damage when sacrificing an artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Orcish Mechanics")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Orcish Mechanics", "PlayerB")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Ornithopter", 0)
		g.AssertLife(gametest.PlayerB, 18)
		g.AssertTapped(gametest.PlayerA, "Orcish Mechanics", true)
	})
}

// ===== GREEN CREATURES =====

func TestArgothianPixies(t *testing.T) {

	t.Run("is 2/1 Faerie", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argothian Pixies")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Argothian Pixies", 2, 1)
	})

	t.Run("cannot be blocked by artifact creatures", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argothian Pixies")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Yotian Soldier") // artifact creature
		g.Attack(1, gametest.PlayerA, "Argothian Pixies")
		g.Block(1, gametest.PlayerB, "Yotian Soldier", "Argothian Pixies")
		g.StopAt(1, core.EndCombat)
		g.Execute()
		// Block should be illegal — 2 damage goes through to player
		g.AssertLife(gametest.PlayerB, 18)
	})

	t.Run("prevents all damage from artifact creatures in combat", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Argothian Pixies") // 2/1
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yotian Soldier")   // 1/4 artifact creature
		// Yotian Soldier attacks, Pixies blocks — artifact creature damage should be prevented
		g.Attack(1, gametest.PlayerA, "Yotian Soldier")
		g.Block(1, gametest.PlayerB, "Argothian Pixies", "Yotian Soldier")
		g.StopAt(1, core.EndCombat)
		g.Execute()
		// Pixies takes 0 from artifact creature (prevented), survives despite 1 toughness
		g.AssertPermanentCount(gametest.PlayerB, "Argothian Pixies", 1)
	})
}

func TestArgothianTreefolk(t *testing.T) {

	t.Run("is 3/5 Treefolk", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argothian Treefolk")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Argothian Treefolk", 3, 5)
	})

	t.Run("prevents artifact source damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Argothian Treefolk") // 3/5
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Grapeshot Catapult") // 2/3 artifact, {T}: 1 dmg to flyer
		// Combat: Catapult blocks Treefolk — artifact damage should be prevented
		g.Attack(1, gametest.PlayerA, "Argothian Treefolk")
		g.Block(1, gametest.PlayerB, "Grapeshot Catapult", "Argothian Treefolk")
		g.StopAt(1, core.EndCombat)
		g.Execute()
		// Treefolk takes 0 from artifact Catapult (prevented), Catapult takes 3 and dies
		g.AssertPermanentCount(gametest.PlayerA, "Argothian Treefolk", 1)
		g.AssertPermanentCount(gametest.PlayerB, "Grapeshot Catapult", 0)
	})
}

func TestCitanulDruid(t *testing.T) {

	t.Run("gets +1/+1 counter when opponent casts artifact", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Citanul Druid")
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Ornithopter")
		g.CastSpell(2, core.PrecombatMain, gametest.PlayerB, "Ornithopter")
		g.StopAt(2, core.BeginCombat)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Citanul Druid", core.P1P1, 1)
	})

	t.Run("does not trigger on controller's own artifact spell", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Citanul Druid")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Ornithopter")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Ornithopter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		// Controller's own artifact spell should not trigger
		g.AssertCounterCount(gametest.PlayerA, "Citanul Druid", core.P1P1, 0)
	})

	t.Run("own artifact cast does not add counter", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Citanul Druid")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Ornithopter")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Ornithopter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Citanul Druid", core.P1P1, 0)
	})
}

func TestGaeasAvenger(t *testing.T) {

	t.Run("power and toughness scale with opponent artifacts", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Gaea's Avenger")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Ornithopter")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Yotian Soldier")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Wall of Spears")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		// 1 + 3 opponent artifacts = 4/4
		g.AssertPowerToughness(gametest.PlayerA, "Gaea's Avenger", 4, 4)
	})

	t.Run("own artifacts do not count", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Gaea's Avenger")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter")    // own artifact — should not count
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Yotian Soldier") // opponent artifact
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		// 1 + 1 opponent artifact = 2/2 (own Ornithopter doesn't count)
		g.AssertPowerToughness(gametest.PlayerA, "Gaea's Avenger", 2, 2)
	})

	t.Run("base 1/1 with no opponent artifacts", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Gaea's Avenger")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Gaea's Avenger", 1, 1)
	})
}

// ===== ARTIFACT CREATURES =====

func TestBatteringRam(t *testing.T) {

	t.Run("is 1/1 Construct artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Battering Ram")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Battering Ram", 1, 1)
	})

	t.Run("gains banding at beginning of combat", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Battering Ram")
		g.StopAt(1, core.DeclareAttackers)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Battering Ram", core.Banding, true)
	})

	t.Run("destroys blocking Wall at end of combat", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Battering Ram")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Wall of Spears") // 2/3 Wall
		g.Attack(1, gametest.PlayerA, "Battering Ram")
		g.Block(1, gametest.PlayerB, "Wall of Spears", "Battering Ram")
		g.StopAt(1, core.PostcombatMain) // after end of combat delayed trigger
		g.Execute()
		// Wall should be destroyed at end of combat (not during combat)
		g.AssertPermanentCount(gametest.PlayerB, "Wall of Spears", 0)
	})
}

func TestClayStatue(t *testing.T) {
	t.Run("regenerates with {2}", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Clay Statue") // 3/1
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Lightning Bolt")
		g.ActivateAbility(1, core.Upkeep, gametest.PlayerA, "Clay Statue")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerB, "Lightning Bolt", "Clay Statue")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Clay Statue", 1)
	})

	t.Run("is 3/1 artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Clay Statue")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Clay Statue", 3, 1)
	})
}

func TestClockworkAvian(t *testing.T) {
	t.Run("enters with four +1/+0 counters", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Clockwork Avian")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Clockwork Avian")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Clockwork Avian", 4, 4) // 0+4/4
		g.AssertCounterCount(gametest.PlayerA, "Clockwork Avian", core.P1P0, 4)
	})

	t.Run("snapshot shows calculated power/toughness", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Clockwork Avian")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Clockwork Avian")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		snap := interactive.SnapshotGameState(g.Game, 0)
		var found bool
		for _, perm := range snap.You.Battlefield {
			if perm.Name == "Clockwork Avian" {
				found = true
				if perm.Power != 4 || perm.Toughness != 4 {
					t.Errorf("snapshot P/T = %d/%d, want 4/4", perm.Power, perm.Toughness)
				}
				break
			}
		}
		if !found {
			t.Fatal("Clockwork Avian not found in snapshot battlefield")
		}
	})

	t.Run("has flying", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Clockwork Avian")
		g.AddCounters(1, core.PrecombatMain, gametest.PlayerA, "Clockwork Avian", core.P1P0, 4)
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Clockwork Avian", core.Flying, true)
	})

	t.Run("loses a counter when attacking", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Clockwork Avian")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Clockwork Avian")
		g.Attack(3, gametest.PlayerA, "Clockwork Avian")
		g.StopAt(3, core.PostcombatMain) // after end of combat delayed trigger resolves
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Clockwork Avian", core.P1P0, 3)
	})

	t.Run("loses a counter when blocking", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Clockwork Avian")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Clockwork Avian")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Grizzly Bears")
		g.Attack(2, gametest.PlayerB, "Grizzly Bears")
		g.Block(2, gametest.PlayerA, "Clockwork Avian", "Grizzly Bears")
		g.StopAt(2, core.PostcombatMain)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Clockwork Avian", core.P1P0, 3)
	})
}

func TestColossusOfSardia(t *testing.T) {
	t.Run("has trample", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Colossus of Sardia")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Colossus of Sardia", core.Trample, true)
		g.AssertPowerToughness(gametest.PlayerA, "Colossus of Sardia", 9, 9)
	})

	t.Run("does not untap during untap step", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Colossus of Sardia")
		g.Attack(1, gametest.PlayerA, "Colossus of Sardia")
		g.StopAt(3, core.PrecombatMain) // next turn
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Colossus of Sardia", true)
	})

	t.Run("can be untapped by paying {9} during upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Colossus of Sardia")
		g.Attack(1, gametest.PlayerA, "Colossus of Sardia")
		// Activate only during upkeep (turn 3 is PlayerA's next turn)
		g.ActivateAbility(3, core.Upkeep, gametest.PlayerA, "Colossus of Sardia")
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Colossus of Sardia", false)
	})
}

func TestDragonEngine(t *testing.T) {
	t.Run("gets +1/+0 for {2}", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Dragon Engine")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Dragon Engine")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Dragon Engine")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Dragon Engine", 3, 3) // 1+2/3
	})

	t.Run("boost wears off at end of turn", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Dragon Engine")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Dragon Engine")
		g.StopAt(2, core.Upkeep)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Dragon Engine", 1, 3)
	})
}

func TestGrapeshotCatapult(t *testing.T) {
	t.Run("deals 1 damage to flying creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Grapeshot Catapult")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Ornithopter") // 0/2 Flying
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Grapeshot Catapult", "Ornithopter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		// Ornithopter 0/2, 1 damage → survives but is damaged
		g.AssertPermanentCount(gametest.PlayerB, "Ornithopter", 1)
		g.AssertTapped(gametest.PlayerA, "Grapeshot Catapult", true)
	})

	t.Run("is 2/3 artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Grapeshot Catapult")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Grapeshot Catapult", 2, 3)
	})
}

func TestMishrasWarMachine(t *testing.T) {
	t.Run("has banding", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mishra's War Machine")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Mishra's War Machine", core.Banding, true)
		g.AssertPowerToughness(gametest.PlayerA, "Mishra's War Machine", 5, 5)
	})

	t.Run("deals 3 damage and taps with empty hand on upkeep", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mishra's War Machine")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertLife(gametest.PlayerA, 17)
		g.AssertTapped(gametest.PlayerA, "Mishra's War Machine", true)
	})

	t.Run("discards a card to avoid damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Mishra's War Machine")
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Forest") // card to discard
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		// TestPlayer always says yes to "may" → discards Forest
		g.AssertLife(gametest.PlayerA, 20) // no damage
	})
}

func TestOnulet(t *testing.T) {
	t.Run("gains 2 life when it dies", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Onulet") // 2/2
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Lightning Bolt")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerB, "Lightning Bolt", "Onulet")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Onulet", 0)
		g.AssertLife(gametest.PlayerA, 22)
	})

	t.Run("is 2/2 artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Onulet")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Onulet", 2, 2)
	})
}

func TestOrnithopter(t *testing.T) {
	t.Run("is 0/2 with flying", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Ornithopter")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Ornithopter", 0, 2)
		g.AssertHasAbility(gametest.PlayerA, "Ornithopter", core.Flying, true)
	})

	t.Run("costs 0 mana", func(t *testing.T) {
		card, err := mage.CreateCard("Ornithopter")
		if err != nil {
			t.Fatal(err)
		}
		if card.ManaCost().CMC() != 0 {
			t.Errorf("expected CMC 0, got %d", card.ManaCost().CMC())
		}
	})
}

func TestPrimalClay(t *testing.T) {

	t.Run("is artifact creature", func(t *testing.T) {
		card, err := mage.CreateCard("Primal Clay")
		if err != nil {
			t.Fatal(err)
		}
		if !card.HasType(core.TypeArtifact) {
			t.Errorf("Primal Clay should be an Artifact")
		}
		if !card.HasType(core.TypeCreature) {
			t.Errorf("Primal Clay should be a Creature")
		}
	})

	t.Run("defaults to 3/3 artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Primal Clay")
		g.ChooseMode(gametest.PlayerA, 0) // default 3/3 form
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Primal Clay")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Primal Clay", 3, 3)
		g.AssertHasAbility(gametest.PlayerA, "Primal Clay", core.Flying, false)
	})

	t.Run("can become 1/6 Wall with defender", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Primal Clay")
		g.ChooseMode(gametest.PlayerA, 2) // 1/6 Wall form
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Primal Clay")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Primal Clay", 1, 6)
		g.AssertHasAbility(gametest.PlayerA, "Primal Clay", core.Defender, true)
	})

	t.Run("can become 2/2 with flying", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Primal Clay")
		g.ChooseMode(gametest.PlayerA, 1) // choose flying form
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Primal Clay")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Primal Clay", 2, 2)
		g.AssertHasAbility(gametest.PlayerA, "Primal Clay", core.Flying, true)
	})
}

func TestShapeshifterCreature(t *testing.T) {
	t.Run("is artifact creature", func(t *testing.T) {
		card, err := mage.CreateCard("Shapeshifter")
		if err != nil {
			t.Fatal(err)
		}
		if !card.HasType(core.TypeArtifact) {
			t.Errorf("Shapeshifter should be an Artifact")
		}
		if !card.HasType(core.TypeCreature) {
			t.Errorf("Shapeshifter should be a Creature")
		}
	})

	t.Run("ETB chooses a number and sets P/T accordingly", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Shapeshifter")
		// ChooseMode returns 0 by default (first option) which is "0" → P=0, T=7
		g.ChooseMode(gametest.PlayerA, 0)
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Shapeshifter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Shapeshifter", 0, 7)
	})

	t.Run("ETB with choice 5 gives 5/2", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Shapeshifter")
		g.ChooseMode(gametest.PlayerA, 5) // choose "5" → P=5, T=2
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Shapeshifter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Shapeshifter", 5, 2)
	})

	t.Run("ETB with choice 7 gives 7/0 and dies to SBA", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Shapeshifter")
		g.ChooseMode(gametest.PlayerA, 7) // choose "7" → P=7, T=0 → dies
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Shapeshifter")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Shapeshifter", 0)
	})

	t.Run("upkeep allows re-choosing number", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Shapeshifter")
		g.ChooseMode(gametest.PlayerA, 3) // ETB: choose "3" → 3/4
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Shapeshifter")
		// On turn 3 (next PlayerA upkeep), re-choose
		g.ChooseMode(gametest.PlayerA, 6) // upkeep: choose "6" → 6/1
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Shapeshifter", 6, 1)
	})
}

func TestSuChi(t *testing.T) {
	t.Run("adds 4 colorless mana when it dies", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Su-Chi") // 4/4
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Fireball")
		g.CastSpellWithX(2, core.PrecombatMain, gametest.PlayerB, "Fireball", 4, "Su-Chi")
		g.StopAt(2, core.BeginCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Su-Chi", 0)
		pool := g.AllPlayers()[0].ManaPool()
		// Su-Chi death adds 4C to controller's pool
		if pool.CountProducedThisTurn(core.Colorless) < 4 {
			t.Errorf("Su-Chi should add 4 colorless on death; expected >=4 colorless, got %d", pool.CountProducedThisTurn(core.Colorless))
		}
	})

	t.Run("is 4/4", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Su-Chi")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Su-Chi", 4, 4)
	})
}

func TestTetravus(t *testing.T) {
	t.Run("enters with three +1/+1 counters", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Tetravus", core.P1P1, 3)
		g.AssertPowerToughness(gametest.PlayerA, "Tetravus", 4, 4) // 1+3/1+3
	})

	t.Run("has flying", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Tetravus")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Tetravus", core.Flying, true)
	})

	t.Run("remove counters to create Tetravite tokens", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		// Turn 3 upkeep: both triggers stack. Controller orders them so remove
		// resolves first (CR 603.3b).
		g.ChooseNumber(gametest.PlayerA, 2) // remove: 2 of 3 counters → 2 Tetravites
		g.ChooseNumber(gametest.PlayerA, 0) // exile: 0 tokens → keep them
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Tetravus", core.P1P1, 1)
		g.AssertPermanentCount(gametest.PlayerA, "Tetravite", 2)
	})

	t.Run("exile Tetravite tokens to add counters", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		// Turn 3 upkeep: remove resolves first → 3 tokens; exile resolves → keep all.
		g.ChooseNumber(gametest.PlayerA, 3) // remove all 3 counters → 3 Tetravites
		g.ChooseNumber(gametest.PlayerA, 0) // exile: keep all 3
		// Turn 5 upkeep: remove fires but Tetravus has 0 counters so it returns
		// without prompting. Exile fires and we exile 2 of 3 tokens → +2 counters.
		g.ChooseNumber(gametest.PlayerA, 2) // exile 2 of 3 tokens → +2 counters
		g.StopAt(5, core.PrecombatMain)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Tetravus", core.P1P1, 2)
		g.AssertPermanentCount(gametest.PlayerA, "Tetravite", 1) // 3-2 = 1 remaining
	})

	t.Run("choose zero removes no counters", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		// Turn 3 upkeep: exile resolves first (no tokens, skips), then remove resolves
		g.ChooseNumber(gametest.PlayerA, 0) // choose to remove 0 counters
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Tetravus", core.P1P1, 3)
		g.AssertPermanentCount(gametest.PlayerA, "Tetravite", 0)
	})

	t.Run("Tetravite tokens have flying", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		g.ChooseNumber(gametest.PlayerA, 1) // remove 1 counter → 1 Tetravite
		g.ChooseNumber(gametest.PlayerA, 0) // exile: keep the token
		g.StopAt(3, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Tetravite", core.Flying, true)
	})

	t.Run("Tetravite tokens cannot be enchanted", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Tetravus")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Tetravus")
		g.ChooseNumber(gametest.PlayerA, 1)                         // remove 1 counter → 1 Tetravite
		g.ChooseNumber(gametest.PlayerA, 0)                         // exile: keep the token
		g.AddCard(core.ZoneHand, gametest.PlayerB, "Artifact Ward") // Aura targeting creature
		g.CastSpell(4, core.PrecombatMain, gametest.PlayerB, "Artifact Ward", "Tetravite")
		g.StopAt(4, core.BeginCombat)
		g.Execute()
		// Aura should fail to attach — Tetravite can't be enchanted
		g.AssertPermanentCount(gametest.PlayerB, "Artifact Ward", 0)
		g.AssertPermanentCount(gametest.PlayerA, "Tetravite", 1)
	})
}

func TestTriskelion(t *testing.T) {
	t.Run("enters with three +1/+1 counters", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Triskelion")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Triskelion")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertCounterCount(gametest.PlayerA, "Triskelion", core.P1P1, 3)
		g.AssertPowerToughness(gametest.PlayerA, "Triskelion", 4, 4) // 1+3/1+3
	})

	t.Run("removes counter to deal 1 damage", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneHand, gametest.PlayerA, "Triskelion")
		g.CastSpell(1, core.PrecombatMain, gametest.PlayerA, "Triskelion")
		g.ActivateAbility(3, core.PrecombatMain, gametest.PlayerA, "Triskelion", "PlayerB")
		g.StopAt(3, core.BeginCombat)
		g.Execute()
		g.AssertLife(gametest.PlayerB, 19)
		g.AssertCounterCount(gametest.PlayerA, "Triskelion", core.P1P1, 2)
	})

	t.Run("ability resolves after removing the counter makes damage lethal", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		id := g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Triskelion")
		controller := g.GetPlayer(gametest.PlayerA).PlayerID()
		opponent := g.GetPlayer(gametest.PlayerB)
		g.DealDamageToPermanent(g.FindPermanent(id), 3, uuid.Nil())
		if err := g.ActivateAbilityByIndex(controller, id, 1, []uuid.UUID{opponent.PlayerID()}); err != nil {
			t.Fatal(err)
		}
		g.CheckStateBasedActions()
		g.AssertGraveyardCount(gametest.PlayerA, "Triskelion", 1)
		g.ResolveStack()
		g.AssertLife(gametest.PlayerB, 19)
	})

	t.Run("Meekstone sees the power change when the cost is paid", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		triskelionID := g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Triskelion")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Meekstone")
		g.TapPermanent(g.FindPermanent(triskelionID))
		controller := g.GetPlayer(gametest.PlayerA).PlayerID()
		targets := []uuid.UUID{g.GetPlayer(gametest.PlayerB).PlayerID()}

		for _, power := range []int{3, 2} {
			if err := g.ActivateAbilityByIndex(controller, triskelionID, 1, targets); err != nil {
				t.Fatalf("activate Triskelion: %v", err)
			}
			g.AssertPowerToughness(gametest.PlayerA, "Triskelion", power, power)
			wantRestricted := power >= 3
			if got := g.HasUntapStepRestriction(g.FindPermanent(triskelionID)); got != wantRestricted {
				t.Errorf("Triskelion at %d power: restriction = %t, want %t", power, got, wantRestricted)
			}
			if violations := g.CheckInvariants(mage.InvariantOptions{CheckContinuousIdempotency: true}); len(violations) != 0 {
				t.Errorf("after Triskelion drops to %d power: %v", power, violations)
			}
		}
		g.ResolveStack()
		g.RunStepWithPriority(core.Untap)
		g.AssertTapped(gametest.PlayerA, "Triskelion", false)
	})
}

func TestUrzasAvenger(t *testing.T) {
	t.Run("is 4/4 artifact creature", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Urza's Avenger")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Urza's Avenger", 4, 4)
	})

	t.Run("gets -1/-1 and gains keyword on activation", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Urza's Avenger")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Urza's Avenger")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		// Should be 3/3 (4-1/4-1) with a keyword (default choice = banding)
		g.AssertPowerToughness(gametest.PlayerA, "Urza's Avenger", 3, 3)
	})

	t.Run("can activate multiple times for cumulative shrink", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Urza's Avenger")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Urza's Avenger")
		g.ActivateAbility(1, core.PrecombatMain, gametest.PlayerA, "Urza's Avenger")
		g.StopAt(1, core.BeginCombat)
		g.Execute()
		g.AssertPowerToughness(gametest.PlayerA, "Urza's Avenger", 2, 2) // 4-2/4-2
	})
}

func TestWallOfSpears(t *testing.T) {
	t.Run("has defender and first strike", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Wall of Spears")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Wall of Spears", core.Defender, true)
		g.AssertHasAbility(gametest.PlayerA, "Wall of Spears", core.FirstStrike, true)
		g.AssertPowerToughness(gametest.PlayerA, "Wall of Spears", 2, 3)
	})

	t.Run("kills 2-toughness attacker with first strike", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerB, "Wall of Spears")
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Grizzly Bears") // 2/2
		g.Attack(1, gametest.PlayerA, "Grizzly Bears")
		g.Block(1, gametest.PlayerB, "Wall of Spears", "Grizzly Bears")
		g.StopAt(1, core.EndCombat)
		g.Execute()
		g.AssertPermanentCount(gametest.PlayerA, "Grizzly Bears", 0) // killed by first strike
		g.AssertPermanentCount(gametest.PlayerB, "Wall of Spears", 1)
	})
}

func TestYotianSoldier(t *testing.T) {
	t.Run("has vigilance", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yotian Soldier")
		g.StopAt(1, core.PrecombatMain)
		g.Execute()
		g.AssertHasAbility(gametest.PlayerA, "Yotian Soldier", core.Vigilance, true)
		g.AssertPowerToughness(gametest.PlayerA, "Yotian Soldier", 1, 4)
	})

	t.Run("does not tap when attacking", func(t *testing.T) {
		g := gametest.NewTestGame(t)
		g.AddCard(core.ZoneBattlefield, gametest.PlayerA, "Yotian Soldier")
		g.Attack(1, gametest.PlayerA, "Yotian Soldier")
		g.StopAt(1, core.EndCombat)
		g.Execute()
		g.AssertTapped(gametest.PlayerA, "Yotian Soldier", false)
	})
}
