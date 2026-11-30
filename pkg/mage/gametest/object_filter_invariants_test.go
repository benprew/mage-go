package gametest

import (
	"slices"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestObjectFilterInvariantBattlefieldAndHand(t *testing.T) {
	tg := NewTestGame(t)
	player := tg.GetPlayer(PlayerA)
	controller := player.PlayerID()
	filter := mage.ObjectAnd(mage.ObjectHasType(core.TypeCreature), mage.ObjectNamed("Filter Scout"))

	scout := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Scout", "{2}", 2, 2), controller)
	phased := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Scout", "{2}", 2, 2), controller)
	tg.PhaseOut(phased.ID())
	tg.PutOnBattlefieldForSetup(mage.NewLand("Filter Scout"), controller)
	card := mage.NewCreature("Filter Scout", "{2}", 2, 2)
	player.AddToHand(card)
	player.AddToHand(mage.NewLand("Filter Scout"))

	if got := tg.FilterBattlefield(filter); len(got) != 1 || got[0].ID() != scout.ID() {
		t.Fatalf("battlefield matches = %v, want only the phased-in scout", got)
	}
	if got := mage.TargetCardInHand(filter).Possible(controller, nil, tg.Game); !slices.Equal(got, []uuid.UUID{card.ID()}) {
		t.Fatalf("hand targets = %v, want [%v]", got, card.ID())
	}
	target := mage.TargetCreature(filter, mage.ManaValueIs(mage.EqualTo(mage.XValue())))
	for _, x := range []int{0, 2} {
		var want []uuid.UUID
		if x == 2 {
			want = []uuid.UUID{scout.ID()}
		}
		ctx := mage.TargetingContext{X: x, XSpecified: true}
		if got := mage.PossibleTargets(target, controller, nil, tg.Game, ctx); !slices.Equal(got, want) {
			t.Fatalf("creature targets for X = %d: got %v, want %v", x, got, want)
		}
	}
}

func TestObjectFilterInvariantTapCost(t *testing.T) {
	tg := NewTestGame(t)
	controller := tg.getPlayerID(PlayerA)
	opponent := tg.getPlayerID(PlayerB)
	source := tg.PutOnBattlefieldForSetup(mage.NewArtifact("Filter Relic", ""), controller)
	ally := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Ally", "", 1, 1), controller)
	enemy := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Opponent", "", 1, 1), opponent)
	ally.RevokeBaseAttr(core.AttrSummonSick)
	enemy.RevokeBaseAttr(core.AttrSummonSick)

	filter := mage.ObjectAnd(mage.IsCreature, mage.ObjectControlledBy(mage.SelectController()), mage.ObjectIsUntapped())
	cost := mage.TapMatchingCost(filter, "Tap an untapped creature you control")
	if !cost.CanPay(source.ID(), controller, tg.Game) {
		t.Fatal("the untapped ally must be eligible to pay the cost")
	}
	if err := cost.Pay(source.ID(), controller, tg.Game); err != nil {
		t.Fatal(err)
	}
	tg.AssertTapped(PlayerA, "Filter Ally", true)
	tg.AssertTapped(PlayerB, "Filter Opponent", false)
	if cost.CanPay(source.ID(), controller, tg.Game) {
		t.Fatal("the tapped ally must be ineligible to pay the cost")
	}
	if filter.Match(ally, tg.Game, mage.AbilityContext{SourceID: source.ID(), Controller: controller}) {
		t.Fatal("the filter must read the new tap status")
	}
}

func TestObjectFilterInvariantDeathSnapshot(t *testing.T) {
	tg := NewTestGame(t)
	controller := tg.getPlayerID(PlayerA)
	opponent := tg.getPlayerID(PlayerB)
	filter := mage.ObjectAnd(
		mage.IsCreature, mage.IsTapped, mage.HasPowerGTE(3),
		mage.ObjectControlledBy(mage.SelectController()), mage.OtherThan(mage.SourceObject()),
	)
	watcher := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Watcher", "", 3, 3,
		mage.WithStaticAbility(mage.BoostControlledCreatures(1, 1, mage.OtherThan(mage.SourceObject()))),
		mage.WithAbility(mage.NewTriggeredAbility(mage.WhenPermanentDies(filter), mage.GainLife(1))),
	), controller)
	ally := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Fallen Ally", "", 1, 1), controller)
	enemy := tg.PutOnBattlefieldForSetup(mage.NewCreature("Filter Surviving Enemy", "", 3, 3), opponent)
	tg.AddCountersWithReplacement(ally, core.P1P1, 1, watcher.ID(), false)
	tg.TapPermanent(ally)
	tg.TapPermanent(watcher)
	tg.TapPermanent(enemy)

	effect := mage.Destroy(mage.BattlefieldObjects(filter))
	if err := mage.ApplyEffect(tg.Game, effect, watcher.ID(), controller, nil); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()

	tg.AssertGraveyardCount(PlayerA, "Filter Fallen Ally", 1)
	tg.AssertPermanentCount(PlayerA, "Filter Watcher", 1)
	tg.AssertPermanentCount(PlayerB, "Filter Surviving Enemy", 1)
	tg.AssertLife(PlayerA, 21)
}
