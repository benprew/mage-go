package mtgish_test

import (
	"regexp"
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

var (
	oracleCounterPayment = regexp.MustCompile(`(?i)^counter (?:target spell unless its controller|it unless that player) pays (\{[0-9]+\})\.$`)
	oracleDiscard        = regexp.MustCompile(`(?i)\bdiscards? (a|one|two|three|four|five|[0-9]+) cards?( at random)?\b`)
	oracleTap            = regexp.MustCompile(`(?i)^tap target [a-z ,'-]+\.`)
	oracleDrawStep       = regexp.MustCompile(`^At the beginning of each player's draw step, if this [a-z]+ is (untapped|tapped), (.+)$`)
)

func withoutOracleActivationRestriction(body string) string {
	if effect, _, ok := strings.Cut(body, ". Activate only "); ok {
		return effect + "."
	}
	if effect, _, ok := strings.Cut(body, ". Activate no more than "); ok {
		return effect + "."
	}
	return body
}

func checkOracleActivationWindow(t *testing.T, card *mage.Card, action *mage.ActionDefinition, cost, body string) {
	t.Helper()
	_, restriction, ok := strings.Cut(body, ". Activate only ")
	if !ok {
		return
	}
	switch restriction {
	case "during your turn.", "during your upkeep.", "during the end of combat step.", "as a sorcery.":
	default:
		return
	}
	a, b := mage.NewBasePlayer("Controller"), mage.NewBasePlayer("Opponent")
	g := mage.NewGame(a, b)
	source := g.PutOnBattlefield(card.Definition().NewInstance(a.PlayerID()), a.PlayerID())
	g.UntapPermanent(source)
	source.RevokeBaseAttr(core.AttrSummonSick)
	for part := range strings.SplitSeq(cost, ", ") {
		if corpusManaCost.MatchString(part) {
			fundCorpusSpell(a, core.ParseManaCost(part))
		}
		if match := oracleDiscard.FindStringSubmatch(part); match != nil {
			for range oracleCount(match[1]) {
				a.AddToHand(mage.NewLand("Discard Land"))
			}
		}
	}
	context := mage.AbilityContext{SourceID: source.ID(), Controller: a.PlayerID()}
	for _, active := range []int{0, 1} {
		g.SetActivePlayerIndex(active)
		for _, step := range []core.PhaseStep{core.Upkeep, core.PrecombatMain, core.EndCombat} {
			g.SetStep(step)
			want := restriction == "during your turn." && active == 0 ||
				restriction == "during your upkeep." && active == 0 && step == core.Upkeep ||
				restriction == "during the end of combat step." && step == core.EndCombat ||
				restriction == "as a sorcery." && active == 0 && step == core.PrecombatMain
			if action.CanActivate(context, g) != want {
				t.Errorf("activation on player %d's %v, want legal = %t for %q", active, step, want, restriction)
			}
		}
	}
}

func checkOracleCounterPayment(t *testing.T, effects []mage.Effect, mana string, targeted bool) {
	t.Helper()
	cost := core.ParseManaCost(mana)
	for _, pay := range []bool{false, true} {
		a := &corpusPayingPlayer{BasePlayer: mage.NewBasePlayer("Controller"), accept: true}
		b := &corpusPayingPlayer{BasePlayer: mage.NewBasePlayer("Caster"), accept: pay}
		g := mage.NewGame(a, b)
		fundCorpusSpell(a, cost)
		fundCorpusSpell(b, cost)
		spell := mage.NewInstant("Test Spell", "{0}", nil)
		b.AddToHand(spell)
		if err := g.CastSpellByID(b.PlayerID(), spell.ID(), nil, 0); err != nil {
			t.Fatal(err)
		}
		ctx := mage.NewEffectContext(g, uuid.New(), a.PlayerID(), nil)
		if targeted {
			ctx.TargetGroups = [][]uuid.UUID{{spell.ID()}}
		} else {
			ctx.TriggerEvent = &core.GameEvent{Type: core.EvtSpellCast, PlayerID: b.PlayerID(), StackObjectID: g.StackPeek().ID}
		}
		for _, effect := range effects {
			if err := effect.Apply(ctx); err != nil {
				t.Fatal(err)
			}
		}
		wantMana := cost.CMC()
		if pay {
			wantMana = 0
		}
		if (g.FindStackObject(spell.ID()) != nil) != pay || b.ManaPool().TotalMana() != wantMana || a.ManaPool().TotalMana() != cost.CMC() {
			t.Errorf("wrong counter or payment with the caster's choice = %t, cost = %s", pay, mana)
		}
	}
}

func checkOracleDrawCondition(t *testing.T, card *mage.Card, requireTapped bool) {
	t.Helper()
	for _, change := range []bool{false, true} {
		a, b := mage.NewBasePlayer("Controller"), mage.NewBasePlayer("Active player")
		g := mage.NewGame(a, b)
		source := g.PutOnBattlefield(card.Definition().NewInstance(a.PlayerID()), a.PlayerID())
		if requireTapped {
			g.TapPermanent(source)
		}
		b.AddToLibrary(mage.NewLand("Draw Land"))
		g.SetActivePlayerIndex(1)
		g.FireEvent(core.GameEvent{Type: core.EvtDrawStep, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		if g.StackSize() != 1 {
			t.Fatal("draw condition was true when the step began")
		}
		if change {
			if requireTapped {
				g.UntapPermanent(source)
			} else {
				g.TapPermanent(source)
			}
		}
		g.ResolveStack()
		if got := len(b.Hand()); (got == 1) == change || len(a.Hand()) != 0 {
			t.Errorf("active player drew %d cards after the condition changed = %t", got, change)
		}
	}
}
