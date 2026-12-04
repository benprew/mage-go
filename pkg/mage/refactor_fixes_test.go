package mage

import (
	"reflect"
	"testing"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

func TestGameRulesCloneCoversAllFields(t *testing.T) {
	pA := uuid.New()
	src := uuid.New()
	rules := NewGameRules()
	rules.ManaConversion[Red] = White
	rules.SpellCostIncreases[Blue] = 1
	rules.SpellCostReductions[Green] = 2
	rules.SpellTypeCostReductions[TypeCreature] = 1
	rules.LandUntapMax = 1
	rules.ArtifactUntapMax = 2
	rules.CreatureUntapMax = 3
	rules.UnlimitedLandPlays = true
	rules.SetSanctuaryActive(pA)
	rules.SetLichActive(pA, src)
	rules.SetChannelActive(pA)
	rules.SetMaxHandSize(pA, 5)
	rules.AddExpansionCastBlock("ARN")
	rules.NullifyLandwalk(Islandwalk)
	rules.ActivationCostReductions[src] = 1
	rules.AddEntersTappedRule(func(*Permanent) bool { return true })
	rules.untapRestrictions = append(rules.untapRestrictions, untapRestriction{filter: IsLand, ability: AbilityContext{SourceID: src, Controller: pA}})
	rules.AddSpellCostReducer(SpellCostReducer{SourceID: src, Amount: FixedAmount(1)})
	rules.AddSpellCostIncreaser(SpellCostReducer{SourceID: src, Amount: FixedAmount(1)})
	rules.AddUncounterableFilter(src, func(*Game, *StackObject) bool { return true })
	rules.AddFlashGrant(src, pA, IsCreature)
	rules.AddCantCastSpells(pA)
	rules.AddRevealedTopCard(pA)
	rules.AddPlayLandsFromZone(pA, ZoneLibrary)
	rules.AddAdditionalLandPlay(pA, 1)
	rules.SetCantPlayLands(true)
	rules.SetLandsCantEnter(true)
	rules.SetDeepWaterActive(pA)

	origVal := reflect.ValueOf(rules).Elem()
	for i := range origVal.NumField() {
		f := origVal.Field(i)
		if f.IsZero() {
			t.Fatalf("test setup did not populate GameRules.%s", origVal.Type().Field(i).Name)
		}
	}

	cloned := rules.Clone()
	clonedVal := reflect.ValueOf(cloned).Elem()
	for i := range clonedVal.NumField() {
		name := clonedVal.Type().Field(i).Name
		if clonedVal.Field(i).IsZero() {
			t.Errorf("GameRules.Clone() did not copy field %s", name)
		}
	}
}

func TestEffectManagerCloneCopiesCombatRestrictions(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)
	atk := uuid.New()
	blk := uuid.New()

	g.effects.PreventBlockPair(blk, atk)
	g.effects.AddCantBeBlockedExceptBy(atk, IsCreature)
	g.effects.AddCanBlockOnly(blk, IsCreature)
	g.effects.AddMinBlockers(atk, 2)
	g.effects.AddAttackCost(atk, ManaCostOf("{2}"))

	cloned := g.Clone()
	if !cloned.effects.IsBlockPrevented(blk, atk) {
		t.Error("clone lost blockPairRestrictions")
	}
	if len(cloned.effects.cantBeBlockedExceptByRules[atk]) != 1 {
		t.Error("clone lost cantBeBlockedExceptByRules")
	}
	if len(cloned.effects.canBlockOnlyRules[blk]) != 1 {
		t.Error("clone lost canBlockOnlyRules")
	}
	if cloned.effects.MinBlockers(atk) != 2 {
		t.Error("clone lost minBlockers")
	}
	if len(cloned.effects.AttackCosts(atk)) != 1 {
		t.Error("clone lost attackCosts")
	}
}

func TestPlayerGainLifeFiresEventWithModifiedAmountAndLifelink(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	doubler := NewCreature("Doubler", "{3}{W}", 1, 5, WithLifeGainReplacement(DoubleLifeGainForController))
	doubler.SetOwner(pA.PlayerID())
	g.PutOnBattlefield(doubler, pA.PlayerID())
	g.ApplyContinuousEffects()

	// Verify static replacement survives cloning without losing modifier state.
	cloned := g.Clone()
	if got := cloned.ApplyLifeGainModifiers(pA.PlayerID(), 3); got != 6 {
		t.Fatalf("cloned ApplyLifeGainModifiers = %d, want 6", got)
	}

	lifelinker := NewCreature("Lifelinker", "{1}{W}", 2, 2, WithKeyword(Lifelink))
	lifelinker.SetOwner(pA.PlayerID())
	lifelinkerPerm := g.PutOnBattlefield(lifelinker, pA.PlayerID())

	g.DealDamageToPlayer(pB, 2, lifelinkerPerm.ID())
	if got := pA.Life(); got != 24 {
		t.Errorf("Alice life after lifelink + doubler = %d, want 24", got)
	}
	if got := g.PlayerLifeGainedThisTurn(pA.PlayerID()); got != 4 {
		t.Errorf("PlayerLifeGainedThisTurn = %d, want 4", got)
	}
}

func TestCombatDamageToCreatureSetsEventFlag(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	var sawCombatFlag bool
	watcher := NewEnchantment("Watcher", "{1}", WithAbility(
		NewTriggered(EvtDamageDealt, false, FuncEffect("record", EffectProperties{}, func(_ *Game, _, _ uuid.UUID, _ []uuid.UUID) error {
			sawCombatFlag = true
			return nil
		})).SetConditionData(EventIsCombatDamage{}),
	))
	watcher.SetOwner(pA.PlayerID())
	g.PutOnBattlefield(watcher, pA.PlayerID())

	attacker := NewCreature("Attacker", "{G}", 2, 2)
	attacker.SetOwner(pA.PlayerID())
	atkPerm := g.PutOnBattlefield(attacker, pA.PlayerID())

	blocker := NewCreature("Blocker", "{G}", 2, 2)
	blocker.SetOwner(pB.PlayerID())
	blkPerm := g.PutOnBattlefield(blocker, pB.PlayerID())

	g.damage.SetResolvingCombatDamage(true)
	g.DealDamageToPermanent(blkPerm, 2, atkPerm.ID())
	g.damage.SetResolvingCombatDamage(false)
	g.PutTriggersOnStack()
	g.ResolveStack()

	if !sawCombatFlag {
		t.Error("expected EvtDamageDealt.Flag to be true for combat damage to a creature")
	}
}

func TestWhileInZoneTriggerFunctionsOnlyInSpecifiedZone(t *testing.T) {
	trig := WhileInZoneTrigger(ZoneGraveyard, EvtEndStep, GainLife(1), false)
	if trig.FunctionsInZone(ZoneBattlefield) {
		t.Error("WhileInZoneTrigger(ZoneGraveyard) must not function on the battlefield")
	}
	if !trig.FunctionsInZone(ZoneGraveyard) {
		t.Error("WhileInZoneTrigger(ZoneGraveyard) must function in the graveyard")
	}
	if got := trig.TriggerSourceZone(); got != ZoneGraveyard {
		t.Errorf("TriggerSourceZone() = %v, want ZoneGraveyard", got)
	}

	gyEnd := BeginningOfYourEndStepFromGraveyard(GainLife(1), false)
	if gyEnd.FunctionsInZone(ZoneBattlefield) {
		t.Error("BeginningOfYourEndStepFromGraveyard must not function on the battlefield")
	}
	if !gyEnd.FunctionsInZone(ZoneGraveyard) {
		t.Error("BeginningOfYourEndStepFromGraveyard must function in the graveyard")
	}
}

func TestPhasedOutPermanentExcludedByCanBeTargetedBy(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	bear := NewCreature("Bear", "{1}{G}", 2, 2)
	bear.SetOwner(pA.PlayerID())
	perm := g.PutOnBattlefield(bear, pA.PlayerID())
	source := NewInstant("Bolt", "{R}")
	source.SetOwner(pA.PlayerID())

	g.PhaseOut(perm.ID())

	for _, target := range []Target{
		&DamageAnyTarget{min: 1, max: 1},
		TargetControlledCreature(),
		TargetControlledPermanent(),
		TargetCreature(),
		TargetPermanent(),
	} {
		candidates := PossibleTargets(target, pA.PlayerID(), source, g, TargetingContext{})
		for _, id := range candidates {
			if id == perm.ID() {
				t.Errorf("target %T included phased-out permanent", target)
			}
		}
	}
}

func TestTargetDamageSourceExcludesSelfOnStack(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	spell := NewInstant("Prevent", "{W}")
	spell.SetOwner(pA.PlayerID())
	obj := &StackObject{ID: uuid.New(), SourceID: spell.ID(), Card: spell, Controller: pA.PlayerID()}
	g.PushStack(obj)

	candidates := PossibleTargets(TargetDamageSource(), pA.PlayerID(), spell, g, TargetingContext{StackObjectID: obj.ID})
	for _, id := range candidates {
		if id == spell.ID() || id == obj.ID {
			t.Error("TargetDamageSource must exclude the resolving spell itself")
		}
	}
}

func TestIsLegendaryRespectsFaceDownAndNonBattlefieldCards(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	legend := NewCreature("Legend", "{2}{W}", 2, 2, WithSuperTypes(SuperLegendary))
	legend.SetOwner(pA.PlayerID())
	if !IsLegendary.Match(legend, g) {
		t.Error("IsLegendary must match legendary card objects")
	}

	perm := g.PutOnBattlefield(legend, pA.PlayerID())
	if !IsLegendary.Match(perm, g) {
		t.Error("IsLegendary must match face-up legendary permanent")
	}
	perm.FaceDown = true
	if IsLegendary.Match(perm, g) {
		t.Error("IsLegendary must not match face-down permanent")
	}
}

func TestContinuousEffectsPhasingAndSourceDepartureLifecycle(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	anthem := NewEnchantment("Anthem", "{1}{W}", WithStaticAbility(BoostControlledCreatures(1, 1, IsCreature)))
	anthem.SetOwner(pA.PlayerID())
	anthemPerm := g.PutOnBattlefield(anthem, pA.PlayerID())

	bear := NewCreature("Bear", "{1}{G}", 2, 2)
	bear.SetOwner(pA.PlayerID())
	bearPerm := g.PutOnBattlefield(bear, pA.PlayerID())
	g.ApplyContinuousEffects()

	if got := bearPerm.CurrentPower(g); got != 3 {
		t.Fatalf("power with anthem = %d, want 3", got)
	}

	g.PhaseOut(anthemPerm.ID())
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 2 {
		t.Fatalf("power while anthem phased out = %d, want 2", got)
	}

	g.PhaseIn([]uuid.UUID{anthemPerm.ID()})
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 3 {
		t.Fatalf("power after anthem phased back in = %d, want 3", got)
	}

	// EndOfTurn effect from a permanent persists after the source leaves play (CR 611.2a).
	booster := NewCreature("Booster", "{G}", 1, 1)
	booster.SetOwner(pA.PlayerID())
	boosterPerm := g.PutOnBattlefield(booster, pA.PlayerID())
	g.AddContinuousEffect(TemporaryBoost(bearPerm.ID(), 2, 2), boosterPerm.ID())
	g.PutPermanentIntoGraveyard(boosterPerm)
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 5 {
		t.Fatalf("EndOfTurn boost lost after source left play: power = %d, want 5", got)
	}

	// UntilYourNextTurn persists after source leaves and expires on controller's next upkeep.
	g.AddContinuousEffect(TargetEffect(LayerPT, UntilYourNextTurn, bearPerm.ID(), func(_ *Game, target *Permanent) error {
		target.BoostPT(1, 0)
		return nil
	}), anthemPerm.ID())
	g.PutPermanentIntoGraveyard(anthemPerm)
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 5 {
		t.Fatalf("UntilYourNextTurn lost when source left: power = %d, want 5 (2 base + 2 EOT + 1 UYNT)", got)
	}
	g.effects.RemoveUntilYourNextTurn(g, pB.PlayerID())
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 5 {
		t.Fatalf("UntilYourNextTurn expired on opponent upkeep: power = %d, want 5", got)
	}
	g.effects.RemoveUntilYourNextTurn(g, pA.PlayerID())
	g.ApplyContinuousEffects()
	if got := bearPerm.CurrentPower(g); got != 4 {
		t.Fatalf("UntilYourNextTurn did not expire on controller upkeep: power = %d, want 4", got)
	}
}

func TestPreventBlockByPowerLessThanSourceAndAmountByTotalPower(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	champ := NewCreature("Champion", "{1}{G}{G}", 1, 1, WithStaticAbility(PreventBlockByPowerLessThanSource(IsCreature)))
	champ.SetOwner(pA.PlayerID())
	champPerm := g.PutOnBattlefield(champ, pA.PlayerID())

	blocker := NewCreature("Blocker", "{1}{G}", 2, 2)
	blocker.SetOwner(pB.PlayerID())
	blockerPerm := g.PutOnBattlefield(blocker, pB.PlayerID())

	g.AddContinuousEffect(TemporaryBoost(champPerm.ID(), 3, 3), champPerm.ID())
	g.ApplyContinuousEffects()

	if CanBlock(blockerPerm, champPerm, g) {
		t.Error("2/2 blocker must not block 4/4 Champion after Layer 7 boost")
	}

	totalPower := AmountByTotalPower(IsCreature)(g, pA.PlayerID(), nil, uuid.Nil())
	if totalPower != 4 {
		t.Errorf("AmountByTotalPower = %d, want 4 (current power, not printed 1)", totalPower)
	}
}

func TestMulticolorSpellCostAdjustmentSumsColors(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	g.effects.Rules.SpellCostReductions[Blue] = 1
	g.effects.Rules.SpellCostReductions[Red] = 1

	card := NewSorcery("Izzet Spell", "{3}{U}{R}")
	card.SetOwner(pA.PlayerID())

	adj := g.spellGenericCostAdjustment(pA.PlayerID(), card, nil, false)
	if adj != -2 {
		t.Errorf("multicolor spellGenericCostAdjustment = %d, want -2", adj)
	}
}

func TestLegalityQueriesEnforcePlaneswalkerPhasingAndRestrictions(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)
	g.SetStep(DeclareAttackers)

	pw := NewPlaneswalker("Jace", "{2}{U}{U}", 3)
	pw.SetOwner(pA.PlayerID())
	pA.AddToHand(pw)
	if got := g.GetCastableSpells(pA.PlayerID()); len(got) != 0 {
		t.Errorf("GetCastableSpells allowed Planeswalker outside main phase: %d", len(got))
	}

	g.SetStep(PrecombatMain)
	g.effects.Rules.AddCantCastSpells(pA.PlayerID())
	if got := g.GetCastableSpells(pA.PlayerID()); len(got) != 0 {
		t.Errorf("GetCastableSpells ignored PlayerCantCastSpells: %d", len(got))
	}

	forest := NewLand("Forest")
	forest.SetOwner(pA.PlayerID())
	pA.AddToHand(forest)
	g.effects.Rules.SetCantPlayLands(true)
	if got := g.GetPlayableLands(pA.PlayerID()); len(got) != 0 {
		t.Errorf("GetPlayableLands ignored CantPlayLands: %d", len(got))
	}

	activatable := NewCreature("Activatable", "{G}", 1, 1, WithActivatedAbility(GainLife(1), GenericCost(0)))
	activatable.SetOwner(pA.PlayerID())
	perm := g.PutOnBattlefield(activatable, pA.PlayerID())
	g.PhaseOut(perm.ID())
	if got := g.GetActivatableAbilities(pA.PlayerID()); len(got) != 0 {
		t.Errorf("GetActivatableAbilities included phased-out permanent: %d", len(got))
	}
}

func TestApplyToRandomPreservesContextAndDynamicPreventText(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	bear := NewCreature("Bear", "{1}{G}", 2, 2)
	bear.SetOwner(pA.PlayerID())
	g.PutOnBattlefield(bear, pA.PlayerID())

	var sawVar int
	eff := ApplyToRandomPermanent(FuncEffect("read var", EffectProperties{}, func(_ *Game, _, _ uuid.UUID, _ []uuid.UUID) error {
		return nil
	}), IsCreature)
	_ = eff

	reader := &testVarReaderEffect{onApply: func(ctx *EffectContext) {
		sawVar = ctx.GetInt("marker")
	}}
	ctx := NewEffectContext(g, uuid.New(), pA.PlayerID(), nil)
	ctx.SetInt("marker", 42)
	if err := ApplyToRandomPermanent(reader, IsCreature).Apply(ctx); err != nil {
		t.Fatalf("ApplyToRandomPermanent error: %v", err)
	}
	if sawVar != 42 {
		t.Errorf("ApplyToRandomPermanent wiped ctx.Vars: got %d, want 42", sawVar)
	}

	if text := PreventDamageToTarget(VarInt("x")).Text(); text == "" {
		t.Error("PreventDamageEffect.Text() returned empty string for dynamic ValueSource")
	}

	comp := CompositeEffects("regen and destroy", RegenerateSource(), DestroyTarget())
	props := comp.Properties()
	if !props.Regenerates || !props.Destroys {
		t.Errorf("CompositeEffects did not merge Regenerates/Destroys: %+v", props)
	}
}

type testVarReaderEffect struct {
	onApply func(*EffectContext)
}

func (*testVarReaderEffect) Text() string                 { return "read var" }
func (*testVarReaderEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *testVarReaderEffect) Apply(ctx *EffectContext) error {
	e.onApply(ctx)
	return nil
}

func TestDiesCreatureTriggerHonorsFilterViaLKI(t *testing.T) {
	pA := NewBasePlayer("Alice")
	pB := NewBasePlayer("Bob")
	g := NewGame(pA, pB)

	fired := 0
	watcher := NewCreature("Watcher", "{B}", 1, 1, WithAbility(
		DiesCreatureTrigger(FuncEffect("count", EffectProperties{}, func(_ *Game, _, _ uuid.UUID, _ []uuid.UUID) error {
			fired++
			return nil
		}), false, HasSubType("Goblin")),
	))
	watcher.SetOwner(pA.PlayerID())
	g.PutOnBattlefield(watcher, pA.PlayerID())

	elf := NewCreature("Elf", "{G}", 1, 1, WithSubTypes("Elf"))
	elf.SetOwner(pA.PlayerID())
	elfPerm := g.PutOnBattlefield(elf, pA.PlayerID())

	goblin := NewCreature("Goblin", "{R}", 1, 1, WithSubTypes("Goblin"))
	goblin.SetOwner(pA.PlayerID())
	goblinPerm := g.PutOnBattlefield(goblin, pA.PlayerID())

	g.PutPermanentIntoGraveyard(elfPerm)
	g.PutTriggersOnStack()
	g.ResolveStack()
	if fired != 0 {
		t.Fatalf("DiesCreatureTrigger fired for non-Goblin: %d", fired)
	}

	g.PutPermanentIntoGraveyard(goblinPerm)
	g.PutTriggersOnStack()
	g.ResolveStack()
	if fired != 1 {
		t.Fatalf("DiesCreatureTrigger did not fire for Goblin: %d", fired)
	}
}
