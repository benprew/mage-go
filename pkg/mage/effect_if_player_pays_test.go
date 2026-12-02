package mage

import (
	"testing"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

type branchMarkerEffect struct {
	called *bool
}

func (e branchMarkerEffect) Text() string { return "mark branch" }
func (e branchMarkerEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (e branchMarkerEffect) Apply(*EffectContext) error {
	*e.called = true
	return nil
}

func TestIfPlayerPaysBranchesAndVarPlayer(t *testing.T) {
	t.Run("paid", func(t *testing.T) {
		payer := &acceptingMayPlayer{NewBasePlayer("payer")}
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Controller: opponent.PlayerID(), Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(
			VarPlayer("payer"),
			LifePayCost(2),
			"pay 2 life",
			branchMarkerEffect{called: &paid},
			branchMarkerEffect{called: &unpaid},
		)
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if !paid || unpaid || payer.Life() != 18 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})

	t.Run("declined", func(t *testing.T) {
		payer := NewBasePlayer("payer")
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(VarPlayer("payer"), LifePayCost(2), "pay", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if paid || !unpaid || payer.Life() != 20 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})

	t.Run("unpayable", func(t *testing.T) {
		payer := &acceptingMayPlayer{NewBasePlayer("payer")}
		payer.SetLife(2)
		opponent := NewBasePlayer("opponent")
		g := NewGame(payer, opponent)
		paid, unpaid := false, false
		ctx := &EffectContext{Game: g, Vars: map[string]any{"payer": payer.PlayerID()}}
		effect := IfPlayerPays(VarPlayer("payer"), LifePayCost(2), "pay", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
		if err := effect.Apply(ctx); err != nil {
			t.Fatal(err)
		}
		if paid || !unpaid || payer.Life() != 2 {
			t.Fatalf("paid=%v unpaid=%v life=%d", paid, unpaid, payer.Life())
		}
	})
}

func TestIfPlayerPaysRequiresExactlyOnePayer(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	effect := IfPlayerPays(SelectEachPlayer(), LifePayCost(1), "pay", nil, nil)
	if err := effect.Apply(&EffectContext{Game: g, Vars: map[string]any{}}); err == nil {
		t.Fatal("multiple payers were accepted")
	}
	effect = IfPlayerPays(VarPlayer("missing"), LifePayCost(1), "pay", nil, nil)
	if err := effect.Apply(&EffectContext{Game: g, Vars: map[string]any{}}); err == nil {
		t.Fatal("missing payer was accepted")
	}
}

type countingPaymentPlayer struct {
	*BasePlayer
	offers int
}

func (p *countingPaymentPlayer) ChooseMayAbility(string) bool {
	p.offers++
	return true
}

func TestIfPlayerPaysUsesFullManaCostAtResolution(t *testing.T) {
	for _, tt := range []struct {
		name string
		mana int
		paid bool
	}{
		{"insufficient mana", 1, false},
		{"full cost", 3, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &countingPaymentPlayer{BasePlayer: NewBasePlayer("A")}
			g := NewGame(a, NewBasePlayer("B"))
			source := g.PutOnBattlefield(NewArtifact("Test Artifact", "{1}"), a.PlayerID())
			g.AddActivationCostReduction(source.ID(), 2)
			a.ManaPool().Add(Colorless, tt.mana)
			paid, unpaid := false, false
			effect := IfPlayerPays(SelectController(), ManaCostOf("{3}"), "pay {3}", branchMarkerEffect{&paid}, branchMarkerEffect{&unpaid})
			if err := ApplyEffect(g, effect, source.ID(), a.PlayerID(), nil); err != nil {
				t.Fatal(err)
			}
			if paid != tt.paid || unpaid == tt.paid {
				t.Errorf("paid = %t, unpaid = %t, want paid = %t", paid, unpaid, tt.paid)
			}
			want := tt.mana
			wantOffers := 0
			if tt.paid {
				want -= 3
				wantOffers = 1
			}
			if a.offers != wantOffers {
				t.Errorf("payment offers = %d, want %d", a.offers, wantOffers)
			}
			if got := a.ManaPool().TotalMana(); got != want {
				t.Errorf("remaining mana = %d, want %d", got, want)
			}
		})
	}
}

func TestPipelineOwnershipEffects(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g, err := NewGameWithAnte(a, b, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	card := ownedTestCard(a.PlayerID(), "exiled")
	g.ExileCard(card, uuid.Nil())
	ctx := &EffectContext{Game: g, Controller: b.PlayerID(), Vars: map[string]any{"card": card.ID(), "newOwner": b.PlayerID()}}
	if err := ChangeOwnerGathered("card", VarPlayer("newOwner")).Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := g.FindCardAnywhere(card.ID()); got == nil || got.Owner() != b.PlayerID() || g.CardZone(card.ID()) != ZoneExile {
		t.Fatal("ChangeOwnerGathered did not preserve exile")
	}
	if err := MoveExiledGatheredToGraveyard("card").Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if len(b.Graveyard()) != 1 || b.Graveyard()[0].ID() != card.ID() || g.CardZone(card.ID()) != ZoneGraveyard {
		t.Fatal("MoveExiledGatheredToGraveyard used the wrong destination")
	}
}

func TestSnapshotPermanentStoresOwner(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	card := ownedTestCard(a.PlayerID(), "controlled by B")
	perm := g.PutOnBattlefield(card, b.PlayerID())
	ctx := &EffectContext{Game: g, Targets: []uuid.UUID{perm.ID()}, Vars: map[string]any{}}
	if err := SnapshotPermanent(SelectTarget, "target").Apply(ctx); err != nil {
		t.Fatal(err)
	}
	if got := ctx.TryGetUUID("target.owner"); got != a.PlayerID() {
		t.Fatalf("target.owner = %s, want %s", got, a.PlayerID())
	}
}

func TestEffectIfPaidManaPromptIncludesPay(t *testing.T) {
	effect := EffectIfPaid(ManaCostOf("{2}"), DrawCards(Fixed(1)))
	if got := effect.Text(); got != "target player draws 1 card(s) if you pay {2}" {
		t.Fatalf("EffectIfPaid text = %q, want prompt with 'pay'", got)
	}
}

func TestSpellControllerAndCounterPreferSpellOverAbilityWithSameSourceID(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	spellCard := NewInstant("Shared Source Spell", "{0}", nil)
	spellCard.SetOwner(b.PlayerID())

	abilityObj := &StackObject{
		ID:         uuid.New(),
		SourceID:   spellCard.ID(),
		Controller: a.PlayerID(),
		IsAbility:  true,
	}
	spellObj := &StackObject{
		ID:         uuid.New(),
		SourceID:   spellCard.ID(),
		Controller: b.PlayerID(),
		Card:       spellCard,
	}
	g.pushStack(abilityObj)
	g.pushStack(spellObj)

	ctx := NewEffectContext(g, uuid.New(), a.PlayerID(), []uuid.UUID{spellCard.ID()})
	ctx.TargetGroups = [][]uuid.UUID{{spellCard.ID()}}
	controllers := SpellController(TargetGroup(0)).Select(ctx)
	if len(controllers) != 1 || controllers[0] != b.PlayerID() {
		t.Fatalf("SpellController = %v, want [%s]", controllers, b.PlayerID())
	}

	g.CounterSpellOnStack(spellCard.ID())
	if g.stack.FindByID(spellObj.ID) != nil {
		t.Fatal("spell was not countered")
	}
	if g.stack.FindByID(abilityObj.ID) == nil {
		t.Fatal("unrelated ability with the same source ID was countered instead of the spell")
	}
}

func TestObjectControllerSelectsStackSpellController(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	spellCard := NewInstant("Stack Spell", "{0}", nil)
	spellCard.SetOwner(b.PlayerID())
	b.AddToHand(spellCard)
	if err := g.CastSpellByID(b.PlayerID(), spellCard.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	ctx := NewEffectContext(g, uuid.New(), a.PlayerID(), []uuid.UUID{spellCard.ID()})
	ctx.TargetGroups = [][]uuid.UUID{{spellCard.ID()}}
	got := ObjectController(TargetGroup(0)).Select(ctx)
	if len(got) != 1 || got[0] != b.PlayerID() {
		t.Fatalf("ObjectController(spell) = %v, want [%s]", got, b.PlayerID())
	}
}

func TestIfPlayerPaysDefaultTextAndPromptForPaidOnly(t *testing.T) {
	effect := IfPlayerPays(SelectController(), ManaCostOf("{2}"), "", DrawCards(Fixed(1)), nil)
	if got := effect.Text(); got != "target player draws 1 card(s) if you pay {2}" {
		t.Fatalf("Text = %q", got)
	}
	p := &countingPaymentPlayer{BasePlayer: NewBasePlayer("A")}
	g := NewGame(p, NewBasePlayer("B"))
	p.ManaPool().Add(Colorless, 2)
	p.AddToLibrary(NewLand("Draw Land"))
	if err := ApplyEffect(g, effect, uuid.Nil(), p.PlayerID(), nil); err != nil {
		t.Fatal(err)
	}
	if p.offers != 1 || len(p.Hand()) != 1 {
		t.Fatalf("offers=%d hand=%d, want 1 and 1", p.offers, len(p.Hand()))
	}
}

func TestCounterUnlessPayAllowsDeclining(t *testing.T) {
	a, b := NewBasePlayer("A"), NewBasePlayer("B")
	g := NewGame(a, b)
	spell := NewInstant("Declined Spell", "{0}", nil)
	spell.SetOwner(b.PlayerID())
	b.AddToHand(spell)
	b.ManaPool().Add(Colorless, 2)
	if err := g.CastSpellByID(b.PlayerID(), spell.ID(), nil, 0); err != nil {
		t.Fatal(err)
	}
	// BasePlayer.ChooseMayAbility returns false, so caster declines to pay {2}.
	if err := ApplyEffect(g, CounterUnlessPay("{2}"), uuid.Nil(), a.PlayerID(), []uuid.UUID{spell.ID()}); err != nil {
		t.Fatal(err)
	}
	if g.FindStackObject(spell.ID()) != nil {
		t.Fatal("spell was not countered after caster declined to pay")
	}
	if got := b.ManaPool().TotalMana(); got != 2 {
		t.Fatalf("remaining mana = %d, want 2", got)
	}
}

func TestTapAndUntapObjectsSelectors(t *testing.T) {
	a := NewBasePlayer("A")
	g := NewGame(a, NewBasePlayer("B"))
	source := g.PutOnBattlefield(NewArtifact("Source", "{1}"), a.PlayerID())
	target := g.PutOnBattlefield(NewCreature("Target", "{1}", 2, 2), a.PlayerID())

	if err := ApplyEffect(g, TapObjects(SourceObject()), source.ID(), a.PlayerID(), nil); err != nil {
		t.Fatal(err)
	}
	if !source.Tapped {
		t.Fatal("TapObjects(SourceObject()) did not tap source")
	}
	if err := ApplyEffect(g, UntapObjects(SourceObject()), source.ID(), a.PlayerID(), nil); err != nil {
		t.Fatal(err)
	}
	if source.Tapped {
		t.Fatal("UntapObjects(SourceObject()) did not untap source")
	}
	if err := ApplyEffect(g, TapObjects(FirstTarget()), source.ID(), a.PlayerID(), []uuid.UUID{target.ID()}); err != nil {
		t.Fatal(err)
	}
	if !target.Tapped {
		t.Fatal("TapObjects(FirstTarget()) did not tap target")
	}
	if err := ApplyEffect(g, UntapObjects(FirstTarget()), source.ID(), a.PlayerID(), []uuid.UUID{target.ID()}); err != nil {
		t.Fatal(err)
	}
	if target.Tapped {
		t.Fatal("UntapObjects(FirstTarget()) did not untap target")
	}
}
