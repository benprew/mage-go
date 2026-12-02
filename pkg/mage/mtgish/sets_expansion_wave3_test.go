package mtgish

import (
	"slices"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestCompiledConditionsAndConditionalRules(t *testing.T) {
	chokingDef := setRecord(t, "mirage", "Choking Sands")
	prowlerDef := setRecord(t, "stronghold", "Dream Prowler")
	eliteDef := setRecord(t, "exodus", "Skyshroud Elite")
	squadDef := setRecord(t, "tempest", "Mogg Squad")
	convDef := setRecord(t, "exodus", "Convalescence")
	cageDef := setRecord(t, "mirage", "Misers' Cage")
	sorcererDef := setRecord(t, "portal", "Capricious Sorcerer")
	bladeDef := setRecord(t, "portal", "Assassin's Blade")
	hydroDef := setRecord(t, "fifthedition", "Hydroblast")

	t.Run("Choking Sands deals 2 damage only when destroyed land is nonbasic", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		nonbasic := g.PutOnBattlefield(mage.NewLand("Wasteland"), b.PlayerID())
		spell := chokingDef.NewInstance(a.PlayerID())
		a.AddToHand(spell)
		a.ManaPool().Add(core.Black, 2)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), spell.ID(), []uuid.UUID{nonbasic.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(nonbasic.ID()) != nil {
			t.Fatal("Choking Sands must destroy target non-Swamp land")
		}
		if b.Life() != 18 {
			t.Fatalf("opponent life = %d, want 18 after destroying nonbasic land", b.Life())
		}
	})

	t.Run("Dream Prowler, Skyshroud Elite, and Mogg Squad evaluate conditional and dynamic static rules", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		prowler := g.PutOnBattlefield(prowlerDef.NewInstance(a.PlayerID()), a.PlayerID())
		elite := g.PutOnBattlefield(eliteDef.NewInstance(a.PlayerID()), a.PlayerID())
		squad := g.PutOnBattlefield(squadDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.ApplyContinuousEffects()

		if prowler.HasKeyword(core.UnblockableKW) {
			t.Fatal("Dream Prowler must not be unblockable when not attacking alone")
		}
		if elite.CurrentPower(g) != 1 || elite.CurrentToughness(g) != 1 {
			t.Fatalf("Skyshroud Elite without opponent nonbasic = %d/%d, want 1/1", elite.CurrentPower(g), elite.CurrentToughness(g))
		}
		if squad.CurrentPower(g) != 1 || squad.CurrentToughness(g) != 1 {
			t.Fatalf("Mogg Squad with 2 other creatures = %d/%d, want 1/1", squad.CurrentPower(g), squad.CurrentToughness(g))
		}

		g.GetCombat().AddAttacker(prowler.ID(), b.PlayerID())
		g.GetCombat().SnapshotAttackedAlone()
		g.PutOnBattlefield(mage.NewLand("City of Brass"), b.PlayerID())
		g.ApplyContinuousEffects()

		if !prowler.HasKeyword(core.UnblockableKW) {
			t.Fatal("Dream Prowler must be unblockable when attacking alone")
		}
		if elite.CurrentPower(g) != 2 || elite.CurrentToughness(g) != 3 {
			t.Fatalf("Skyshroud Elite with opponent nonbasic = %d/%d, want 2/3", elite.CurrentPower(g), elite.CurrentToughness(g))
		}
	})

	t.Run("Convalescence and Misers' Cage enforce intervening-if conditions", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.PutOnBattlefield(convDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.PutOnBattlefield(cageDef.NewInstance(a.PlayerID()), a.PlayerID())
		a.SetLife(10)
		for range 5 {
			b.AddToHand(mage.NewLand("Forest", mage.WithSubTypes("Forest")))
		}
		g.ApplyContinuousEffects()

		g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if a.Life() != 11 {
			t.Fatalf("Convalescence at 10 life must gain 1, got %d", a.Life())
		}

		g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if b.Life() != 18 {
			t.Fatalf("Misers' Cage with 5 cards in opponent hand must deal 2, got %d", b.Life())
		}
	})

	t.Run("Capricious Sorcerer activation and Assassin's Blade cast conditions enforce timing", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		sorc := g.PutOnBattlefield(sorcererDef.NewInstance(a.PlayerID()), a.PlayerID())
		sorc.RevokeBaseAttr(core.AttrSummonSick)
		g.SetStep(core.DeclareAttackers)
		if err := g.ActivateAbilityByIndex(a.PlayerID(), sorc.ID(), 0, []uuid.UUID{b.PlayerID()}); err == nil {
			t.Fatal("Capricious Sorcerer must not activate during DeclareAttackers")
		}
		g.SetStep(core.PrecombatMain)
		if err := g.ActivateAbilityByIndex(a.PlayerID(), sorc.ID(), 0, []uuid.UUID{b.PlayerID()}); err != nil {
			t.Fatalf("Capricious Sorcerer must activate during controller main phase: %v", err)
		}
		g.ResolveStack()
		if b.Life() != 19 {
			t.Fatalf("opponent life = %d, want 19", b.Life())
		}

		atk := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		blade := bladeDef.NewInstance(a.PlayerID())
		a.AddToHand(blade)
		a.ManaPool().Add(core.Black, 1)
		a.ManaPool().Add(core.Colorless, 1)
		if err := g.CastSpellByID(a.PlayerID(), blade.ID(), []uuid.UUID{atk.ID()}, 0); err == nil {
			t.Fatal("Assassin's Blade must fail outside DeclareAttackers")
		}
		g.SetStep(core.DeclareAttackers)
		g.GetCombat().AddAttacker(atk.ID(), a.PlayerID())
		if err := g.CastSpellByID(a.PlayerID(), blade.ID(), []uuid.UUID{atk.ID()}, 0); err != nil {
			t.Fatalf("Assassin's Blade must cast during DeclareAttackers while attacked: %v", err)
		}
		g.ResolveStack()
		if g.FindPermanent(atk.ID()) != nil {
			t.Fatal("Assassin's Blade must destroy target nonblack attacking creature")
		}
	})

	t.Run("Hydroblast counters only red spells", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), modeChoice: 0}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		bolt := mage.NewInstant("Bolt", "{R}", mage.NewTargetedSpell(mage.TargetPlayer(), mage.DealDamage(mage.Fixed(3))))
		b.AddToHand(bolt)
		b.ManaPool().Add(core.Red, 1)
		if err := g.CastSpellByID(b.PlayerID(), bolt.ID(), []uuid.UUID{a.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		hydro := hydroDef.NewInstance(a.PlayerID())
		a.AddToHand(hydro)
		a.ManaPool().Add(core.Blue, 1)
		if err := g.CastSpellByID(a.PlayerID(), hydro.ID(), []uuid.UUID{bolt.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if a.Life() != 20 {
			t.Fatalf("Hydroblast must counter red spell, life = %d", a.Life())
		}

		// Blue spell is not countered by Hydroblast.
		psionic := mage.NewInstant("Psionic", "{U}", mage.NewTargetedSpell(mage.TargetPlayer(), mage.DealDamage(mage.Fixed(2))))
		b.AddToHand(psionic)
		b.ManaPool().Add(core.Blue, 1)
		if err := g.CastSpellByID(b.PlayerID(), psionic.ID(), []uuid.UUID{a.PlayerID()}, 0); err != nil {
			t.Fatal(err)
		}
		hydro2 := hydroDef.NewInstance(a.PlayerID())
		a.AddToHand(hydro2)
		a.ManaPool().Add(core.Blue, 1)
		if err := g.CastSpellByID(a.PlayerID(), hydro2.ID(), []uuid.UUID{psionic.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if a.Life() != 18 {
			t.Fatalf("Hydroblast must not counter non-red spell, life = %d", a.Life())
		}
	})
}

func TestCompiledCDAsAnimationAndEntryReplacements(t *testing.T) {
	maroDef := setRecord(t, "mirage", "Maro")
	lhurgoyfDef := setRecord(t, "fifthedition", "Lhurgoyf")
	stonesDef := setRecord(t, "tempest", "Stalking Stones")
	druidDef := setRecord(t, "visions", "Quirion Druid")
	rootMazeDef := setRecord(t, "tempest", "Root Maze")

	t.Run("Maro and Lhurgoyf compute CDA power and toughness", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		for range 3 {
			a.AddToHand(mage.NewLand("Forest", mage.WithSubTypes("Forest")))
		}
		dead1 := mage.NewCreature("Bear1", "{1}{G}", 2, 2)
		dead2 := mage.NewCreature("Bear2", "{1}{G}", 2, 2)
		b.AddToGraveyard(dead1)
		a.AddToGraveyard(dead2)
		maro := g.PutOnBattlefield(maroDef.NewInstance(a.PlayerID()), a.PlayerID())
		goyf := g.PutOnBattlefield(lhurgoyfDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.ApplyContinuousEffects()

		if maro.CurrentPower(g) != 3 || maro.CurrentToughness(g) != 3 {
			t.Fatalf("Maro with 3 cards in hand = %d/%d, want 3/3", maro.CurrentPower(g), maro.CurrentToughness(g))
		}
		if goyf.CurrentPower(g) != 2 || goyf.CurrentToughness(g) != 3 {
			t.Fatalf("Lhurgoyf with 2 creatures in graveyards = %d/%d, want 2/3", goyf.CurrentPower(g), goyf.CurrentToughness(g))
		}
	})

	t.Run("Stalking Stones and Quirion Druid animate lands indefinitely", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		stones := g.PutOnBattlefield(stonesDef.NewInstance(a.PlayerID()), a.PlayerID())
		druid := g.PutOnBattlefield(druidDef.NewInstance(a.PlayerID()), a.PlayerID())
		druid.RevokeBaseAttr(core.AttrSummonSick)
		forest := g.PutOnBattlefield(mage.NewLand("Forest", mage.WithSubTypes("Forest")), a.PlayerID())
		g.ApplyContinuousEffects()

		a.ManaPool().Add(core.Colorless, 6)
		if err := g.ActivateAbilityByIndex(a.PlayerID(), stones.ID(), 1, nil); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if !stones.HasType(core.TypeCreature) || !stones.HasType(core.TypeArtifact) || !stones.HasSubType("Elemental") || stones.CurrentPower(g) != 3 || stones.CurrentToughness(g) != 3 {
			t.Fatalf("Stalking Stones animated state wrong: creature=%v artifact=%v elemental=%v %d/%d",
				stones.HasType(core.TypeCreature), stones.HasType(core.TypeArtifact), stones.HasSubType("Elemental"), stones.CurrentPower(g), stones.CurrentToughness(g))
		}

		a.ManaPool().Add(core.Green, 1)
		if err := g.ActivateAbilityByIndex(a.PlayerID(), druid.ID(), 0, []uuid.UUID{forest.ID()}); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if !forest.HasType(core.TypeCreature) || forest.CurrentPower(g) != 2 || !slices.Contains(forest.Colors(), core.Green) {
			t.Fatalf("Quirion Druid animated land wrong: creature=%v power=%d green=%v", forest.HasType(core.TypeCreature), forest.CurrentPower(g), slices.Contains(forest.Colors(), core.Green))
		}
	})

	t.Run("Root Maze makes artifacts and lands enter tapped", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.PutOnBattlefield(rootMazeDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.ApplyContinuousEffects()

		land := g.PutOnBattlefield(mage.NewLand("Island", mage.WithSubTypes("Island")), b.PlayerID())
		art := g.PutOnBattlefield(mage.NewArtifact("Relic", "{1}"), b.PlayerID())
		bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		if !land.Tapped || !art.Tapped {
			t.Fatalf("Root Maze must make artifacts and lands enter tapped (land=%v art=%v)", land.Tapped, art.Tapped)
		}
		if bear.Tapped {
			t.Fatal("Root Maze must not tap nonartifact creatures")
		}
	})
}

func TestCompiledDividedDamageGraveyardExileAndFlashSacrifice(t *testing.T) {
	forkedDef := setRecord(t, "portal", "Forked Lightning")
	necratogDef := setRecord(t, "weatherlight", "Necratog")
	specterDef := setRecord(t, "mirage", "Dread Specter")
	parapetDef := setRecord(t, "visions", "Parapet")

	t.Run("Forked Lightning divides 4 damage among target creatures", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.PrecombatMain)
		c1 := g.PutOnBattlefield(mage.NewCreature("Guard1", "{W}", 2, 2), b.PlayerID())
		c2 := g.PutOnBattlefield(mage.NewCreature("Guard2", "{W}", 2, 2), b.PlayerID())
		forked := forkedDef.NewInstance(a.PlayerID())
		a.AddToHand(forked)
		a.ManaPool().Add(core.Red, 1)
		a.ManaPool().Add(core.Colorless, 3)

		if err := g.CastSpellByID(a.PlayerID(), forked.ID(), []uuid.UUID{c1.ID(), c2.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(c1.ID()) != nil {
			t.Fatal("Forked Lightning must kill at least the first 2/2 creature")
		}
	})

	t.Run("Necratog exiles top creature card from graveyard to pump +2/+2", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		atog := g.PutOnBattlefield(necratogDef.NewInstance(a.PlayerID()), a.PlayerID())
		bottom := mage.NewCreature("BottomBear", "{1}{G}", 2, 2)
		top := mage.NewCreature("TopBear", "{1}{G}", 2, 2)
		a.AddToGraveyard(bottom)
		a.AddToGraveyard(top)
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), atog.ID(), 0, nil); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if atog.CurrentPower(g) != 3 || atog.CurrentToughness(g) != 4 {
			t.Fatalf("Necratog P/T = %d/%d, want 3/4", atog.CurrentPower(g), atog.CurrentToughness(g))
		}
		if len(a.Graveyard()) != 1 || a.Graveyard()[0].ID() != bottom.ID() {
			t.Fatal("Necratog must exile the top creature card of graveyard")
		}
	})

	t.Run("Dread Specter destroys blocked nonblack creature at end of combat", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		specter := g.PutOnBattlefield(specterDef.NewInstance(a.PlayerID()), a.PlayerID())
		attacker := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		g.ApplyContinuousEffects()

		g.FireEvent(core.GameEvent{Type: core.EvtDeclaredBlocker, SourceID: specter.ID(), TargetID: attacker.ID(), PlayerID: a.PlayerID(), Flag: true})
		g.PutTriggersOnStack()
		g.ResolveStack()
		g.FireEvent(core.GameEvent{Type: core.EvtEndOfCombat, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if g.FindPermanent(attacker.ID()) != nil {
			t.Fatal("Dread Specter delayed trigger must destroy the nonblack creature it blocked")
		}
	})

	t.Run("Parapet cast at instant speed sacrifices at cleanup", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		g.SetStep(core.DeclareAttackers)
		parapet := parapetDef.NewInstance(a.PlayerID())
		a.AddToHand(parapet)
		a.ManaPool().Add(core.White, 1)
		a.ManaPool().Add(core.Colorless, 1)

		if err := g.CastSpellByID(a.PlayerID(), parapet.ID(), nil, 0); err != nil {
			t.Fatalf("Parapet must cast at instant speed: %v", err)
		}
		g.ResolveStack()
		if g.FindPermanent(parapet.ID()) == nil {
			t.Fatal("Parapet must enter battlefield")
		}
		g.RunStepWithPriority(core.Cleanup)
		if g.FindPermanent(parapet.ID()) != nil {
			t.Fatal("Parapet cast at instant speed must be sacrificed at cleanup")
		}
	})
}

func TestCompiledMultiTargetHatredQuirionElvesAndCombatRules(t *testing.T) {
	brigadeDef := setRecord(t, "weatherlight", "Foriysian Brigade")
	smiteDef := setRecord(t, "stronghold", "Smite")
	cloakDef := setRecord(t, "mirage", "Cloak of Invisibility")
	scentDef := setRecord(t, "portal", "Alluring Scent")
	elvesDef := setRecord(t, "mirage", "Quirion Elves")
	hatredDef := setRecord(t, "exodus", "Hatred")
	grenadiersDef := setRecord(t, "weatherlight", "Goblin Grenadiers")

	t.Run("Foriysian Brigade, Smite, Cloak of Invisibility, and Alluring Scent", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		brigade := g.PutOnBattlefield(brigadeDef.NewInstance(a.PlayerID()), a.PlayerID())
		bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		wall := g.PutOnBattlefield(mage.NewCreature("Wall", "{1}{W}", 0, 4, mage.WithSubTypes("Wall"), mage.WithKeyword(core.Defender)), a.PlayerID())
		cloak := g.PutOnBattlefield(cloakDef.NewInstance(b.PlayerID()), b.PlayerID())
		g.Attach(cloak.ID(), bear.ID())
		g.ApplyContinuousEffects()

		if !brigade.HasKeyword(core.CanBlockAdditional) {
			t.Fatal("Foriysian Brigade must have CanBlockAdditional")
		}
		if mage.CanBlock(brigade, bear, g) {
			t.Fatal("non-Wall must not block creature enchanted with Cloak of Invisibility")
		}
		if !mage.CanBlock(wall, bear, g) {
			t.Fatal("Wall must be able to block creature enchanted with Cloak of Invisibility")
		}

		g.GetCombat().AddAttacker(bear.ID(), a.PlayerID())
		g.GetCombat().AddBlocker(wall.ID(), bear.ID())
		smite := smiteDef.NewInstance(a.PlayerID())
		a.AddToHand(smite)
		a.ManaPool().Add(core.White, 1)
		if err := g.CastSpellByID(a.PlayerID(), smite.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		if g.FindPermanent(bear.ID()) != nil {
			t.Fatal("Smite must destroy blocked creature")
		}

		g.SetStep(core.PrecombatMain)
		scent := scentDef.NewInstance(a.PlayerID())
		a.AddToHand(scent)
		a.ManaPool().Add(core.Green, 2)
		a.ManaPool().Add(core.Colorless, 1)
		if err := g.CastSpellByID(a.PlayerID(), scent.ID(), []uuid.UUID{brigade.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if !brigade.HasAttr(core.AttrMustBeBlocked) {
			t.Fatal("Alluring Scent must grant AttrMustBeBlocked")
		}
	})

	t.Run("Quirion Elves produces chosen color mana and Hatred pays X life for +X/+0", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		elves := g.PutOnBattlefield(elvesDef.NewInstance(a.PlayerID()), a.PlayerID())
		elves.RevokeBaseAttr(core.AttrSummonSick)
		elves.ChosenColor = core.Blue
		g.ApplyContinuousEffects()

		if err := g.ActivateAbilityByIndex(a.PlayerID(), elves.ID(), 2, nil); err != nil {
			t.Fatal(err)
		}
		if a.ManaPool().Count(core.Blue) != 1 {
			t.Fatalf("Quirion Elves chosen color mana = %d blue, want 1", a.ManaPool().Count(core.Blue))
		}

		hatred := hatredDef.NewInstance(a.PlayerID())
		a.AddToHand(hatred)
		a.ManaPool().Add(core.Black, 2)
		a.ManaPool().Add(core.Colorless, 3)
		if err := g.CastSpellByID(a.PlayerID(), hatred.ID(), []uuid.UUID{elves.ID()}, 5); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()
		g.ApplyContinuousEffects()
		if a.Life() != 15 || elves.CurrentPower(g) != 6 || elves.CurrentToughness(g) != 1 {
			t.Fatalf("after Hatred X=5: life=%d P/T=%d/%d, want life=15 P/T=6/1", a.Life(), elves.CurrentPower(g), elves.CurrentToughness(g))
		}
	})

	t.Run("Goblin Grenadiers targets both a creature and a land", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: true}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		victim := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		land := g.PutOnBattlefield(mage.NewLand("Mountain", mage.WithSubTypes("Mountain")), b.PlayerID())
		gren := g.PutOnBattlefield(grenadiersDef.NewInstance(a.PlayerID()), a.PlayerID())
		gren.RevokeBaseAttr(core.AttrSummonSick)
		g.ApplyContinuousEffects()

		g.GetCombat().AddAttacker(gren.ID(), b.PlayerID())
		g.FireEvent(core.GameEvent{Type: core.EvtBlockersDecl, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()

		if g.FindPermanent(gren.ID()) != nil {
			t.Fatal("Goblin Grenadiers must be sacrificed when paid")
		}
		if g.FindPermanent(victim.ID()) != nil || g.FindPermanent(land.ID()) != nil {
			t.Fatal("Goblin Grenadiers must destroy both targeted creature and targeted land")
		}
	})
}
