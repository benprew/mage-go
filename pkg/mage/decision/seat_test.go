package decision_test

import (
	"testing"
	"uuid"

	_ "github.com/benprew/mage-go/cards"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

func passAll(decision.Request) decision.Answer { return decision.Answer{} }

type duel struct {
	game     *mage.Game
	you, opp *decision.Seat
}

func newDuel(t *testing.T, you, opp decision.DeciderFunc) *duel {
	t.Helper()
	d := &duel{you: decision.NewSeat("You", you), opp: decision.NewSeat("Opp", opp)}
	for _, seat := range []*decision.Seat{d.you, d.opp} {
		for range 10 {
			seat.AddToLibrary(card(t, "Island", seat))
		}
	}
	d.game = mage.NewGame(d.you, d.opp)
	d.game.SetTurn(0)
	decision.Attach(d.game, nil)
	return d
}

func card(t *testing.T, name string, owner *decision.Seat) *mage.Card {
	t.Helper()
	c, err := mage.CreateCard(name)
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	c.SetOwner(owner.PlayerID())
	return c
}

func (d *duel) battlefield(t *testing.T, owner *decision.Seat, name string) *mage.Permanent {
	t.Helper()
	return d.game.PutOnBattlefieldForSetup(card(t, name, owner), owner.PlayerID())
}

func (d *duel) hand(t *testing.T, owner *decision.Seat, name string) *mage.Card {
	t.Helper()
	c := card(t, name, owner)
	owner.AddToHand(c)
	return c
}

func (d *duel) runTurn() {
	d.game.SetTurn(1)
	d.game.Run(1, core.Cleanup, 1)
}

func castOption(p decision.Priority, cardID uuid.UUID) bool {
	for _, option := range p.Options {
		if option.Type == interactive.ActionCastSpell && option.CardID == cardID {
			return true
		}
	}
	return false
}

func TestPriorityCastsOfferedSpell(t *testing.T) {
	var bolt *mage.Card
	cast := false
	d := newDuel(t, func(r decision.Request) decision.Answer {
		p, ok := r.Decision.(decision.Priority)
		if !ok || cast || !p.MainPhase || !castOption(p, bolt.ID()) {
			return decision.Answer{}
		}
		cast = true
		return decision.Answer{Action: mage.PriorityAction{
			Type:    mage.PriorityCastSpell,
			CardID:  bolt.ID(),
			Targets: []uuid.UUID{r.Game.PlayerAt(1).PlayerID()},
		}}
	}, passAll)
	d.battlefield(t, d.you, "Mountain")
	bolt = d.hand(t, d.you, "Lightning Bolt")
	d.runTurn()
	if got := d.opp.Life(); got != 17 {
		t.Errorf("opponent life = %d, want 17", got)
	}
}

func TestRejectedPriorityActionIsAskedAgain(t *testing.T) {
	var problems []error
	asked := 0
	d := newDuel(t, func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.Priority); !ok {
			return decision.Answer{}
		}
		asked++
		if asked == 1 {
			return decision.Answer{Action: mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: uuid.New()}}
		}
		if asked == 2 {
			problems = append(problems, r.Problem)
		}
		return decision.Answer{}
	}, passAll)
	d.runTurn()
	if len(problems) != 1 || problems[0] == nil {
		t.Fatalf("second request problem = %v, want the rejection error", problems)
	}
}

func TestIllegalAttackIsAskedAgain(t *testing.T) {
	var mine, theirs *mage.Permanent
	var problem error
	attempts := 0
	d := newDuel(t, func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); !ok {
			return decision.Answer{}
		}
		attempts++
		if attempts == 1 {
			return decision.Answer{IDs: []uuid.UUID{theirs.ID()}}
		}
		problem = r.Problem
		return decision.Answer{IDs: []uuid.UUID{mine.ID()}}
	}, passAll)
	mine = d.battlefield(t, d.you, "Grizzly Bears")
	theirs = d.battlefield(t, d.opp, "Grizzly Bears")
	theirs.Tapped = true
	d.runTurn()
	if attempts != 2 || problem == nil {
		t.Fatalf("attempts = %d, problem = %v; want a second attempt with a problem", attempts, problem)
	}
	if got := d.opp.Life(); got != 18 {
		t.Errorf("opponent life = %d, want 18", got)
	}
}

func TestIllegalBlockIsAskedAgain(t *testing.T) {
	var mine, theirs *mage.Permanent
	var problem error
	attempts := 0
	d := newDuel(t, func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); ok {
			return decision.Answer{IDs: []uuid.UUID{mine.ID()}}
		}
		return decision.Answer{}
	}, func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareBlockers); !ok {
			return decision.Answer{}
		}
		attempts++
		if attempts == 1 {
			return decision.Answer{Blocks: []mage.BlockAssignment{{BlockerID: mine.ID(), AttackerID: mine.ID()}}}
		}
		problem = r.Problem
		return decision.Answer{Blocks: []mage.BlockAssignment{{BlockerID: theirs.ID(), AttackerID: mine.ID()}}}
	})
	mine = d.battlefield(t, d.you, "Grizzly Bears")
	theirs = d.battlefield(t, d.opp, "Grizzly Bears")
	d.runTurn()
	if attempts != 2 || problem == nil {
		t.Fatalf("attempts = %d, problem = %v; want a second attempt with a problem", attempts, problem)
	}
	if len(d.you.Graveyard()) != 1 || len(d.opp.Graveyard()) != 1 {
		t.Errorf("graveyards = %d and %d cards, want both bears dead", len(d.you.Graveyard()), len(d.opp.Graveyard()))
	}
}

func TestQuitStopsTheGame(t *testing.T) {
	d := newDuel(t, func(decision.Request) decision.Answer {
		return decision.Answer{Quit: true}
	}, passAll)
	d.game.SetTurn(1)
	d.game.Run(5, core.Cleanup, 5)
	if !d.you.Quitting() {
		t.Error("seat should report that it quit")
	}
	if turn, step := d.game.CurrentTurn(), d.game.GetStep(); turn != 1 || step != core.Upkeep {
		t.Errorf("game stopped at turn %d %v, want turn 1 upkeep", turn, step)
	}
	if err := d.you.Err(); err != nil {
		t.Errorf("Err() = %v, want nil after a requested quit", err)
	}
}

func TestSeatGivesUpOnEndlessInvalidAnswers(t *testing.T) {
	var theirs *mage.Permanent
	d := newDuel(t, func(r decision.Request) decision.Answer {
		if _, ok := r.Decision.(decision.DeclareAttackers); ok {
			return decision.Answer{IDs: []uuid.UUID{theirs.ID()}}
		}
		return decision.Answer{}
	}, passAll)
	d.battlefield(t, d.you, "Grizzly Bears")
	theirs = d.battlefield(t, d.opp, "Grizzly Bears")
	d.runTurn()
	if !d.you.Quitting() || d.you.Err() == nil {
		t.Errorf("quitting = %t, err = %v; want the seat to give up with an error", d.you.Quitting(), d.you.Err())
	}
}

func TestAttachUsesFallbackForOtherPlayers(t *testing.T) {
	you := decision.NewSeat("You", decision.DeciderFunc(passAll))
	other := mage.NewBasePlayer("Other")
	for _, p := range []mage.Player{you, other} {
		for range 10 {
			c, err := mage.CreateCard("Island")
			if err != nil {
				t.Fatal(err)
			}
			c.SetOwner(p.PlayerID())
			p.AddToLibrary(c)
		}
	}
	g := mage.NewGame(you, other)
	calls := 0
	decision.Attach(g, func(_ *mage.Game, idx int, _ bool) mage.PriorityAction {
		if idx != 1 {
			t.Errorf("fallback called for player %d, want 1", idx)
		}
		calls++
		return mage.PriorityAction{Type: mage.PriorityPass}
	})
	g.SetTurn(1)
	g.Run(1, core.Cleanup, 1)
	if calls == 0 {
		t.Error("fallback was never called")
	}
}
