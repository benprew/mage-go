package tui

import (
	"strings"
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

func TestModel_PhasedOutPermanentsAreHiddenFromBattlefieldAndBrowser(t *testing.T) {
	visible := interactive.PermanentState{ID: uuid.New(), Name: "Oubliette", IsCreature: false}
	phased := interactive.PermanentState{ID: uuid.New(), Name: "Grizzly Bears", IsCreature: true, Power: 2, Toughness: 2, PhasedOut: true}

	var b strings.Builder
	renderBattlefieldTo(&b, []interactive.PermanentState{visible, phased}, nil, nil)
	out := b.String()
	if strings.Contains(out, "Grizzly Bears") {
		t.Fatalf("phased-out permanent appeared in battlefield view:\n%s", out)
	}
	if !strings.Contains(out, "Oubliette") {
		t.Fatalf("visible permanent missing from battlefield view:\n%s", out)
	}

	m := NewModel(nil, nil, nil, nil)
	m.state = &interactive.GameState{
		You:      interactive.PlayerState{Name: "You", Battlefield: []interactive.PermanentState{visible}},
		Opponent: interactive.PlayerState{Name: "AI", Battlefield: []interactive.PermanentState{phased}},
	}
	m.openBrowser()
	for _, item := range m.browseItems {
		if strings.Contains(item.label, "Grizzly Bears") {
			t.Fatalf("phased-out permanent appeared in card browser: %+v", item)
		}
	}
}

func TestModel_BlockerAssignmentRespectsValidTargets(t *testing.T) {
	toGame := make(chan interactive.PriorityAction, 1)
	fromGame := make(chan interactive.GameMsg, 1)
	choiceReqs := make(chan interactive.ChoiceRequest, 1)
	choiceResps := make(chan interactive.ChoiceResponse, 1)

	luredID := uuid.New()
	otherID := uuid.New()
	blockerID := uuid.New()

	m := NewModel(toGame, fromGame, choiceReqs, choiceResps)
	updated, _ := m.Update(gameStateMsg{
		State: &interactive.GameState{
			Turn: 1,
			Step: "Declare Blockers",
			Opponent: interactive.PlayerState{
				Name: "AI",
				Battlefield: []interactive.PermanentState{
					{ID: otherID, Name: "Hill Giant", IsCreature: true, Attacking: true},
					{ID: luredID, Name: "Grizzly Bears", IsCreature: true, Attacking: true},
				},
			},
		},
		Prompt: interactive.PromptDeclareBlockers,
		Options: []interactive.ActionOption{
			{
				Type:         interactive.ActionSelectBlockers,
				Label:        "Gray Ogre 2/2",
				PermanentID:  blockerID,
				ValidTargets: []uuid.UUID{luredID},
			},
			{Type: interactive.ActionPass, Label: "Done (confirm blocks)"},
		},
	})
	m = updated.(Model)

	// Open blocker assignment for Gray Ogre; only the lured attacker must be listed.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	attackers := getAttackersForBlocker(m.state, m.blockerValidTargets)
	if len(attackers) != 1 || attackers[0].ID != luredID {
		t.Fatalf("expected only lured attacker %s, got %+v", luredID, attackers)
	}
	// Assign first (and only) attacker, then move to Done and submit.
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	_ = updated.(Model)

	act := <-toGame
	if act.Type != interactive.ActionSelectBlockers || len(act.Blockers) != 1 || act.Blockers[0].AttackerID != luredID {
		t.Fatalf("unexpected blocker action: %+v", act)
	}
}
