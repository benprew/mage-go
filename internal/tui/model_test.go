package tui

import (
	"testing"
	"uuid"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/benprew/mage-go/pkg/mage/interactive"
)

func TestModel_CastXSpellPromptsForXValue(t *testing.T) {
	toGame := make(chan interactive.PriorityAction, 1)
	fromGame := make(chan interactive.GameMsg, 1)
	choiceReqs := make(chan interactive.ChoiceRequest, 1)
	choiceResps := make(chan interactive.ChoiceResponse, 1)

	cardID := uuid.New()
	targetID := uuid.New()
	m := NewModel(toGame, fromGame, choiceReqs, choiceResps)
	updated, _ := m.Update(gameStateMsg{
		State:  &interactive.GameState{Turn: 1, Step: "Precombat Main"},
		Prompt: interactive.PromptMainPhaseAction,
		Options: []interactive.ActionOption{
			{
				Type:              interactive.ActionCastSpell,
				CardID:            cardID,
				CardName:          "Mind Twist",
				Label:             "Cast Mind Twist {X}{B}",
				NeedsX:            true,
				MaxXValue:         4,
				NeedsTarget:       true,
				ValidTargets:      []uuid.UUID{targetID},
				ValidTargetLabels: []string{"AI (player)"},
			},
		},
	})
	m = updated.(Model)

	// Open X selector, decrement from 4 to 3, confirm X, then confirm target.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.selectingX || m.xValue != 4 {
		t.Fatalf("expected selectingX=true with xValue=4, got selectingX=%v xValue=%d", m.selectingX, m.xValue)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	if m.xValue != 3 {
		t.Fatalf("expected xValue=3 after down key, got %d", m.xValue)
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.selectingTarget {
		t.Fatal("expected target selection after confirming X")
	}
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = updated.(Model)

	act := <-toGame
	if act.Type != interactive.ActionCastSpell || act.XValue != 3 || len(act.Targets) != 1 || act.Targets[0] != targetID {
		t.Fatalf("unexpected cast action: %+v", act)
	}
}
