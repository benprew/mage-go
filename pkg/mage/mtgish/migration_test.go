package mtgish

import (
	"bufio"
	"os"
	"slices"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/gametest"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai"
)

func migrationCard(t *testing.T, name string) *mage.CardDefinition {
	t.Helper()
	file, err := os.Open("../testdata/mtgish/migration.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		card, err := ParseMtgishJSON(scanner.Bytes())
		if err != nil {
			t.Fatal(err)
		}
		if card.Name == name {
			definition, err := Compile(card)
			if err != nil {
				t.Fatal(err)
			}
			return definition
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	t.Fatalf("missing migration fixture %q", name)
	return nil
}

func TestCompiledLandwalkAndBlocking(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA).PlayerID(), tg.GetPlayer(gametest.PlayerB).PlayerID()
	wraith := tg.PutOnBattlefield(migrationCard(t, "Bog Wraith").NewInstance(a), a)
	livonya := tg.PutOnBattlefield(migrationCard(t, "Livonya Silone").NewInstance(a), a)
	tg.PutOnBattlefield(mage.NewLand("Test Swamp", mage.WithSubTypes("Swamp")), b)
	if !mage.HasLandwalkEvasion(wraith, b, tg.Game) || mage.HasLandwalkEvasion(livonya, b, tg.Game) {
		t.Fatal("landwalk did not test the required land characteristic")
	}
	tg.PutOnBattlefield(mage.NewLand("Legendary Test Land", mage.WithSuperTypes(core.SuperLegendary)), b)
	if !mage.HasLandwalkEvasion(livonya, b, tg.Game) {
		t.Fatal("legendary landwalk did not apply")
	}
	mountainwalker := tg.PutOnBattlefield(mage.NewCreature("Mountainwalker", "{R}", 1, 1, mage.WithKeyword(core.Mountainwalk)), a)
	tg.PutOnBattlefield(mage.NewLand("Test Mountain", mage.WithSubTypes("Mountain")), b)
	if !mage.HasLandwalkEvasion(mountainwalker, b, tg.Game) {
		t.Fatal("fixture lacks mountainwalk evasion")
	}
	tg.PutOnBattlefield(migrationCard(t, "Crevasse").NewInstance(a), a)
	if mage.HasLandwalkEvasion(mountainwalker, b, tg.Game) || !mage.HasLandwalkEvasion(wraith, b, tg.Game) || !mountainwalker.HasKeyword(core.Mountainwalk) {
		t.Fatal("Crevasse did not waive the correct blocking restriction")
	}
}

func TestCompiledProtectionAndRampage(t *testing.T) {
	knight := migrationCard(t, "White Knight").Abilities()[1].(*mage.ProtectionAbility)
	bramble := migrationCard(t, "Grave Bramble").Abilities()[1].(*mage.ProtectionAbility)
	blackZombie := mage.NewCreature("Zombie", "{B}", 2, 2, mage.WithSubTypes("Zombie"))
	whiteZombie := mage.NewCreature("White Zombie", "{W}", 2, 2, mage.WithSubTypes("Zombie"))
	blackBear := mage.NewCreature("Black Bear", "{B}", 2, 2, mage.WithSubTypes("Bear"))
	if !knight.Blocks(blackZombie) || knight.Blocks(whiteZombie) || !bramble.Blocks(whiteZombie) || bramble.Blocks(blackBear) {
		t.Fatal("protection did not match the printed quality")
	}
	if got := migrationCard(t, "Craw Giant").Abilities()[1].Type(); got != core.AbilityTriggered {
		t.Fatalf("rampage ability type = %v", got)
	}
}

func TestCompiledFixedSelfActivations(t *testing.T) {
	tg := gametest.NewTestGame(t)
	player := tg.GetPlayer(gametest.PlayerA)
	owner := player.PlayerID()
	shade := tg.PutOnBattlefield(migrationCard(t, "Frozen Shade").NewInstance(owner), owner)
	if err := tg.ActivateAbilityByIndex(owner, shade.ID(), 0, nil); err == nil || tg.StackSize() != 0 {
		t.Fatal("unpaid activation succeeded")
	}
	player.ManaPool().Add(core.Black, 1)
	if err := tg.ActivateAbilityByIndex(owner, shade.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if shade.CurrentPower(tg.Game) != 1 || shade.CurrentToughness(tg.Game) != 2 {
		t.Fatal("Frozen Shade did not get +1/+1")
	}
	skeleton := tg.PutOnBattlefield(migrationCard(t, "Drudge Skeletons").NewInstance(owner), owner)
	player.ManaPool().Add(core.Black, 1)
	if err := tg.ActivateAbilityByIndex(owner, skeleton.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	tg.DestroyPermanent(skeleton)
	if tg.FindPermanent(skeleton.ID()) == nil || !skeleton.Tapped || tg.HasRegenerationShield(skeleton.ID()) {
		t.Fatal("regeneration did not replace destruction once")
	}
}

func TestCompiledRegenerationRespectsIncarnation(t *testing.T) {
	for _, beforeResolution := range []bool{true, false} {
		tg := gametest.NewTestGame(t)
		player := tg.GetPlayer(gametest.PlayerA)
		owner := player.PlayerID()
		skeleton := tg.PutOnBattlefield(migrationCard(t, "Drudge Skeletons").NewInstance(owner), owner)
		player.ManaPool().Add(core.Black, 1)
		if err := tg.ActivateAbilityByIndex(owner, skeleton.ID(), 0, nil); err != nil {
			t.Fatal(err)
		}
		if !beforeResolution {
			tg.ResolveStack()
		}
		tg.ExilePermanent(skeleton)
		card, ok := tg.RemoveFromExile(skeleton.ID())
		if !ok {
			t.Fatal("source was not exiled")
		}
		tg.PutOnBattlefield(card, owner)
		tg.ResolveStack()
		if tg.HasRegenerationShield(card.ID()) {
			t.Errorf("shield followed a new incarnation with return before resolution = %t", beforeResolution)
		}
	}
}

func TestCompiledTemporaryBoostExpires(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a := tg.GetPlayer(gametest.PlayerA)
	growth := migrationCard(t, "Giant Growth").NewInstance(a.PlayerID())
	a.AddToHand(growth)
	a.ManaPool().Add(core.Green, 1)
	bear := tg.PutOnBattlefield(mage.NewCreature("Test Bear", "{1}{G}", 2, 2), a.PlayerID())
	if err := tg.CastSpellByID(a.PlayerID(), growth.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if bear.CurrentPower(tg.Game) != 5 || bear.CurrentToughness(tg.Game) != 5 {
		t.Fatal("temporary boost did not apply")
	}
	tg.RunStepWithPriority(core.Cleanup)
	if bear.CurrentPower(tg.Game) != 2 || bear.CurrentToughness(tg.Game) != 2 {
		t.Fatal("temporary boost survived cleanup")
	}
}

func TestCompiledDisenchantTypeChange(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	disenchant := migrationCard(t, "Disenchant").NewInstance(a.PlayerID())
	a.AddToHand(disenchant)
	a.ManaPool().Add(core.White, 2)
	target := tg.PutOnBattlefield(mage.NewArtifact("Test Artifact", "{1}"), b.PlayerID())
	if err := tg.CastSpellByID(a.PlayerID(), disenchant.ID(), []uuid.UUID{target.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	target.RevokeBaseAttr(core.AttrIsArtifact)
	target.GrantBaseAttr(core.AttrIsEnchantment)
	if target.HasType(core.TypeArtifact) || !target.HasType(core.TypeEnchantment) {
		t.Fatal("test did not change the target's type")
	}
	tg.ResolveStack()
	if tg.FindPermanent(target.ID()) != nil {
		t.Fatal("Disenchant did not destroy a target that changed to an enchantment")
	}
}

func TestCompiledWrathPreventsRegeneration(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	wrath := migrationCard(t, "Wrath of God").NewInstance(a.PlayerID())
	a.AddToHand(wrath)
	a.ManaPool().Add(core.White, 2)
	a.ManaPool().Add(core.Colorless, 2)
	creature := tg.PutOnBattlefield(mage.NewCreature("Test Creature", "{1}", 2, 2), b.PlayerID())
	tg.AddRegenerationShield(creature.ID())
	if err := tg.CastSpellByID(a.PlayerID(), wrath.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if tg.FindPermanent(creature.ID()) != nil {
		t.Fatal("regeneration replaced destruction from Wrath of God")
	}
}

func TestCompiledRaiseDeadTargetsOwnGraveyard(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	spell := migrationCard(t, "Raise Dead").NewInstance(a.PlayerID())
	a.AddToHand(spell)
	a.ManaPool().Add(core.Black, 1)
	creature := mage.NewCreature("Test Creature", "{1}", 1, 1)
	creature.SetOwner(a.PlayerID())
	a.AddToGraveyard(creature)
	opponentCreature := mage.NewCreature("Opponent Creature", "{1}", 1, 1)
	opponentCreature.SetOwner(b.PlayerID())
	b.AddToGraveyard(opponentCreature)
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), []uuid.UUID{opponentCreature.ID()}, 0); err == nil {
		t.Fatal("Raise Dead accepted a target in the opponent's graveyard")
	}
	if err := tg.CastSpellByID(a.PlayerID(), spell.ID(), []uuid.UUID{creature.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if len(a.Hand()) != 1 || a.Hand()[0] != creature {
		t.Fatal("Raise Dead did not return the creature")
	}
}

type manaChoicePlayer struct {
	*mage.BasePlayer
	choices int
}

func (p *manaChoicePlayer) ChooseManaColor(string) core.Color {
	p.choices++
	return core.Blue
}

func TestCompiledBlackLotusOneManaChoice(t *testing.T) {
	a := &manaChoicePlayer{BasePlayer: mage.NewBasePlayer("A")}
	g := mage.NewGame(a, mage.NewBasePlayer("B"))
	lotus := g.PutOnBattlefield(migrationCard(t, "Black Lotus").NewInstance(a.PlayerID()), a.PlayerID())
	if err := g.ActivateAbilityByIndex(a.PlayerID(), lotus.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	if a.choices != 1 || a.ManaPool().Count(core.Blue) != 3 || g.StackSize() != 0 || g.FindPermanent(lotus.ID()) != nil {
		t.Fatal("Black Lotus did not sacrifice and add three mana of the chosen color immediately")
	}
}

func TestCompiledEntryTriggerChoosesTarget(t *testing.T) {
	tg := gametest.NewTestGame(t)
	owner := tg.GetPlayer(gametest.PlayerA).PlayerID()
	bear := tg.PutOnBattlefield(mage.NewCreature("Test Bear", "{1}{G}", 2, 2), owner)
	tg.ChooseTarget(gametest.PlayerA, bear.Name())
	tg.PutOnBattlefield(migrationCard(t, "Affa Guard Hound").NewInstance(owner), owner)
	tg.PutTriggersOnStack()
	trigger := tg.GetStack().Peek()
	if trigger == nil || len(trigger.Targets) != 1 || trigger.Targets[0] != bear.ID() || bear.CurrentToughness(tg.Game) != 2 {
		t.Fatal("entry trigger did not choose its target before resolution")
	}
	tg.ResolveStack()
	if bear.CurrentPower(tg.Game) != 2 || bear.CurrentToughness(tg.Game) != 5 {
		t.Fatal("entry trigger did not give the chosen creature +0/+3")
	}
}

func TestCompiledBloodArtistSeesSimultaneousDeaths(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	artist := tg.PutOnBattlefield(migrationCard(t, "Blood Artist").NewInstance(a.PlayerID()), a.PlayerID())
	victim := tg.PutOnBattlefield(mage.NewCreature("Victim", "{G}", 1, 1), b.PlayerID())
	tg.ChooseTarget(gametest.PlayerA, b.Name())
	tg.ChooseTarget(gametest.PlayerA, b.Name())
	tg.DestroyPermanents([]*mage.Permanent{artist, victim})
	tg.PutTriggersOnStack()
	if tg.StackSize() != 2 {
		t.Fatalf("got %d triggers for two deaths", tg.StackSize())
	}
	tg.ResolveStack()
	if a.Life() != 22 || b.Life() != 18 {
		t.Fatal("both death triggers must affect their controller and target")
	}
}

type paymentChoicePlayer struct {
	*mage.BasePlayer
	accept bool
	offers int
}

func (p *paymentChoicePlayer) ChooseMayAbility(string) bool {
	p.offers++
	return p.accept
}

func TestCompiledIvoryCupOffersPaymentAtResolution(t *testing.T) {
	for _, tt := range []struct {
		name   string
		accept bool
		mana   int
		offers int
		life   int
	}{
		{"pay", true, 1, 1, 21},
		{"decline", false, 1, 1, 20},
		{"unaffordable", true, 0, 0, 20},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &paymentChoicePlayer{BasePlayer: mage.NewBasePlayer("A"), accept: tt.accept}
			b := mage.NewBasePlayer("B")
			g := mage.NewGame(a, b)
			g.PutOnBattlefield(migrationCard(t, "Ivory Cup").NewInstance(a.PlayerID()), a.PlayerID())
			spell := mage.NewInstant("White Test Spell", "{W}", nil)
			b.AddToHand(spell)
			b.ManaPool().Add(core.White, 1)
			a.ManaPool().Add(core.Colorless, tt.mana)
			if err := g.CastSpellByID(b.PlayerID(), spell.ID(), nil, 0); err != nil {
				t.Fatal(err)
			}
			g.PutTriggersOnStack()
			if g.StackSize() != 2 || a.offers != 0 {
				t.Fatal("payment choice happened before resolution")
			}
			g.ResolveTopOfStack()
			if a.offers != tt.offers || a.Life() != tt.life || a.ManaPool().TotalMana() != tt.mana-(tt.life-20) {
				t.Fatal("payment did not determine the life gain")
			}
		})
	}
}

type upkeepChoicePlayer struct {
	*ai.AIPlayer
	prompt string
}

func (p *upkeepChoicePlayer) ChooseMayAbility(prompt string) bool {
	p.prompt = prompt
	return p.AIPlayer.ChooseMayAbility(prompt)
}

func TestCompiledUpkeepOffersNamedPaymentToAI(t *testing.T) {
	efreet := migrationCard(t, "Junún Efreet")
	for _, tt := range []struct {
		name          string
		flickerSource bool
		prompt        string
	}{
		{"original source", false, "pay {B}{B} to keep Junún Efreet"},
		{"returned source", true, "pay {B}{B} or sacrifice this permanent"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &upkeepChoicePlayer{AIPlayer: ai.NewAIPlayer("A", nil)}
			g := mage.NewGame(a, mage.NewBasePlayer("B"))
			owner := a.PlayerID()
			source := g.PutOnBattlefield(efreet.NewInstance(owner), owner)
			first := g.PutOnBattlefield(mage.NewLand("Swamp", mage.WithManaAbility(core.Black)), owner)
			second := g.PutOnBattlefield(mage.NewLand("Swamp", mage.WithManaAbility(core.Black)), owner)
			g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: owner})
			g.PutTriggersOnStack()
			id := source.ID()
			if tt.flickerSource {
				g.ExilePermanent(source)
				returned, ok := g.RemoveFromExile(id)
				if !ok {
					t.Fatal("source was not exiled")
				}
				g.PutOnBattlefield(returned, owner)
			}
			g.ResolveStack()
			if a.prompt != tt.prompt {
				t.Errorf("upkeep prompt = %q, want %q", a.prompt, tt.prompt)
			}
			wantPaid := !tt.flickerSource
			if g.FindPermanent(id) == nil || g.FindPermanent(first.ID()).Tapped != wantPaid || g.FindPermanent(second.ID()).Tapped != wantPaid {
				t.Fatalf("expected Junún Efreet to survive with payment = %t", wantPaid)
			}
		})
	}
}

func TestCompiledAuraChecksItsHost(t *testing.T) {
	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	owner := a.PlayerID()
	bear := tg.PutOnBattlefield(mage.NewCreature("Test Bear", "{1}{G}", 2, 2), owner)
	artifact := tg.PutOnBattlefield(mage.NewArtifact("Test Artifact", "{1}"), owner)
	aura := migrationCard(t, "Holy Strength").NewInstance(owner)
	a.AddToHand(aura)
	a.ManaPool().Add(core.White, 1)
	if err := tg.CastSpellByID(owner, aura.ID(), []uuid.UUID{artifact.ID()}, 0); err == nil {
		t.Fatal("Holy Strength accepted a noncreature target")
	}
	if err := tg.CastSpellByID(owner, aura.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if bear.CurrentPower(tg.Game) != 3 || bear.CurrentToughness(tg.Game) != 4 {
		t.Fatal("Holy Strength did not affect its host")
	}
	bear.RevokeBaseAttr(core.AttrIsCreature)
	bear.GrantBaseAttr(core.AttrIsArtifact)
	tg.CheckStateBasedActions()
	if tg.FindPermanent(aura.ID()) != nil {
		t.Fatal("Holy Strength stayed attached to a noncreature")
	}
}

func TestCompiledCircleBindsSourceAndRechecksColor(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	circle := tg.PutOnBattlefield(migrationCard(t, "Circle of Protection: Red").NewInstance(a.PlayerID()), a.PlayerID())
	other := tg.PutOnBattlefield(mage.NewCreature("Other Red Creature", "{R}", 2, 2), b.PlayerID())
	a.ManaPool().Add(core.Colorless, 1)
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), circle.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	selected := tg.PutOnBattlefield(mage.NewCreature("Chosen Red Creature", "{R}", 2, 2, mage.WithKeyword(core.Shroud)), b.PlayerID())
	tg.ChooseTarget(gametest.PlayerA, selected.Name())
	tg.ResolveStack()
	tg.DealDamageToPlayer(a, 2, other.ID())
	tg.AssertLife(gametest.PlayerA, 18)
	tg.ChangeObjectColor(selected.ID(), core.Blue)
	tg.DealDamageToPlayer(a, 2, selected.ID())
	tg.AssertLife(gametest.PlayerA, 16)
	tg.ChangeObjectColor(selected.ID(), core.Red)
	tg.DealDamageToPlayer(a, 2, selected.ID())
	tg.AssertLife(gametest.PlayerA, 16)
	tg.DealDamageToPlayer(a, 2, selected.ID())
	tg.AssertLife(gametest.PlayerA, 14)
}

type damageSourceChoicePlayer struct {
	*mage.BasePlayer
	choice  uuid.UUID
	options []uuid.UUID
}

func (p *damageSourceChoicePlayer) ChooseTargets(possible []uuid.UUID, _, _ int, _ *mage.Game) []uuid.UUID {
	p.options = slices.Clone(possible)
	return []uuid.UUID{p.choice}
}

func TestCompiledCircleDistinguishesSourceIncarnations(t *testing.T) {
	circle := migrationCard(t, "Circle of Protection: Red")
	sorcerer := compileFixture(t, "prodigal_sorcerer")
	for _, tt := range []struct {
		name             string
		chooseDeparted   bool
		lifeAfterAbility int
	}{
		{"departed source", true, 20},
		{"returned source", false, 19},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &damageSourceChoicePlayer{BasePlayer: mage.NewBasePlayer("A")}
			b := mage.NewBasePlayer("B")
			g := mage.NewGame(a, b)
			shield := g.PutOnBattlefield(circle.NewInstance(a.PlayerID()), a.PlayerID())
			source := g.PutOnBattlefield(sorcerer.NewInstance(b.PlayerID()), b.PlayerID())
			source.RevokeBaseAttr(core.AttrSummonSick)
			id := source.ID()
			g.ChangeObjectColor(id, core.Red)
			for range 2 {
				if err := g.ActivateAbilityByIndex(b.PlayerID(), id, 0, []uuid.UUID{a.PlayerID()}); err != nil {
					t.Fatal(err)
				}
				g.UntapPermanent(g.FindPermanent(id))
			}
			departed := g.StackObjects()[0].ID
			g.ExilePermanent(g.FindPermanent(id))
			returned, ok := g.RemoveFromExile(id)
			if !ok {
				t.Fatal("source was not exiled")
			}
			g.PutOnBattlefield(returned, b.PlayerID())
			g.ChangeObjectColor(id, core.Red)
			a.choice = id
			if tt.chooseDeparted {
				a.choice = departed
			}
			a.ManaPool().Add(core.Colorless, 1)
			if err := g.ActivateAbilityByIndex(a.PlayerID(), shield.ID(), 0, nil); err != nil {
				t.Fatal(err)
			}
			g.ResolveTopOfStack()
			if want := []uuid.UUID{id, departed}; !slices.Equal(a.options, want) {
				t.Errorf("source choices = %v, want one per incarnation %v", a.options, want)
			}
			g.ResolveTopOfStack()
			if got := a.Life(); got != tt.lifeAfterAbility {
				t.Errorf("life after first departed-source ability = %d, want %d", got, tt.lifeAfterAbility)
			}
			g.ResolveTopOfStack()
			g.DealDamageToPlayer(a, 1, id)
			if got := a.Life(); got != 18 {
				t.Errorf("life after both abilities and returned-source damage = %d, want 18", got)
			}
		})
	}
}

func TestCompiledCircleOffersPhasedSourceReferencedByStack(t *testing.T) {
	a := &damageSourceChoicePlayer{BasePlayer: mage.NewBasePlayer("A")}
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	shield := g.PutOnBattlefield(migrationCard(t, "Circle of Protection: Red").NewInstance(a.PlayerID()), a.PlayerID())
	sorcerer := g.PutOnBattlefield(compileFixture(t, "prodigal_sorcerer").NewInstance(b.PlayerID()), b.PlayerID())
	sorcerer.RevokeBaseAttr(core.AttrSummonSick)
	source := g.PutOnBattlefield(mage.NewCreature("Blue Creature", "{U}", 2, 2), b.PlayerID())
	unreferenced := g.PutOnBattlefield(mage.NewCreature("Red Creature", "{R}", 2, 2), b.PlayerID())
	id := source.ID()
	g.ChangeObjectColor(id, core.Red)
	if err := g.ActivateAbilityByIndex(b.PlayerID(), sorcerer.ID(), 0, []uuid.UUID{id}); err != nil {
		t.Fatal(err)
	}
	phased := g.PhaseOut(id)
	g.PhaseOut(unreferenced.ID())
	a.choice = id
	a.ManaPool().Add(core.Colorless, 1)
	if err := g.ActivateAbilityByIndex(a.PlayerID(), shield.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	g.ResolveTopOfStack()
	if want := []uuid.UUID{id}; !slices.Equal(a.options, want) {
		t.Errorf("source choices = %v, want referenced phased source %v", a.options, want)
	}
	g.PhaseIn(phased)
	g.DealDamageToPlayer(a, 1, id)
	if a.Life() != 20 {
		t.Fatal("shield did not prevent damage from the chosen source when it phased in")
	}
}

func TestCompiledCirclePreventsDamageFromSourceSacrificedForActivation(t *testing.T) {
	a := &damageSourceChoicePlayer{BasePlayer: mage.NewBasePlayer("A")}
	b := mage.NewBasePlayer("B")
	g := mage.NewGame(a, b)
	shield := g.PutOnBattlefield(migrationCard(t, "Circle of Protection: Red").NewInstance(a.PlayerID()), a.PlayerID())
	source := g.PutOnBattlefield(mage.NewCreature("Red Creature", "{R}", 1, 1,
		mage.WithActivatedAbility(mage.DealDamageToPlayers(mage.Fixed(1), mage.SelectEachOpponent()), mage.SacrificeSourceCost()),
	), b.PlayerID())
	id := source.ID()
	if err := g.ActivateAbilityByIndex(b.PlayerID(), id, 0, nil); err != nil {
		t.Fatal(err)
	}
	a.choice = id
	a.ManaPool().Add(core.Colorless, 1)
	if err := g.ActivateAbilityByIndex(a.PlayerID(), shield.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if a.Life() != 20 || g.FindPermanent(id) != nil {
		t.Fatal("shield did not prevent damage from the sacrificed source")
	}
}

func TestCompiledCircleFollowsPermanentSpell(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a := tg.GetPlayer(gametest.PlayerA)
	tg.SetStep(core.PrecombatMain)
	circle := tg.PutOnBattlefield(migrationCard(t, "Circle of Protection: Red").NewInstance(a.PlayerID()), a.PlayerID())
	source := mage.NewCreature("Red Test Spell", "{R}", 2, 2)
	source.SetOwner(a.PlayerID())
	a.AddToHand(source)
	a.ManaPool().Add(core.Red, 1)
	a.ManaPool().Add(core.Colorless, 1)
	if err := tg.CastSpellByID(a.PlayerID(), source.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), circle.ID(), 0, nil); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	permanent := tg.FindPermanent(source.ID())
	if permanent == nil {
		t.Fatal("source spell did not become a permanent")
	}
	clone := tg.Clone()
	clonedPlayer := clone.GetPlayer(a.PlayerID())
	clone.DealDamageToPlayer(clonedPlayer, 2, source.ID())
	if clonedPlayer.Life() != 20 {
		t.Fatal("shield did not follow the spell to the battlefield")
	}
	tg.ExilePermanent(permanent)
	returned, ok := tg.RemoveFromExile(source.ID())
	if !ok {
		t.Fatal("source was not exiled")
	}
	tg.PutOnBattlefield(returned, a.PlayerID())
	tg.DealDamageToPlayer(a, 2, source.ID())
	tg.AssertLife(gametest.PlayerA, 18)
}

func TestCompiledMultiEffectTemporaryAndStaticLayers(t *testing.T) {
	pumpCard, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Mighty Leap Test","Typeline":{"Cardtypes":["Instant"]},"ManaCost":[{"_ManaSymbol":"ManaCostW"}],"Rules":[{"_Rule":"SpellActions","args":{"_Actions":"Targeted","args":[[{"_Target":"TargetPermanent","args":{"_Permanents":"IsCardtype","args":"Creature"}}],{"_Actions":"ActionList","args":[{"_Action":"CreatePermanentLayerEffectUntil","args":[{"_Permanent":"Ref_TargetPermanent"},[{"_LayerEffect":"AdjustPT","args":[2,2]},{"_LayerEffect":"AddAbility","args":[{"_Rule":"Flying"},{"_Rule":"FirstStrike"}]}],{"_Expiration":"UntilEndOfTurn"}]}]}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	pumpDef, err := Compile(pumpCard)
	if err != nil {
		t.Fatal(err)
	}
	auraCard, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Dual Keyword Aura","Typeline":{"Cardtypes":["Enchantment"],"Subtypes":["Aura"]},"ManaCost":[{"_ManaSymbol":"ManaCostW"}],"Rules":[{"_Rule":"EnchantPermanent","args":{"_Permanents":"IsCardtype","args":"Creature"}},{"_Rule":"PermanentLayerEffect","args":[{"_Permanent":"HostPermanent"},[{"_StaticLayerEffect":"AddAbility","args":[{"_Rule":"Vigilance"},{"_Rule":"Lifelink"}]}]]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	auraDef, err := Compile(auraCard)
	if err != nil {
		t.Fatal(err)
	}

	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	bear := tg.PutOnBattlefield(mage.NewCreature("Test Bear", "{1}{G}", 2, 2), a.PlayerID())
	pump := pumpDef.NewInstance(a.PlayerID())
	aura := auraDef.NewInstance(a.PlayerID())
	a.AddToHand(pump)
	a.AddToHand(aura)
	a.ManaPool().Add(core.White, 2)
	if err := tg.CastSpellByID(a.PlayerID(), aura.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	if err := tg.CastSpellByID(a.PlayerID(), pump.ID(), []uuid.UUID{bear.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if bear.CurrentPower(tg.Game) != 4 || bear.CurrentToughness(tg.Game) != 4 ||
		!bear.HasKeyword(core.Flying) || !bear.HasKeyword(core.FirstStrike) ||
		!bear.HasKeyword(core.Vigilance) || !bear.HasKeyword(core.Lifelink) {
		t.Fatal("compiled multi-effect layer abilities did not apply all adjustments and keywords")
	}
	tg.RunStepWithPriority(core.Cleanup)
	if bear.CurrentPower(tg.Game) != 2 || bear.HasKeyword(core.Flying) || bear.HasKeyword(core.FirstStrike) ||
		!bear.HasKeyword(core.Vigilance) || !bear.HasKeyword(core.Lifelink) {
		t.Fatal("temporary and static layer effects did not expire independently")
	}
}

func TestCompiledGeneralizedOwnGraveyardTargets(t *testing.T) {
	regrowthCard, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Regrowth Test","Typeline":{"Cardtypes":["Sorcery"]},"ManaCost":[{"_ManaSymbol":"ManaCostG"}],"Rules":[{"_Rule":"SpellActions","args":{"_Actions":"Targeted","args":[[{"_Target":"TargetGraveyardCard","args":{"_CardsInGraveyards":"InAPlayersGraveyard","args":{"_Players":"SinglePlayer","args":{"_Player":"You"}}}}],{"_Actions":"ActionList","args":[{"_Action":"PutGraveyardCardIntoHand","args":{"_CardInGraveyards":"Ref_TargetGraveyardCard"}}]}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	regrowthDef, err := Compile(regrowthCard)
	if err != nil {
		t.Fatal(err)
	}
	multiCard, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Red Creature Return","Typeline":{"Cardtypes":["Sorcery"]},"ManaCost":[{"_ManaSymbol":"ManaCostB"}],"Rules":[{"_Rule":"SpellActions","args":{"_Actions":"Targeted","args":[[{"_Target":"TargetGraveyardCard","args":{"_CardsInGraveyards":"And","args":[{"_CardsInGraveyards":"InAPlayersGraveyard","args":{"_Players":"SinglePlayer","args":{"_Player":"You"}}},{"_CardsInGraveyards":"IsColor","args":{"_Color":"Red"}},{"_CardsInGraveyards":"IsCardtype","args":"Creature"}]}}],{"_Actions":"ActionList","args":[{"_Action":"PutGraveyardCardIntoHand","args":{"_CardInGraveyards":"Ref_TargetGraveyardCard"}}]}]}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	multiDef, err := Compile(multiCard)
	if err != nil {
		t.Fatal(err)
	}

	tg := gametest.NewTestGame(t)
	tg.SetStep(core.PrecombatMain)
	a := tg.GetPlayer(gametest.PlayerA)
	artifact := mage.NewArtifact("Test Artifact", "{1}")
	artifact.SetOwner(a.PlayerID())
	blueCreature := mage.NewCreature("Blue Creature", "{U}", 1, 1)
	blueCreature.SetOwner(a.PlayerID())
	redCreature := mage.NewCreature("Red Creature", "{R}", 1, 1)
	redCreature.SetOwner(a.PlayerID())
	a.AddToGraveyard(artifact)
	a.AddToGraveyard(blueCreature)
	a.AddToGraveyard(redCreature)

	regrowth := regrowthDef.NewInstance(a.PlayerID())
	multi := multiDef.NewInstance(a.PlayerID())
	a.AddToHand(regrowth)
	a.AddToHand(multi)
	a.ManaPool().Add(core.Green, 1)
	a.ManaPool().Add(core.Black, 1)

	if err := tg.CastSpellByID(a.PlayerID(), regrowth.ID(), []uuid.UUID{artifact.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if !slices.Contains(a.Hand(), artifact) {
		t.Fatal("unfiltered own-graveyard target did not return artifact")
	}
	if err := tg.CastSpellByID(a.PlayerID(), multi.ID(), []uuid.UUID{blueCreature.ID()}, 0); err == nil {
		t.Fatal("multi-predicate graveyard target accepted wrong color")
	}
	if err := tg.CastSpellByID(a.PlayerID(), multi.ID(), []uuid.UUID{redCreature.ID()}, 0); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if !slices.Contains(a.Hand(), redCreature) {
		t.Fatal("multi-predicate graveyard target did not return red creature")
	}
}

func TestCompiledOtherCreatureEntryTrigger(t *testing.T) {
	wardenCard, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Warden Test","Typeline":{"Cardtypes":["Creature"],"Subtypes":["Human","Cleric"]},"ManaCost":[{"_ManaSymbol":"ManaCostW"}],"CardPT":{"Power":1,"Toughness":1},"Rules":[{"_Rule":"TriggerA","args":[{"_Trigger":"WhenAPermanentEntersTheBattlefield","args":{"_Permanents":"And","args":[{"_Permanents":"Other","args":{"_Permanent":"ThisPermanent"}},{"_Permanents":"IsCardtype","args":"Creature"}]}},{"_Actions":"ActionList","args":[{"_Action":"GainLife","args":{"_GameNumber":"Integer","args":1}}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	wardenDef, err := Compile(wardenCard)
	if err != nil {
		t.Fatal(err)
	}
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	tg.PutOnBattlefield(wardenDef.NewInstance(a.PlayerID()), a.PlayerID())
	tg.PutTriggersOnStack()
	if tg.StackSize() != 0 {
		t.Fatal("other-creature ETB trigger fired on self")
	}
	tg.PutOnBattlefield(mage.NewCreature("Bear", "{1}{G}", 2, 2), b.PlayerID())
	tg.PutTriggersOnStack()
	tg.ResolveStack()
	if a.Life() != 21 {
		t.Fatalf("life = %d, want 21", a.Life())
	}
}

func TestCompiledTwoBranchOptionalPayment(t *testing.T) {
	card, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Two Branch Payment","Typeline":{"Cardtypes":["Artifact"]},"ManaCost":[{"_ManaSymbol":"ManaCostGeneric","args":1}],"Rules":[{"_Rule":"TriggerA","args":[{"_Trigger":"AtTheBeginningOfAPlayersUpkeep","args":{"_Players":"SinglePlayer","args":{"_Player":"You"}}},{"_Actions":"ActionList","args":[{"_Action":"MayCost","args":{"_Cost":"PayMana","args":[{"_ManaSymbol":"ManaCostGeneric","args":1}]}},{"_Action":"If","args":[{"_Condition":"CostWasPaid"},[{"_Action":"GainLife","args":{"_GameNumber":"Integer","args":2}}]]},{"_Action":"Unless","args":[{"_Condition":"CostWasPaid"},[{"_Action":"LoseLife","args":{"_GameNumber":"Integer","args":3}}]]}]}]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	def, err := Compile(card)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name   string
		accept bool
		life   int
	}{
		{"paid", true, 22},
		{"unpaid", false, 17},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &paymentChoicePlayer{BasePlayer: mage.NewBasePlayer("A"), accept: tt.accept}
			b := mage.NewBasePlayer("B")
			g := mage.NewGame(a, b)
			g.PutOnBattlefield(def.NewInstance(a.PlayerID()), a.PlayerID())
			a.ManaPool().Add(core.Colorless, 1)
			g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
			g.PutTriggersOnStack()
			g.ResolveStack()
			if a.Life() != tt.life {
				t.Fatalf("life = %d, want %d", a.Life(), tt.life)
			}
		})
	}
}

func TestOracleSubtypeMapping(t *testing.T) {
	card, err := ParseMtgishJSON([]byte(`{"_OracleCard":"Card","Name":"Tron Land","Typeline":{"Cardtypes":["Land"],"Subtypes":["Urzas","PowerPlant"]}}`))
	if err != nil {
		t.Fatal(err)
	}
	def, err := Compile(card)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Urza's", "Power-Plant"}; !slices.Equal(def.SubTypes(), want) {
		t.Fatalf("subtypes = %v, want %v", def.SubTypes(), want)
	}
}
