package gametest

import (
	"testing"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestMain(m *testing.M) {
	// Register test cards after the set packages initialize.
	registerBandingTestCards()
	ch03RegisterCards()
	registerCh07bTestCards()
	registerTurnMainTestCards()
	m.Run()
}

func TestHarnessSmokeTest(t *testing.T) {
	if !mage.CardRegistered("Smoke Test Creature") {
		mage.Register("Smoke Test Creature", func() *mage.Card {
			return mage.NewCreature("Smoke Test Creature", "{1}{G}", 2, 2, mage.WithSubTypes("Beast"))
		})
	}

	tg := NewTestGame(t)
	tg.AddCard(core.ZoneBattlefield, PlayerA, "Smoke Test Creature")
	tg.StopAt(1, core.PrecombatMain)
	tg.Execute()

	tg.AssertPermanentCount(PlayerA, "Smoke Test Creature", 1)
	tg.AssertPowerToughness(PlayerA, "Smoke Test Creature", 2, 2)
	tg.AssertLife(PlayerA, 20)
	tg.AssertLife(PlayerB, 20)
}
