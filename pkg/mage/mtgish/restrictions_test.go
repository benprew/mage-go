package mtgish

import (
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/gametest"
)

func TestCompiledCounterPayment(t *testing.T) {
	for _, name := range []string{"Force Spike", "Nether Void"} {
		t.Run(name, func(t *testing.T) {
			definition := migrationCard(t, name)
			for _, tt := range []struct {
				name        string
				accept      bool
				funded      bool
				removeSpell bool
				wantOffers  int
				wantSpell   bool
			}{
				{name: "paid", accept: true, funded: true, wantOffers: 1, wantSpell: true},
				{name: "declined", funded: true, wantOffers: 1},
				{name: "unaffordable", accept: true},
				{name: "spell gone", funded: true, removeSpell: true},
			} {
				t.Run(tt.name, func(t *testing.T) {
					a := &paymentChoicePlayer{BasePlayer: mage.NewBasePlayer("A"), accept: true}
					b := &paymentChoicePlayer{BasePlayer: mage.NewBasePlayer("B"), accept: tt.accept}
					g := mage.NewGame(a, b)
					spell := mage.NewInstant("Test Spell", "{0}", nil)
					b.AddToHand(spell)
					tax := 1
					counter := definition.NewInstance(a.PlayerID())
					if name == "Nether Void" {
						g.PutOnBattlefield(counter, a.PlayerID())
						tax = 3
					}
					a.ManaPool().Add(core.Colorless, tax)
					if tt.funded {
						b.ManaPool().Add(core.Colorless, tax)
					}
					if err := g.CastSpellByID(b.PlayerID(), spell.ID(), nil, 0); err != nil {
						t.Fatal(err)
					}
					if name == "Force Spike" {
						a.AddToHand(counter)
						a.ManaPool().Add(core.Blue, 1)
						if err := g.CastSpellByID(a.PlayerID(), counter.ID(), []uuid.UUID{spell.ID()}, 0); err != nil {
							t.Fatal(err)
						}
					} else {
						g.PutTriggersOnStack()
						if top := g.StackPeek(); top == nil || !top.IsAbility || len(top.Targets) != 0 {
							t.Fatal("expected a trigger without targets")
						}
					}
					if b.offers != 0 || g.StackSize() != 2 {
						t.Fatal("expected a payment choice during resolution")
					}
					wantOffers := tt.wantOffers
					if tt.removeSpell {
						g.CounterSpellOnStack(spell.ID())
						if name == "Nether Void" {
							wantOffers = 1
						}
					}
					g.ResolveTopOfStack()
					if a.offers != 0 || b.offers != wantOffers || a.ManaPool().TotalMana() != tax {
						t.Fatalf("payment offers = %d for controller, %d for caster", a.offers, b.offers)
					}
					if (g.FindStackObject(spell.ID()) != nil) != tt.wantSpell {
						t.Fatalf("spell remains on stack, want %t", tt.wantSpell)
					}
					wantMana := 0
					if tt.funded && !tt.wantSpell {
						wantMana = tax
					}
					if got := b.ManaPool().TotalMana(); got != wantMana {
						t.Fatalf("caster mana = %d, want %d", got, wantMana)
					}
				})
			}
		})
	}
}

func TestCompiledScepterActivation(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
	owner := a.PlayerID()
	scepter := tg.PutOnBattlefield(migrationCard(t, "Disrupting Scepter").NewInstance(owner), owner)
	a.AddToHand(mage.NewLand("Discard Land"))
	a.ManaPool().Add(core.Colorless, 3)
	tg.SetStep(core.Upkeep)
	tg.SetActivePlayerIndex(1)
	if err := tg.ActivateAbilityByIndex(owner, scepter.ID(), 0, []uuid.UUID{b.PlayerID()}); err == nil {
		t.Fatal("activation during opponent's upkeep succeeded")
	}
	if scepter.Tapped || a.ManaPool().TotalMana() != 3 || tg.StackSize() != 0 {
		t.Fatal("rejected activation changed game state")
	}
	tg.SetActivePlayerIndex(0)
	if err := tg.ActivateAbilityByIndex(owner, scepter.ID(), 0, []uuid.UUID{owner}); err != nil {
		t.Fatal(err)
	}
	tg.ResolveStack()
	if len(a.Hand()) != 0 || len(a.Graveyard()) != 1 {
		t.Fatal("ability did not make its controller discard when targeted")
	}
}

func TestCompiledActivationLimit(t *testing.T) {
	tg := gametest.NewTestGame(t)
	a := tg.GetPlayer(gametest.PlayerA)
	owner := a.PlayerID()
	bats := tg.PutOnBattlefield(migrationCard(t, "Vampire Bats").NewInstance(owner), owner)
	a.ManaPool().Add(core.Black, 3)
	for range 2 {
		if err := tg.ActivateAbilityByIndex(owner, bats.ID(), 1, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := tg.ActivateAbilityByIndex(owner, bats.ID(), 1, nil); err == nil || a.ManaPool().TotalMana() != 1 {
		t.Fatal("third activation should fail before payment")
	}
	tg.ResolveStack()
	if got := bats.CurrentPower(tg.Game); got != 2 {
		t.Fatalf("power = %d, want 2", got)
	}
}

type discardCostPlayer struct {
	*mage.BasePlayer
	accept bool
}

func (p *discardCostPlayer) ChooseCardsFromHand(n int, reason string, g mage.GameReader) []*mage.Card {
	if !p.accept {
		return nil
	}
	return p.BasePlayer.ChooseCardsFromHand(n, reason, g)
}

func TestCompiledDiscardCostIsAtomic(t *testing.T) {
	a := &discardCostPlayer{BasePlayer: mage.NewBasePlayer("A")}
	g := mage.NewGame(a, mage.NewBasePlayer("B"))
	card := migrationCard(t, "Charging Strifeknight").NewInstance(a.PlayerID())
	source := g.PutOnBattlefield(card, a.PlayerID())
	a.AddToHand(mage.NewLand("Discard Land"))
	a.AddToLibrary(mage.NewLand("Draw Land"))
	if err := g.ActivateAbilityByIndex(a.PlayerID(), source.ID(), 1, nil); err == nil {
		t.Fatal("activation succeeded without a discard")
	}
	if g.FindPermanent(source.ID()).Tapped || len(a.Hand()) != 1 || g.StackSize() != 0 {
		t.Fatal("rejected activation changed game state")
	}
	a.accept = true
	if err := g.ActivateAbilityByIndex(a.PlayerID(), source.ID(), 1, nil); err != nil {
		t.Fatal(err)
	}
	g.ResolveStack()
	if !g.FindPermanent(source.ID()).Tapped || len(a.Hand()) != 1 || a.Hand()[0].Name() != "Draw Land" || len(a.Graveyard()) != 1 {
		t.Fatal("accepted activation must tap, discard, and draw")
	}
}

func TestCompiledHowlingMineInterveningCondition(t *testing.T) {
	for _, tt := range []struct {
		name           string
		tapBefore      bool
		tapAfter       bool
		returnAndLeave bool
		wantDraw       bool
	}{
		{name: "untapped", wantDraw: true},
		{name: "tapped before trigger", tapBefore: true},
		{name: "tapped in response", tapAfter: true},
		{name: "left untapped", returnAndLeave: true, wantDraw: true},
		{name: "left tapped", tapAfter: true, returnAndLeave: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tg := gametest.NewTestGame(t)
			a, b := tg.GetPlayer(gametest.PlayerA), tg.GetPlayer(gametest.PlayerB)
			mine := tg.PutOnBattlefield(migrationCard(t, "Howling Mine").NewInstance(a.PlayerID()), a.PlayerID())
			b.AddToLibrary(mage.NewLand("Draw Land"))
			if tt.tapBefore {
				tg.TapPermanent(mine)
			}
			tg.SetActivePlayerIndex(1)
			tg.FireEvent(core.GameEvent{Type: core.EvtDrawStep, PlayerID: b.PlayerID()})
			tg.PutTriggersOnStack()
			if (tg.StackSize() == 0) != tt.tapBefore || len(b.Hand()) != 0 {
				t.Fatal("unexpected draw step trigger")
			}
			if tt.tapAfter {
				tg.TapPermanent(mine)
			}
			if tt.returnAndLeave {
				tg.ExilePermanent(mine)
				card, ok := tg.RemoveFromExile(mine.ID())
				if !ok {
					t.Fatal("source was not exiled")
				}
				returned := tg.PutOnBattlefield(card, a.PlayerID())
				if !tt.tapAfter {
					tg.TapPermanent(returned)
				}
				tg.ExilePermanent(returned)
			}
			clone := tg.Clone()
			if tt.tapAfter {
				clone.CopyStackObjectDirect(clone.StackPeek(), a.PlayerID(), false)
			}
			wantCards := 0
			if tt.wantDraw {
				wantCards = 1
			}
			for _, game := range []*mage.Game{clone, tg.Game} {
				game.ResolveStack()
				cards := len(game.GetPlayer(b.PlayerID()).Hand())
				if cards != wantCards || len(game.GetPlayer(a.PlayerID()).Hand()) != 0 {
					t.Fatalf("draw step player drew %d cards, want %d", cards, wantCards)
				}
			}
		})
	}
}

func TestCompiledActivationPowerFilter(t *testing.T) {
	raw := []byte(`{"_OracleCard":"Card","Name":"Power Gate","Typeline":{"Supertypes":[],"Cardtypes":["Creature"],"Subtypes":["Beast"]},"ManaCost":[{"_ManaSymbol":"ManaCostGeneric","args":2}],"Rules":[{"_Rule":"ActivatedWithModifiers","args":[{"_Cost":"PayMana","args":[{"_ManaSymbol":"ManaCostGeneric","args":1}]},{"_Actions":"ActionList","args":[{"_Action":"GainLife","args":{"_GameNumber":"Integer","args":2}}]},{"_ActivateModifier":"ActivateOnlyIf","args":{"_Condition":"PermanentPassesFilter","args":[{"_Permanent":"ThisPermanent"},{"_Permanents":"PowerIs","args":{"_Comparison":"GreaterThanOrEqualTo","args":{"_GameNumber":"Integer","args":4}}}]}}]}],"CardPT":{"Power":2,"Toughness":2}}`)
	card, err := ParseMtgishJSON(raw)
	if err != nil {
		t.Fatalf("ParseMtgishJSON failed: %v", err)
	}
	def, err := Compile(card)
	if err != nil {
		t.Fatalf("Compile failed: %v", err)
	}
	tg := gametest.NewTestGame(t)
	a := tg.GetPlayer(gametest.PlayerA)
	perm := tg.PutOnBattlefield(def.NewInstance(a.PlayerID()), a.PlayerID())
	a.ManaPool().Add(core.Colorless, 2)

	if err := tg.ActivateAbilityByIndex(a.PlayerID(), perm.ID(), 0, nil); err == nil {
		t.Fatal("activation succeeded with power below threshold")
	}
	perm.AddCounter(core.P1P1, 2)
	if err := tg.ActivateAbilityByIndex(a.PlayerID(), perm.ID(), 0, nil); err != nil {
		t.Fatalf("activation failed at power 4: %v", err)
	}
	tg.ResolveStack()
	if got := a.Life(); got != 22 {
		t.Fatalf("life = %d, want 22", got)
	}
}
