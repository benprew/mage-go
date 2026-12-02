package oracle

import (
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestCaptureProducesSameManaAndStackCheckpoints(t *testing.T) {
	a, b := mage.NewBasePlayer("A"), mage.NewBasePlayer("B")
	for _, name := range []string{"Mountain", "Lightning Bolt"} {
		card, err := mage.CreateCard(name)
		if err != nil {
			t.Fatal(err)
		}
		card.SetOwner(a.PlayerID())
		a.AddToHand(card)
	}

	capture := NewCapture(1)
	g := mage.NewGame(capture.Player(a, a), capture.Player(b, b))
	capture.Start(g)
	g.SetAfterPriorityAction(func(*mage.Game, int, mage.PriorityAction) { capture.AfterPriorityAction() })
	g.SetOnPriority(func(g *mage.Game, player int, _ bool) mage.PriorityAction {
		var action mage.PriorityAction
		if player == 0 && g.GetStep() == core.PrecombatMain && len(a.Hand()) > 0 {
			if card := a.Hand()[0]; card.HasType(core.TypeLand) {
				action = mage.PriorityAction{Type: mage.PriorityPlayLand, CardID: card.ID()}
			} else {
				action = mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: card.ID(), Targets: []uuid.UUID{b.PlayerID()}}
			}
		}
		return capture.Priority(player, action)
	})
	g.Run(1, core.Cleanup, 1)
	data, err := capture.ScriptJSON()
	if err != nil {
		t.Fatal(err)
	}
	script, err := ParseScript(data)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range script.Decisions {
		if action.Kind == "cast" {
			if len(action.Mana) != 1 || action.Mana[0].Color != "Red" || action.Targets[0][0] != "B" {
				t.Fatalf("captured cast = %+v", action)
			}
			return
		}
	}
	t.Fatal("no cast in the captured script")
}
