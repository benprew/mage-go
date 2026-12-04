package mtgish

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func setRecord(t *testing.T, setDir, name string) *mage.CardDefinition {
	t.Helper()
	path := filepath.Join("..", "..", "..", "cards", setDir, "mtgish.jsonl")
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	sc.Buffer(nil, maxJSONLRecordSize)
	for sc.Scan() {
		var hdr struct {
			Name string `json:"Name"`
		}
		if json.Unmarshal(sc.Bytes(), &hdr) == nil && hdr.Name == name {
			parsed, err := ParseMtgishJSON(sc.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			def, err := Compile(parsed)
			if err != nil {
				t.Fatal(err)
			}
			return def
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("card %q not found in %s", name, path)
	return nil
}

type scriptedPlayer struct {
	*mage.BasePlayer
	acceptMay  bool
	modeChoice int
}

func (p *scriptedPlayer) ChooseMayAbility(string) bool { return p.acceptMay }
func (p *scriptedPlayer) ChooseMode(modes []string, _ string) int {
	if p.modeChoice >= 0 && p.modeChoice < len(modes) {
		return p.modeChoice
	}
	return 0
}

func TestCompiledBuyback(t *testing.T) {
	capsizeDef := setRecord(t, "tempest", "Capsize")

	t.Run("paid returns to hand", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: true}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		capsize := capsizeDef.NewInstance(a.PlayerID())
		a.AddToHand(capsize)
		target := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		a.ManaPool().Add(core.Blue, 2)
		a.ManaPool().Add(core.Colorless, 4)

		if err := g.CastSpellByID(a.PlayerID(), capsize.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()

		if len(a.Hand()) != 1 || a.Hand()[0].ID() != capsize.ID() {
			t.Fatalf("expected Capsize back in hand, hand=%d gy=%d", len(a.Hand()), len(a.Graveyard()))
		}
		if g.FindPermanent(target.ID()) != nil {
			t.Fatal("expected target permanent to be bounced")
		}
	})

	t.Run("declined goes to graveyard", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: false}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		capsize := capsizeDef.NewInstance(a.PlayerID())
		a.AddToHand(capsize)
		target := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		a.ManaPool().Add(core.Blue, 2)
		a.ManaPool().Add(core.Colorless, 4)

		if err := g.CastSpellByID(a.PlayerID(), capsize.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.ResolveStack()

		if len(a.Graveyard()) != 1 || len(a.Hand()) != 0 {
			t.Fatalf("expected Capsize in graveyard when declined, hand=%d gy=%d", len(a.Hand()), len(a.Graveyard()))
		}
	})

	t.Run("fizzled goes to graveyard even if paid", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: true}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		capsize := capsizeDef.NewInstance(a.PlayerID())
		a.AddToHand(capsize)
		target := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
		a.ManaPool().Add(core.Blue, 2)
		a.ManaPool().Add(core.Colorless, 4)

		if err := g.CastSpellByID(a.PlayerID(), capsize.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		g.PutPermanentIntoGraveyard(target)
		g.ResolveStack()

		if len(a.Graveyard()) != 1 || len(a.Hand()) != 0 {
			t.Fatalf("expected fizzled Capsize in graveyard, hand=%d gy=%d", len(a.Hand()), len(a.Graveyard()))
		}
	})
}

func TestCompiledShadowAndCanBlockShadow(t *testing.T) {
	marauderDef := setRecord(t, "tempest", "Dauthi Marauder")
	dryadDef := setRecord(t, "tempest", "Heartwood Dryad")

	a := mage.NewBasePlayer("A")
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	shadowAtk := g.PutOnBattlefield(marauderDef.NewInstance(a.PlayerID()), a.PlayerID())
	plainAtk := g.PutOnBattlefield(mage.NewCreature("Plain", "{1}{G}", 2, 2), a.PlayerID())
	plainBlk := g.PutOnBattlefield(mage.NewCreature("Blocker", "{1}{G}", 2, 2), b.PlayerID())
	shadowBlk := g.PutOnBattlefield(marauderDef.NewInstance(b.PlayerID()), b.PlayerID())
	dryadBlk := g.PutOnBattlefield(dryadDef.NewInstance(b.PlayerID()), b.PlayerID())
	g.ApplyContinuousEffects()

	if mage.CanBlock(plainBlk, shadowAtk, g) {
		t.Fatal("non-shadow creature must not block shadow creature")
	}
	if mage.CanBlock(shadowBlk, plainAtk, g) {
		t.Fatal("shadow creature must not block non-shadow creature")
	}
	if !mage.CanBlock(shadowBlk, shadowAtk, g) {
		t.Fatal("shadow creature must block shadow creature")
	}
	if !mage.CanBlock(dryadBlk, shadowAtk, g) || !mage.CanBlock(dryadBlk, plainAtk, g) {
		t.Fatal("Heartwood Dryad must block both shadow and non-shadow creatures")
	}
}

func TestCompiledFlankingAndStacking(t *testing.T) {
	knightDef := setRecord(t, "mirage", "Cadaverous Knight")
	bannerDef := setRecord(t, "weatherlight", "Jabari's Banner")

	a := mage.NewBasePlayer("A")
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	knight := g.PutOnBattlefield(knightDef.NewInstance(a.PlayerID()), a.PlayerID())
	banner := g.PutOnBattlefield(bannerDef.NewInstance(a.PlayerID()), a.PlayerID())
	blocker := g.PutOnBattlefield(mage.NewCreature("Guard", "{2}{W}", 3, 3), b.PlayerID())
	flankBlocker := g.PutOnBattlefield(knightDef.NewInstance(b.PlayerID()), b.PlayerID())
	knight.RevokeBaseAttr(core.AttrSummonSick)
	g.ApplyContinuousEffects()

	// Grant a second instance of flanking with Jabari's Banner.
	a.ManaPool().Add(core.Colorless, 1)
	if err := g.ActivateAbilityByIndex(a.PlayerID(), banner.ID(), 0, []uuid.UUID{knight.ID()}); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()

	g.FireEvent(core.GameEvent{Type: core.EvtDeclaredBlocker, SourceID: blocker.ID(), TargetID: knight.ID(), PlayerID: b.PlayerID(), Flag: true})
	g.FireEvent(core.GameEvent{Type: core.EvtDeclaredBlocker, SourceID: flankBlocker.ID(), TargetID: knight.ID(), PlayerID: b.PlayerID(), Flag: true})
	g.PutTriggersOnStack()
	if g.StackSize() != 2 {
		t.Fatalf("expected 2 flanking triggers for non-flanking blocker, got %d", g.StackSize())
	}
	g.ResolveStack()

	if blocker.CurrentPower(g) != 1 || blocker.CurrentToughness(g) != 1 {
		t.Fatalf("blocker P/T = %d/%d, want 1/1", blocker.CurrentPower(g), blocker.CurrentToughness(g))
	}
	if flankBlocker.CurrentPower(g) != 2 || flankBlocker.CurrentToughness(g) != 2 {
		t.Fatalf("flanking blocker P/T = %d/%d, want 2/2", flankBlocker.CurrentPower(g), flankBlocker.CurrentToughness(g))
	}
}

func TestCompiledPermanentRuleEffects(t *testing.T) {
	cravenDef := setRecord(t, "portal", "Craven Giant")
	rhinoDef := setRecord(t, "portal", "Charging Rhino")
	djinnDef := setRecord(t, "weatherlight", "Cloud Djinn")
	serpentDef := setRecord(t, "portal", "Deep-Sea Serpent")

	a := mage.NewBasePlayer("A")
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	craven := g.PutOnBattlefield(cravenDef.NewInstance(b.PlayerID()), b.PlayerID())
	rhino := g.PutOnBattlefield(rhinoDef.NewInstance(a.PlayerID()), a.PlayerID())
	djinn := g.PutOnBattlefield(djinnDef.NewInstance(b.PlayerID()), b.PlayerID())
	serpent := g.PutOnBattlefield(serpentDef.NewInstance(a.PlayerID()), a.PlayerID())
	ground := g.PutOnBattlefield(mage.NewCreature("Ground", "{1}{G}", 2, 2), a.PlayerID())
	flyer := g.PutOnBattlefield(mage.NewCreature("Flyer", "{1}{U}", 2, 2, mage.WithKeyword(core.Flying)), a.PlayerID())
	serpent.RevokeBaseAttr(core.AttrSummonSick)
	g.ApplyContinuousEffects()

	if craven.CanDeclareAsBlocker(g) {
		t.Fatal("Craven Giant must not be able to block")
	}
	if !rhino.HasAttr(core.AttrCantBeBlockedByMoreThanOne) {
		t.Fatal("Charging Rhino must have CantBeBlockedByMoreThanOne")
	}
	if mage.CanBlock(djinn, ground, g) || !mage.CanBlock(djinn, flyer, g) {
		t.Fatal("Cloud Djinn must block only creatures with flying")
	}
	if serpent.CanDeclareAsAttacker(g) {
		t.Fatal("Deep-Sea Serpent must not attack without defending Island")
	}
	g.PutOnBattlefield(mage.NewLand("Island", mage.WithSubTypes("Island")), b.PlayerID())
	g.ApplyContinuousEffects()
	if !serpent.CanDeclareAsAttacker(g) {
		t.Fatal("Deep-Sea Serpent must attack when defender controls an Island")
	}
}

func TestCompiledDualManaAndSkipUntap(t *testing.T) {
	wastesDef := setRecord(t, "fifthedition", "Adarkar Wastes")
	lowlandsDef := setRecord(t, "tempest", "Thalakos Lowlands")

	a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), modeChoice: 1}
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	g.SetStep(core.PrecombatMain)
	wastes := g.PutOnBattlefield(wastesDef.NewInstance(a.PlayerID()), a.PlayerID())
	lowlands := g.PutOnBattlefield(lowlandsDef.NewInstance(a.PlayerID()), a.PlayerID())
	lowlands.Tapped = false

	if err := g.ActivateAbilityByIndex(a.PlayerID(), wastes.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	if g.StackSize() != 0 || a.ManaPool().Count(core.Blue) != 1 || a.Life() != 19 {
		t.Fatalf("Adarkar Wastes: stack=%d blue=%d life=%d", g.StackSize(), a.ManaPool().Count(core.Blue), a.Life())
	}

	if err := g.ActivateAbilityByIndex(a.PlayerID(), lowlands.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	if a.ManaPool().Count(core.Blue) != 2 {
		t.Fatalf("Thalakos Lowlands blue=%d, want 2", a.ManaPool().Count(core.Blue))
	}
	g.RunStepWithPriority(core.Untap)
	if !lowlands.Tapped {
		t.Fatal("Thalakos Lowlands should skip its next untap step")
	}
	g.RunStepWithPriority(core.Untap)
	if lowlands.Tapped {
		t.Fatal("Thalakos Lowlands should untap on the following untap step")
	}
}

func TestCompiledCostsAndAdditionalCastCosts(t *testing.T) {
	abjureDef := setRecord(t, "weatherlight", "Abjure")
	behemothDef := setRecord(t, "weatherlight", "Llanowar Behemoth")
	carnophageDef := setRecord(t, "exodus", "Carnophage")

	t.Run("Abjure sacrifices blue permanent as additional cost", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		spell := mage.NewInstant("Target Spell", "{0}", nil)
		b.AddToHand(spell)
		if err := g.CastSpellByID(b.PlayerID(), spell.ID(), nil, 0); err != nil {
			t.Fatal(err)
		}
		abjure := abjureDef.NewInstance(a.PlayerID())
		a.AddToHand(abjure)
		a.ManaPool().Add(core.Blue, 1)
		if err := g.CastSpellByID(a.PlayerID(), abjure.ID(), []uuid.UUID{spell.ID()}, 0); err == nil {
			t.Fatal("Abjure must require a blue permanent to sacrifice")
		}
		bluePerm := g.PutOnBattlefield(mage.NewCreature("Merfolk", "{U}", 1, 1), a.PlayerID())
		if err := g.CastSpellByID(a.PlayerID(), abjure.ID(), []uuid.UUID{spell.ID()}, 0); err != nil {
			t.Fatal(err)
		}
		if g.FindPermanent(bluePerm.ID()) != nil {
			t.Fatal("expected blue permanent to be sacrificed")
		}
		g.ResolveStack()
		if len(b.Graveyard()) != 1 {
			t.Fatal("expected spell to be countered")
		}
	})

	t.Run("Llanowar Behemoth taps summoning-sick self", func(t *testing.T) {
		a := mage.NewBasePlayer("A")
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		behemoth := g.PutOnBattlefield(behemothDef.NewInstance(a.PlayerID()), a.PlayerID())
		if err := g.ActivateAbilityByIndex(a.PlayerID(), behemoth.ID(), 0, nil); err != nil {
			t.Fatalf("CR 302.6: TapAPermanent cost must allow tapping summoning-sick creature: %v", err)
		}
		g.ResolveStack()
		if !behemoth.Tapped || behemoth.CurrentPower(g) != 5 {
			t.Fatalf("behemoth tapped=%v power=%d, want true and 5", behemoth.Tapped, behemoth.CurrentPower(g))
		}
	})

	t.Run("Carnophage upkeep pays life or taps", func(t *testing.T) {
		a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: false}
		b := mage.NewBasePlayer("B")
		g := mage.NewGame(a, b)
		carno := g.PutOnBattlefield(carnophageDef.NewInstance(a.PlayerID()), a.PlayerID())
		g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if !carno.Tapped || a.Life() != 20 {
			t.Fatalf("declining Carnophage upkeep: tapped=%v life=%d", carno.Tapped, a.Life())
		}
	})
}

func TestCompiledHostPermanentAndGrantedActivated(t *testing.T) {
	briarDef := setRecord(t, "weatherlight", "Briar Shield")
	bequeathalDef := setRecord(t, "exodus", "Bequeathal")
	sliverDef := setRecord(t, "stronghold", "Acidic Sliver")

	a := mage.NewBasePlayer("A")
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	hostCard := mage.NewCreature("Grizzly", "{1}{G}", 2, 2)
	hostCard.SetOwner(a.PlayerID())
	host := g.PutOnBattlefield(hostCard, a.PlayerID())
	briar := g.PutOnBattlefield(briarDef.NewInstance(a.PlayerID()), a.PlayerID())
	bequeathal := g.PutOnBattlefield(bequeathalDef.NewInstance(a.PlayerID()), a.PlayerID())
	g.Attach(briar.ID(), host.ID())
	g.Attach(bequeathal.ID(), host.ID())
	a.AddToLibrary(mage.NewLand("Forest"))
	a.AddToLibrary(mage.NewLand("Forest"))

	if err := g.ActivateAbilityByIndex(a.PlayerID(), briar.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if host.CurrentPower(g) != 5 || host.CurrentToughness(g) != 5 {
		t.Fatalf("Briar Shield LKI boost gave %d/%d, want 5/5", host.CurrentPower(g), host.CurrentToughness(g))
	}

	g.DestroyPermanent(host)
	g.PutTriggersOnStack()
	g.ResolveStack()
	if len(a.Hand()) != 2 {
		t.Fatalf("Bequeathal drew %d cards, want 2", len(a.Hand()))
	}

	sliver := g.PutOnBattlefield(sliverDef.NewInstance(a.PlayerID()), a.PlayerID())
	otherSliver := g.PutOnBattlefield(mage.NewCreature("Muscle", "{1}{G}", 1, 1, mage.WithSubTypes("Sliver")), a.PlayerID())
	g.ApplyContinuousEffects()
	a.ManaPool().Add(core.Colorless, 2)
	if err := g.ActivateAbilityByIndex(a.PlayerID(), otherSliver.ID(), 0, []uuid.UUID{b.PlayerID()}); err != nil {
		t.Fatalf("Acidic Sliver must grant activated ability to other Slivers: %v", err)
	}
	g.ResolveStack()
	if b.Life() != 18 || g.FindPermanent(sliver.ID()) == nil || g.FindPermanent(otherSliver.ID()) != nil {
		t.Fatalf("Acidic Sliver resolution failed: life=%d", b.Life())
	}
}

func TestCompiledModalPreventionXAndTriggers(t *testing.T) {
	charmDef := setRecord(t, "mirage", "Chaos Charm")
	bandageDef := setRecord(t, "stronghold", "Bandage")
	blazeDef := setRecord(t, "portal", "Blaze")
	edictDef := setRecord(t, "tempest", "Diabolic Edict")
	specterDef := setRecord(t, "sixthedition", "Abyssal Specter")

	a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), modeChoice: 1}
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	g.SetStep(core.PrecombatMain)

	// Chaos Charm mode 1: deal 1 damage to target creature.
	bear := g.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
	charm := charmDef.NewInstance(a.PlayerID())
	a.AddToHand(charm)
	a.ManaPool().Add(core.Red, 1)
	if err := g.CastSpellByID(a.PlayerID(), charm.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if bear.Damage != 1 {
		t.Fatalf("Chaos Charm mode 1 damage = %d, want 1", bear.Damage)
	}

	// Bandage prevents 1 damage and draws a card.
	a.AddToLibrary(mage.NewLand("Plains"))
	bandage := bandageDef.NewInstance(a.PlayerID())
	a.AddToHand(bandage)
	a.ManaPool().Add(core.White, 1)
	if err := g.CastSpellByID(a.PlayerID(), bandage.ID(), []uuid.UUID{a.PlayerID()}, 0); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	g.DealDamageToPlayer(a, 1, bear.ID())
	if a.Life() != 20 || len(a.Hand()) != 1 {
		t.Fatalf("Bandage: life=%d hand=%d, want 20 and 1", a.Life(), len(a.Hand()))
	}

	// Blaze deals X damage.
	blaze := blazeDef.NewInstance(a.PlayerID())
	a.AddToHand(blaze)
	a.ManaPool().Add(core.Red, 1)
	a.ManaPool().Add(core.Colorless, 4)
	if err := g.CastSpellByID(a.PlayerID(), blaze.ID(), []uuid.UUID{b.PlayerID()}, 4); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if b.Life() != 16 {
		t.Fatalf("Blaze X=4: opponent life=%d, want 16", b.Life())
	}

	// Diabolic Edict makes target player sacrifice a creature.
	edict := edictDef.NewInstance(a.PlayerID())
	a.AddToHand(edict)
	a.ManaPool().Add(core.Black, 1)
	a.ManaPool().Add(core.Colorless, 1)
	if err := g.CastSpellByID(a.PlayerID(), edict.ID(), []uuid.UUID{b.PlayerID()}, 0); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if g.FindPermanent(bear.ID()) != nil {
		t.Fatal("Diabolic Edict must force target player to sacrifice creature")
	}

	// Abyssal Specter triggers on damage to a player and makes that player discard.
	specter := g.PutOnBattlefield(specterDef.NewInstance(a.PlayerID()), a.PlayerID())
	b.AddToHand(mage.NewLand("Swamp"))
	g.DealDamageToPlayer(b, 2, specter.ID())
	g.PutTriggersOnStack()
	g.ResolveStack()
	if len(b.Hand()) != 0 || len(b.Graveyard()) != 2 {
		t.Fatalf("Abyssal Specter: opponent hand=%d gy=%d", len(b.Hand()), len(b.Graveyard()))
	}
}

func TestCompiledCumulativeUpkeepMedallionDelayedAndSearch(t *testing.T) {
	wolvesDef := setRecord(t, "weatherlight", "Arctic Wolves")
	medallionDef := setRecord(t, "tempest", "Emerald Medallion")
	wineDef := setRecord(t, "fifthedition", "Blessed Wine")
	tutorDef := setRecord(t, "mirage", "Enlightened Tutor")
	badRiverDef := setRecord(t, "mirage", "Bad River")

	a := &scriptedPlayer{BasePlayer: mage.NewBasePlayer("A"), acceptMay: true}
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	g.SetStep(core.PrecombatMain)

	// Emerald Medallion reduces green spell cost by {1}.
	g.PutOnBattlefield(medallionDef.NewInstance(a.PlayerID()), a.PlayerID())
	g.ApplyContinuousEffects()
	greenSpell := mage.NewCreature("Elf", "{1}{G}", 2, 2)
	if got := g.ConditionalSpellCostReduction(a.PlayerID(), greenSpell); got != 1 {
		t.Fatalf("Emerald Medallion reduction = %d, want 1", got)
	}

	// Arctic Wolves draws a card on ETB, then cumulative upkeep {2} adds age counters and scales cost.
	a.AddToLibrary(mage.NewLand("Forest"))
	wolves := g.PutOnBattlefield(wolvesDef.NewInstance(a.PlayerID()), a.PlayerID())
	g.PutTriggersOnStack()
	g.ResolveStack()
	if len(a.Hand()) != 1 {
		t.Fatalf("Arctic Wolves ETB draw hand=%d, want 1", len(a.Hand()))
	}
	a.ManaPool().Add(core.Colorless, 2)
	g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
	g.PutTriggersOnStack()
	g.ResolveStack()
	liveWolves := g.FindPermanent(wolves.ID())
	if liveWolves == nil || liveWolves.Counters[core.Age] != 1 {
		t.Fatalf("Arctic Wolves after 1st upkeep: alive=%v age=%d", liveWolves != nil, liveWolves.Counters[core.Age])
	}
	g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
	g.PutTriggersOnStack()
	g.ResolveStack()
	if g.FindPermanent(wolves.ID()) != nil {
		t.Fatal("Arctic Wolves must be sacrificed when cumulative upkeep cannot be paid")
	}

	// Blessed Wine gains 1 life and registers slowtrip draw at next upkeep.
	a.AddToLibrary(mage.NewLand("Plains"))
	wine := wineDef.NewInstance(a.PlayerID())
	a.AddToHand(wine)
	a.ManaPool().Add(core.White, 1)
	a.ManaPool().Add(core.Colorless, 1)
	if err := g.CastSpellByID(a.PlayerID(), wine.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if a.Life() != 21 || len(a.Hand()) != 1 {
		t.Fatalf("Blessed Wine immediate: life=%d hand=%d", a.Life(), len(a.Hand()))
	}
	g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: b.PlayerID()})
	g.PutTriggersOnStack()
	g.ResolveStack()
	if len(a.Hand()) != 2 {
		t.Fatalf("Blessed Wine slowtrip hand=%d, want 2", len(a.Hand()))
	}

	// Enlightened Tutor searches for an artifact/enchantment, shuffles, and puts it on top of library.
	solRing := mage.NewArtifact("Ring", "{1}")
	a.SetLibrary([]*mage.Card{mage.NewLand("Forest"), solRing, mage.NewLand("Forest")})
	tutor := tutorDef.NewInstance(a.PlayerID())
	a.AddToHand(tutor)
	a.ManaPool().Add(core.White, 1)
	if err := g.CastSpellByID(a.PlayerID(), tutor.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if len(a.Library()) == 0 || a.Library()[0].ID() != solRing.ID() {
		t.Fatal("Enlightened Tutor must put chosen artifact on top of library")
	}

	// Bad River enters tapped and fetches an Island or Swamp onto the battlefield.
	island := mage.NewLand("Island", mage.WithSubTypes("Island"))
	a.SetLibrary([]*mage.Card{island})
	river := g.PutOnBattlefield(badRiverDef.NewInstance(a.PlayerID()), a.PlayerID())
	if !river.Tapped {
		t.Fatal("Bad River must enter tapped")
	}
	river.Tapped = false
	if err := g.ActivateAbilityByIndex(a.PlayerID(), river.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if g.FindPermanent(river.ID()) != nil || g.FindPermanentByName("Island", a.PlayerID()) == nil {
		t.Fatal("Bad River must sacrifice itself and fetch Island to battlefield")
	}
}
