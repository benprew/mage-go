package mtgish

import (
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestCompiledPhasingAndPhaseOut(t *testing.T) {
	crocDef := setRecord(t, "mirage", "Sandbar Crocodile")
	rippleDef := setRecord(t, "mirage", "Reality Ripple")

	t.Run("Phasing cycles on controller untap", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		croc := g.PutOnBattlefield(crocDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.ApplyContinuousEffects()

		if croc.PhasedOut {
			t.Fatal("creature should start phased in")
		}
		g.RunStepWithPriority(core.Untap)
		if !croc.PhasedOut {
			t.Fatal("Phasing creature must phase out during controller untap step")
		}
		// Opponent turn must not phase it back in.
		g.SetActivePlayerIndex(1)
		g.RunStepWithPriority(core.Untap)
		if !croc.PhasedOut {
			t.Fatal("Phasing creature must stay phased out during opponent untap step")
		}
		// Controller next turn phases it back in.
		g.SetActivePlayerIndex(0)
		g.RunStepWithPriority(core.Untap)
		if croc.PhasedOut {
			t.Fatal("Phasing creature must phase back in during controller next untap step")
		}
	})

	t.Run("Reality Ripple phases out target creature", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		ripple := rippleDef.NewInstance(a.PlayerID())
		a.AddToHand(ripple)
		a.ManaPool().Add(core.Blue, 1)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), ripple.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if !bear.PhasedOut {
			t.Fatal("Reality Ripple must phase out target creature")
		}
	})
}

func TestCompiledTeferisVeilAndCombatTriggers(t *testing.T) {
	veilDef := setRecord(t, "weatherlight", "Teferi's Veil")
	berserkerDef := setRecord(t, "exodus", "Elvish Berserker")
	sidarDef := setRecord(t, "mirage", "Sidar Jabari")

	t.Run("Teferis Veil phases out attacking creature at end of combat", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.PutOnBattlefield(veilDef.NewInstance(a.PlayerID()), a.PlayerID())
		bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), a.PlayerID())
		bear.RevokeBaseAttr(core.AttrSummonSick)
		g.ApplyContinuousEffects()

		g.FireEvent(core.GameEvent{
			Type:     core.EvtDeclaredAttacker,
			SourceID: bear.ID(),
			PlayerID: a.PlayerID(),
			TargetID: b.PlayerID(),
		})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if bear.PhasedOut {
			t.Fatal("attacking creature must not phase out before end of combat")
		}
		g.FireEvent(core.GameEvent{Type: core.EvtEndOfCombat, PlayerID: a.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if !bear.PhasedOut {
			t.Fatal("Teferi's Veil delayed trigger must phase out the attacking creature at end of combat")
		}
	})

	t.Run("Elvish Berserker boosts for each blocker", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		berserker := g.PutOnBattlefield(berserkerDef.NewInstance(a.PlayerID()), a.PlayerID())
		berserker.RevokeBaseAttr(core.AttrSummonSick)
		blk1 := g.PutOnBattlefield(mage.NewCreature("Guard1", "{W}", 1, 1), b.PlayerID())
		blk2 := g.PutOnBattlefield(mage.NewCreature("Guard2", "{W}", 1, 1), b.PlayerID())
		g.ApplyContinuousEffects()

		g.GetCombat().AddAttacker(berserker.ID(), b.PlayerID())
		g.GetCombat().AddBlocker(blk1.ID(), berserker.ID())
		g.GetCombat().AddBlocker(blk2.ID(), berserker.ID())
		g.FireEvent(core.GameEvent{Type: core.EvtBlockersDecl, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		g.ApplyContinuousEffects()

		if berserker.CurrentPower(g) != 3 || berserker.CurrentToughness(g) != 3 {
			t.Fatalf("Elvish Berserker blocked by 2 creatures = %d/%d, want 3/3", berserker.CurrentPower(g), berserker.CurrentToughness(g))
		}
	})

	t.Run("Sidar Jabari taps defending player's creature on attack", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		sidar := g.PutOnBattlefield(sidarDef.NewInstance(a.PlayerID()), a.PlayerID())
		sidar.RevokeBaseAttr(core.AttrSummonSick)
		defenderCreature := g.PutOnBattlefield(mage.NewCreature("Guard", "{W}", 1, 1), b.PlayerID())
		g.ApplyContinuousEffects()

		g.FireEvent(core.GameEvent{
			Type:     core.EvtDeclaredAttacker,
			SourceID: sidar.ID(),
			PlayerID: a.PlayerID(),
			TargetID: b.PlayerID(),
		})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if !defenderCreature.Tapped {
			t.Fatal("Sidar Jabari must tap target creature defending player controls")
		}
	})
}

func TestCompiledChimeraSacrificeAndMultipleDamage(t *testing.T) {
	chimeraDef := setRecord(t, "visions", "Brass-Talon Chimera")
	altarDef := setRecord(t, "tempest", "Altar of Dementia")
	slingerDef := setRecord(t, "tempest", "Fireslinger")

	t.Run("Brass-Talon Chimera adds +2/+2 counter and indefinite First Strike", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		src := g.PutOnBattlefield(chimeraDef.NewInstance(a.PlayerID()), a.PlayerID())
		dst := g.PutOnBattlefield(mage.NewCreature("Test Chimera", "{3}", 2, 2, mage.WithSubTypes("Chimera")), a.PlayerID())
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), src.ID(), 1, []uuid.UUID{dst.ID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()

		if g.FindPermanent(src.ID()) != nil {
			t.Fatal("source Chimera must be sacrificed")
		}
		if dst.Counters[core.P2P2] != 1 || dst.CurrentPower(g) != 4 || dst.CurrentToughness(g) != 4 {
			t.Fatalf("target Chimera = %d/%d with %d +2/+2 counters, want 4/4 with 1", dst.CurrentPower(g), dst.CurrentToughness(g), dst.Counters[core.P2P2])
		}
		if !dst.HasKeyword(core.FirstStrike) {
			t.Fatal("target Chimera must gain First Strike")
		}
		// Indefinite effect must survive cleanup.
		g.RunStepWithPriority(core.Cleanup)
		g.ApplyContinuousEffects()
		if !dst.HasKeyword(core.FirstStrike) {
			t.Fatal("First Strike granted by Chimera must persist past end of turn")
		}
	})

	t.Run("Altar of Dementia mills equal to sacrificed creature power", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		altar := g.PutOnBattlefield(altarDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.PutOnBattlefield(mage.NewCreature("Beast", "{3}{G}", 4, 4), a.PlayerID())
		for range 6 {
			b.AddToLibrary(mage.NewLand("Island", mage.WithSubTypes("Island")))
		}
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), altar.ID(), 0, []uuid.UUID{b.PlayerID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if len(b.Graveyard()) != 4 {
			t.Fatalf("opponent milled %d cards, want 4", len(b.Graveyard()))
		}
	})

	t.Run("Fireslinger deals 1 to target and 1 to controller", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		slinger := g.PutOnBattlefield(slingerDef.NewInstance(a.PlayerID()), a.PlayerID())
		slinger.RevokeBaseAttr(core.AttrSummonSick)
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), slinger.ID(), 0, []uuid.UUID{b.PlayerID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if a.Life() != 19 || b.Life() != 19 {
			t.Fatalf("life totals A=%d B=%d, want 19 and 19", a.Life(), b.Life())
		}
	})
}

func TestCompiledDynamicNumbersXAndMultiTargets(t *testing.T) {
	basketDef := setRecord(t, "visions", "Snake Basket")
	spiteDef := setRecord(t, "tempest", "Reckless Spite")
	dawnDef := setRecord(t, "portal", "Renewing Dawn")
	impactDef := setRecord(t, "tempest", "Sudden Impact")
	offeringDef := setRecord(t, "tempest", "Serene Offering")

	t.Run("Snake Basket creates X Snake tokens", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		basket := g.PutOnBattlefield(basketDef.NewInstance(a.PlayerID()), a.PlayerID())
		a.ManaPool().Add(core.Colorless, 3)

		g.SetXValue(3)
		if err := g.ActivateAbilityByIndex(a.PlayerID(), basket.ID(), 0, nil); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		snakes := g.CountBattlefield(mage.ObjectHasSubtype("Snake"))
		if snakes != 3 {
			t.Fatalf("created %d Snake tokens, want 3", snakes)
		}
	})

	t.Run("Reckless Spite destroys two target nonblack creatures and loses 5 life", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		c1 := g.PutOnBattlefield(mage.NewCreature("Bear1", "{1}{G}", 2, 2), b.PlayerID())
		c2 := g.PutOnBattlefield(mage.NewCreature("Bear2", "{1}{G}", 2, 2), b.PlayerID())
		spite := spiteDef.NewInstance(a.PlayerID())
		a.AddToHand(spite)
		a.ManaPool().Add(core.Black, 2)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), spite.ID(), []uuid.UUID{c1.ID(), c2.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(c1.ID()) != nil || g.FindPermanent(c2.ID()) != nil {
			t.Fatal("Reckless Spite must destroy both targeted creatures")
		}
		if a.Life() != 15 {
			t.Fatalf("controller life = %d, want 15", a.Life())
		}
	})

	t.Run("Renewing Dawn gains 2 life per Mountain target opponent controls", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		g.PutOnBattlefield(mage.NewLand("Mountain", mage.WithSubTypes("Mountain")), b.PlayerID())
		g.PutOnBattlefield(mage.NewLand("Mountain", mage.WithSubTypes("Mountain")), b.PlayerID())
		g.PutOnBattlefield(mage.NewLand("Mountain", mage.WithSubTypes("Mountain")), a.PlayerID())
		dawn := dawnDef.NewInstance(a.PlayerID())
		a.AddToHand(dawn)
		a.ManaPool().Add(core.White, 1)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), dawn.ID(), []uuid.UUID{b.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if a.Life() != 24 {
			t.Fatalf("controller life = %d, want 24", a.Life())
		}
	})

	t.Run("Sudden Impact deals damage equal to target player hand size", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		for range 4 {
			b.AddToHand(mage.NewLand("Forest", mage.WithSubTypes("Forest")))
		}
		impact := impactDef.NewInstance(a.PlayerID())
		a.AddToHand(impact)
		a.ManaPool().Add(core.Red, 1)
		a.ManaPool().Add(core.Colorless, 3)

		if err := g.CastSpellByID(a.PlayerID(), impact.ID(), []uuid.UUID{b.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if b.Life() != 16 {
			t.Fatalf("target player life = %d, want 16", b.Life())
		}
	})

	t.Run("Serene Offering destroys enchantment and gains life equal to its mana value", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		ench := g.PutOnBattlefield(mage.NewEnchantment("Big Ench", "{3}{G}{G}"), b.PlayerID())
		offering := offeringDef.NewInstance(a.PlayerID())
		a.AddToHand(offering)
		a.ManaPool().Add(core.White, 1)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), offering.ID(), []uuid.UUID{ench.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(ench.ID()) != nil {
			t.Fatal("Serene Offering must destroy target enchantment")
		}
		if a.Life() != 25 {
			t.Fatalf("controller life = %d, want 25", a.Life())
		}
	})
}

func TestCompiledReanimationGraveyardAndBounce(t *testing.T) {
	breathDef := setRecord(t, "portal", "Breath of Life")
	reclaimDef := setRecord(t, "exodus", "Reclaim")
	hammerDef := setRecord(t, "mirage", "Hammer of Bogardan")
	evacDef := setRecord(t, "stronghold", "Evacuation")
	drakeDef := setRecord(t, "visions", "Shrieking Drake")
	stuporDef := setRecord(t, "mirage", "Stupor")
	warpDef := setRecord(t, "tempest", "Time Warp")

	t.Run("Breath of Life returns creature from graveyard to battlefield", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		angel := mage.NewCreature("Angel", "{3}{W}{W}", 4, 4)
		angel.SetOwner(a.PlayerID())
		a.AddToGraveyard(angel)
		breath := breathDef.NewInstance(a.PlayerID())
		a.AddToHand(breath)
		a.ManaPool().Add(core.White, 1)
		a.ManaPool().Add(core.Colorless, 3)

		if err := g.CastSpellByID(a.PlayerID(), breath.ID(), []uuid.UUID{angel.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(angel.ID()) == nil {
			t.Fatal("Breath of Life must return targeted creature to the battlefield")
		}
	})

	t.Run("Reclaim puts graveyard card on top of owner library", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		top := mage.NewLand("Forest", mage.WithSubTypes("Forest"))
		a.AddToLibrary(top)
		bolt := mage.NewInstant("Bolt", "{R}", nil)
		bolt.SetOwner(a.PlayerID())
		a.AddToGraveyard(bolt)
		reclaim := reclaimDef.NewInstance(a.PlayerID())
		a.AddToHand(reclaim)
		a.ManaPool().Add(core.Green, 1)

		if err := g.CastSpellByID(a.PlayerID(), reclaim.ID(), []uuid.UUID{bolt.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if len(a.Library()) == 0 || a.Library()[0].ID() != bolt.ID() {
			t.Fatal("Reclaim must put targeted graveyard card on top of library")
		}
	})

	t.Run("Hammer of Bogardan returns from graveyard during upkeep", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.Upkeep)
		hammer := hammerDef.NewInstance(a.PlayerID())
		a.AddToGraveyard(hammer)
		a.ManaPool().Add(core.Red, 3)
		a.ManaPool().Add(core.Colorless, 2)

		if err := g.ActivateGraveyardAbility(a.PlayerID(), hammer.ID(), 1, nil); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if len(a.Hand()) != 1 || a.Hand()[0].ID() != hammer.ID() {
			t.Fatal("Hammer of Bogardan must return from graveyard to hand")
		}
	})

	t.Run("Evacuation bounces all creatures and Shrieking Drake bounces a controlled creature", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		c1 := g.PutOnBattlefield(mage.NewCreature("Bear1", "{1}{G}", 2, 2), a.PlayerID())
		c2 := g.PutOnBattlefield(mage.NewCreature("Bear2", "{1}{G}", 2, 2), b.PlayerID())
		evac := evacDef.NewInstance(a.PlayerID())
		a.AddToHand(evac)
		a.ManaPool().Add(core.Blue, 2)
		a.ManaPool().Add(core.Colorless, 3)

		if err := g.CastSpellByID(a.PlayerID(), evac.ID(), nil, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(c1.ID()) != nil || g.FindPermanent(c2.ID()) != nil {
			t.Fatal("Evacuation must return all creatures to their owners' hands")
		}

		drake := drakeDef.NewInstance(a.PlayerID())
		g.PutOnBattlefield(drake, a.PlayerID())
		g.PutTriggersOnStack()
		g.ResolveStack()
		if g.FindPermanent(drake.ID()) != nil {
			t.Fatal("Shrieking Drake ETB must bounce itself when it is the only creature you control")
		}
	})

	t.Run("Stupor forces two discards and Time Warp grants target player an extra turn", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		for range 3 {
			b.AddToHand(mage.NewLand("Swamp", mage.WithSubTypes("Swamp")))
		}
		stupor := stuporDef.NewInstance(a.PlayerID())
		a.AddToHand(stupor)
		a.ManaPool().Add(core.Black, 1)
		a.ManaPool().Add(core.Colorless, 2)

		if err := g.CastSpellByID(a.PlayerID(), stupor.ID(), []uuid.UUID{b.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if len(b.Hand()) != 1 {
			t.Fatalf("opponent hand size = %d, want 1 after Stupor", len(b.Hand()))
		}

		warp := warpDef.NewInstance(a.PlayerID())
		a.AddToHand(warp)
		a.ManaPool().Add(core.Blue, 2)
		a.ManaPool().Add(core.Colorless, 3)
		if err := g.CastSpellByID(a.PlayerID(), warp.ID(), []uuid.UUID{a.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if !g.HasExtraTurns() {
			t.Fatal("Time Warp must grant an extra turn")
		}
	})
}

func TestCompiledControlPreventionGlobalRulesAndLandTriggers(t *testing.T) {
	idolDef := setRecord(t, "tempest", "Jinxed Idol")
	invulnDef := setRecord(t, "tempest", "Invulnerability")
	foliageDef := setRecord(t, "weatherlight", "Dense Foliage")
	chillDef := setRecord(t, "tempest", "Chill")
	auraDef := setRecord(t, "weatherlight", "Aura of Silence")
	peaceDef := setRecord(t, "weatherlight", "Peacekeeper")
	hornDef := setRecord(t, "stronghold", "Horn of Greed")
	fighterDef := setRecord(t, "visions", "Resistance Fighter")

	t.Run("Jinxed Idol gives control to target opponent", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		idol := g.PutOnBattlefield(idolDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.PutOnBattlefield(mage.NewCreature("Fodder", "{1}", 1, 1), a.PlayerID())
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), idol.ID(), 1, []uuid.UUID{b.PlayerID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if idol.ControllerID() != b.PlayerID() {
			t.Fatalf("Jinxed Idol controller = %v, want opponent %v", idol.ControllerID(), b.PlayerID())
		}
	})

	t.Run("Invulnerability prevents next damage from chosen colorless source", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: false}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		golem := g.PutOnBattlefield(mage.NewCreature("Golem", "{4}", 3, 3), b.PlayerID())
		invuln := invulnDef.NewInstance(a.PlayerID())
		a.AddToHand(invuln)
		a.ManaPool().Add(core.White, 1)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), invuln.ID(), nil, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.DealDamageToPlayer(a, 3, golem.ID())
		if a.Life() != 20 {
			t.Fatalf("Invulnerability must prevent chosen colorless source damage, life = %d", a.Life())
		}
	})

	t.Run("Dense Foliage blocks spell targeting and Peacekeeper blocks attacking", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.PutOnBattlefield(foliageDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.PutOnBattlefield(peaceDef.NewInstance(a.PlayerID()), a.PlayerID())
		bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		bear.RevokeBaseAttr(core.AttrSummonSick)
		g.ApplyContinuousEffects()

		bolt := mage.NewInstant("Bolt", "{R}", nil)
		if bear.CanBeTargetedBy(bolt, a.PlayerID(), g) {
			t.Fatal("Dense Foliage must stop spells from targeting creatures")
		}
		if bear.HasAttr(core.AttrCanAttack) {
			t.Fatal("Peacekeeper must stop creatures from attacking")
		}
	})

	t.Run("Chill and Aura of Silence increase spell costs", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.PutOnBattlefield(chillDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.PutOnBattlefield(auraDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.ApplyContinuousEffects()

		redSpell := mage.NewInstant("Bolt", "{R}", nil)
		a.AddToHand(redSpell)
		a.ManaPool().Add(core.Red, 1)
		if err := g.CastSpellByID(a.PlayerID(), redSpell.ID(), nil, 0); err == nil {
			t.Fatal("Chill must increase red spell cost by {2}")
		}

		artSpell := mage.NewArtifact("Relic", "{1}")
		b.AddToHand(artSpell)
		b.ManaPool().Add(core.Colorless, 1)
		if err := g.CastSpellByID(b.PlayerID(), artSpell.ID(), nil, 0); err == nil {
			t.Fatal("Aura of Silence must increase opponent artifact spell cost by {2}")
		}
	})

	t.Run("Horn of Greed draws when a player plays a land", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		g.PutOnBattlefield(hornDef.NewInstance(a.PlayerID()), a.PlayerID())
		a.AddToLibrary(mage.NewLand("Island", mage.WithSubTypes("Island")))
		forest := mage.NewLand("Forest", mage.WithSubTypes("Forest"))
		forest.SetOwner(a.PlayerID())
		a.AddToHand(forest)
		g.ApplyContinuousEffects()

		if err := g.PlayLand(a.PlayerID(), forest.ID()); err != nil {
			t.Fatal(err)
		}
		if len(a.Hand()) != 1 {
			t.Fatalf("Horn of Greed must draw a card when a land is played, hand = %d", len(a.Hand()))
		}
	})

	t.Run("Resistance Fighter prevents combat damage dealt by target creature", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		fighter := g.PutOnBattlefield(fighterDef.NewInstance(a.PlayerID()), a.PlayerID())
		giant := g.PutOnBattlefield(mage.NewCreature("Giant", "{3}{R}", 4, 4), b.PlayerID())
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), fighter.ID(), 0, []uuid.UUID{giant.ID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.GetCombat().AddAttacker(giant.ID(), a.PlayerID())
		g.ExecuteCombatDamage()
		if a.Life() != 20 {
			t.Fatalf("Resistance Fighter must prevent combat damage from target creature, life = %d", a.Life())
		}
	})
}
