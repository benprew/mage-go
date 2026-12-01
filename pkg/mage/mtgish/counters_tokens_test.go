package mtgish

import (
	"slices"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/gametest"
)

func TestCompiledJavelinCost(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	targets := []uuid.UUID{b.PlayerID()}
	javelineers := tg.PutOnBattlefield(migrationCard(t, "Icatian Javelineers").NewInstance(a.PlayerID()), a.PlayerID())
	if got := javelineers.Counters[core.Javelin]; got != 1 || tg.StackSize() != 0 {
		t.Fatalf("entry left %d javelin counters and %d stack objects", got, tg.StackSize())
	}
	javelineers.RevokeBaseAttr(core.AttrSummonSick)
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), javelineers.ID(), 1, targets); err != nil {
		t.Fatal(err)
	}
	if !javelineers.Tapped || javelineers.Counters[core.Javelin] != 0 || tg.StackSize() != 1 {
		t.Fatal("activation must pay both costs before resolution")
	}
	tg.ResolveStack()
	tg.UntapPermanent(javelineers)
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), javelineers.ID(), 1, targets); err == nil || javelineers.Tapped || tg.StackSize() != 0 {
		t.Fatal("activation without a javelin counter must leave the game state intact")
	}
	tg.AssertLife(gametest.PlayerB, 19)
}

func TestCompiledThallidUpkeepAndTokens(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	thallid := tg.PutOnBattlefield(migrationCard(t, "Thallid").NewInstance(a.PlayerID()), a.PlayerID())
	tg.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: b.PlayerID()})
	tg.PutTriggersOnStack()
	if tg.StackSize() != 0 {
		t.Fatal("Thallid triggered during the opponent's upkeep")
	}
	for range 3 {
		tg.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
		tg.PutTriggersOnStack()
		tg.ResolveStack()
	}
	if got := thallid.Counters[core.Spore]; got != 3 {
		t.Fatalf("spore counters = %d, want 3", got)
	}
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), thallid.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.AssertPermanentCount(gametest.PlayerA, "Saproling Token", 1)
	tg.AssertCounterCount(gametest.PlayerA, "Thallid", core.Spore, 0)
}

func TestCompiledLifecraftersGiftUsesCurrentCounters(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	spell := migrationCard(t, "Lifecrafter's Gift").NewInstance(a.PlayerID())
	target := tg.PutOnBattlefield(mage.NewCreature("Target", "{1}", 2, 2), a.PlayerID())
	ally := tg.PutOnBattlefield(mage.NewCreature("Ally", "{1}", 2, 2), a.PlayerID())
	rival := tg.PutOnBattlefield(mage.NewCreature("Rival", "{1}", 2, 2), b.PlayerID())
	artifact := tg.PutOnBattlefield(mage.NewArtifact("Artifact", "{1}"), a.PlayerID())
	tg.AddCountersWithReplacement(target, core.M1M1, 1, uuid.Nil(), false)
	for _, permanent := range []*mage.Permanent{ally, rival, artifact} {
		tg.AddCountersWithReplacement(permanent, core.P1P1, 1, uuid.Nil(), false)
	}
	a.AddToHand(spell)
	a.ManaPool().Add(core.Green, 4)
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.AssertCounterCount(gametest.PlayerA, "Target", core.P1P1, 1)
	tg.AssertCounterCount(gametest.PlayerA, "Target", core.M1M1, 0)
	tg.AssertCounterCount(gametest.PlayerA, "Ally", core.P1P1, 2)
	tg.AssertCounterCount(gametest.PlayerB, "Rival", core.P1P1, 1)
	tg.AssertCounterCount(gametest.PlayerA, "Artifact", core.P1P1, 1)
}

func TestCompiledSupplyRunnersExcludesItself(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	tg.PutOnBattlefield(mage.NewCreature("Ally", "{1}", 2, 2), a.PlayerID())
	tg.PutOnBattlefield(mage.NewCreature("Rival", "{1}", 2, 2), b.PlayerID())
	tg.PutOnBattlefield(migrationCard(t, "Supply Runners").NewInstance(a.PlayerID()), a.PlayerID())
	tg.PutTriggersOnStack()
	tg.ResolveStack()
	tg.AssertCounterCount(gametest.PlayerA, "Supply Runners", core.P1P1, 0)
	tg.AssertCounterCount(gametest.PlayerA, "Ally", core.P1P1, 1)
	tg.AssertCounterCount(gametest.PlayerB, "Rival", core.P1P1, 0)
}

func TestCompiledSupplyRunnersCountsReturnedCardAsOtherCreature(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a := tg.GetPlayer(gametest.PlayerA)
	card := migrationCard(t, "Supply Runners").NewInstance(a.PlayerID())
	original := tg.PutOnBattlefield(card, a.PlayerID())
	tg.PutTriggersOnStack()
	tg.ExilePermanent(original)
	card, ok := tg.RemoveFromExile(original.ID())
	if !ok {
		t.Fatal("could not move Supply Runners from exile")
	}
	tg.PutOnBattlefield(card, a.PlayerID())
	tg.ResolveStack()
	tg.AssertCounterCount(gametest.PlayerA, "Supply Runners", core.P1P1, 1)
}

func TestCompiledPterafractylEntryUsesItsOwnX(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	definition := migrationCard(t, "Pterafractyl")
	spell := definition.NewInstance(a.PlayerID())
	a.AddToHand(spell)
	a.ManaPool().Add(core.Green, 3)
	a.ManaPool().Add(core.Blue, 1)
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), nil, 2); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.AssertCounterCount(gametest.PlayerA, "Pterafractyl", core.P1P1, 2)

	tg.SetXValue(7)
	put := tg.PutOnBattlefield(definition.NewInstance(a.PlayerID()), a.PlayerID())
	if got := put.Counters[core.P1P1]; got != 0 {
		t.Fatalf("permanent that entered without casting got %d counters", got)
	}
}

func TestCompiledDragonFodderCreatesTokensTogether(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	goblins := mage.ObjectHasSubtype("Goblin")
	watcher := mage.WhenPermanentEntersBattlefield(mage.CharacteristicFilter("Goblin enters with another Goblin",
		func(object mage.ObjectView, game mage.GameReader) bool {
			return object.ViewHasSubType("Goblin") && len(game.FilterBattlefield(goblins)) == 2
		}))
	tg.PutOnBattlefield(mage.NewEnchantment("Watcher", "{1}",
		mage.WithAbility(mage.NewTriggeredAbility(watcher, mage.WithEffects(mage.GainLife(1))))), a.PlayerID())
	spell := migrationCard(t, "Dragon Fodder").NewInstance(a.PlayerID())
	a.AddToHand(spell)
	a.ManaPool().Add(core.Red, 2)
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.PutTriggersOnStack()
	tg.ResolveStack()
	tg.AssertLife(gametest.PlayerA, 22)
	tokens := tg.FilterBattlefield(goblins)
	if len(tokens) != 2 || tokens[0].ID() == tokens[1].ID() {
		t.Fatal("expected two distinct Goblin tokens")
	}
	for _, token := range tokens {
		if token.Name() != "Goblin Token" || !token.IsToken || token.Card.Owner() != a.PlayerID() ||
			token.ControllerID() != a.PlayerID() || !token.HasType(core.TypeCreature) ||
			!slices.Equal(token.Colors(), []core.Color{core.Red}) ||
			token.CurrentPower(tg.Game) != 1 || token.CurrentToughness(tg.Game) != 1 {
			t.Fatalf("wrong Goblin token characteristics: %s", token.Name())
		}
	}
}

func TestCompiledFlurryOfHornsGivesTokensHaste(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	spell := migrationCard(t, "Flurry of Horns").NewInstance(a.PlayerID())
	a.AddToHand(spell)
	a.ManaPool().Add(core.Red, 5)
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.AssertPermanentCount(gametest.PlayerA, "Minotaur Token", 2)
	for _, token := range tg.FilterBattlefield(mage.ObjectHasSubtype("Minotaur")) {
		if !token.HasKeyword(core.Haste) || token.CurrentPower(tg.Game) != 2 || token.CurrentToughness(tg.Game) != 3 {
			t.Fatal("each Minotaur must be 2/3 with haste")
		}
	}
}

func TestCompiledBakeIntoAPieNeedsLegalTarget(t *testing.T) {
	for _, legal := range []bool{true, false} {
		tg := gametest.NewTestGame(t)
		a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
		spell := migrationCard(t, "Bake into a Pie").NewInstance(a.PlayerID())
		target := tg.PutOnBattlefield(mage.NewCreature("Target", "{1}", 2, 2), b.PlayerID())
		a.AddToHand(spell)
		a.ManaPool().Add(core.Black, 4)
		if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		if !legal {
			tg.ExilePermanent(target)
		}
		tg.ResolveStack()
		if !legal {
			tg.AssertPermanentCount(gametest.PlayerA, "Food", 0)
			continue
		}
		tg.AssertGraveyardCount(gametest.PlayerB, "Target", 1)
		food := tg.FindPermanentByName("Food", a.PlayerID())
		if food == nil || !food.IsToken || !food.HasType(core.TypeArtifact) || !food.HasSubType("Food") {
			t.Fatal("spell did not create a Food artifact")
		}
		a.ManaPool().Add(core.Colorless, 2)
		if err := tg.ActivateAbilityByIndex(a.PlayerID(), food.ID(), 0, nil); err != nil {
			t.Fatal(err)
		}
		tg.ResolveStack()
		tg.AssertLife(gametest.PlayerA, 23)
		tg.AssertPermanentCount(gametest.PlayerA, "Food", 0)
	}
}
