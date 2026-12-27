package interactive_test

import (
	"testing"
	"time"
	"uuid"

	_ "github.com/benprew/mage-go/cards/arabian"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/dsl"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

func TestHumanPlayer_ChooseTargets(t *testing.T) {
	human := interactive.NewHumanPlayer("Human")
	opponent := mage.NewBasePlayer("Opponent")
	game := mage.NewGame(human, opponent)
	possible := []uuid.UUID{human.PlayerID(), opponent.PlayerID()}
	result := make(chan []uuid.UUID, 1)
	go func() { result <- human.ChooseTargets(possible, 1, 1, game) }()
	select {
	case req := <-human.ChoiceRequests():
		if len(req.Options) != 2 || req.Options[1].ID != opponent.PlayerID() || req.Options[1].Label != "Opponent" {
			t.Fatalf("unexpected target options: %+v", req.Options)
		}
		human.ChoiceResponses() <- interactive.ChoiceResponse{SelectedIDs: []uuid.UUID{opponent.PlayerID()}}
	case targets := <-result:
		t.Fatalf("selected targets without a prompt: %v", targets)
	case <-time.After(time.Second):
		t.Fatal("no target prompt")
	}
	select {
	case targets := <-result:
		if len(targets) != 1 || targets[0] != opponent.PlayerID() {
			t.Fatalf("targets = %v, want opponent", targets)
		}
	case <-time.After(time.Second):
		t.Fatal("target selection did not complete")
	}
}

func TestHumanPlayer_ModalPreventionTarget(t *testing.T) {
	human := interactive.NewHumanPlayer("Human")
	opponent := mage.NewBasePlayer("Opponent")
	game := mage.NewGame(human, opponent)
	spell := dsl.NewInstant("Modal prevention", "", dsl.WithAbility(dsl.NewModalSpell([]dsl.Mode{
		{
			Label:   "Gain life",
			Targets: []dsl.Target{dsl.TargetPlayer()},
			Effects: []dsl.Effect{dsl.GainLifeTarget(dsl.Fixed(3))},
		},
		{
			Label:   "Prevent damage",
			Targets: []dsl.Target{dsl.TargetDamageAnyTarget()},
			Effects: []dsl.Effect{dsl.PreventDamageToTarget(dsl.Fixed(3))},
		},
	})))
	spell.SetOwner(human.PlayerID())
	human.AddToHand(spell)
	finished := make(chan error, 1)
	go func() { finished <- game.CastSpellByName(human.PlayerID(), spell.Name(), nil) }()
	for _, response := range []interactive.ChoiceResponse{
		{SelectedIndex: 1},
		{SelectedIDs: []uuid.UUID{opponent.PlayerID()}},
	} {
		select {
		case <-human.ChoiceRequests():
			human.ChoiceResponses() <- response
		case err := <-finished:
			t.Fatalf("cast finished before selection: %v", err)
		case <-time.After(time.Second):
			t.Fatal("missing choice prompt")
		}
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cast did not complete")
	}
	game.ResolveStack()
	game.DealDamageToPlayer(opponent, 5, uuid.Nil())
	if opponent.Life() != 18 || human.Life() != 20 {
		t.Fatalf("life after damage: opponent=%d human=%d", opponent.Life(), human.Life())
	}
}

func TestHumanPlayer_CuombajjWitchesOffersPlayersAndCreatures(t *testing.T) {
	human := interactive.NewHumanPlayer("You")
	opponent := mage.NewBasePlayer("Witch")
	game := mage.NewGame(human, opponent)

	witches, err := mage.CreateCard("Cuombajj Witches")
	if err != nil {
		t.Fatalf("CreateCard(Cuombajj Witches): %v", err)
	}
	witches.SetOwner(opponent.PlayerID())
	witchesPerm := game.PutOnBattlefield(witches, opponent.PlayerID())
	witchesPerm.RevokeBaseAttr(core.AttrSummonSick)

	bears := dsl.NewCreature("Grizzly Bears", "{1}{G}", 2, 2)
	bears.SetOwner(human.PlayerID())
	bearsPerm := game.PutOnBattlefield(bears, human.PlayerID())

	done := make(chan error, 1)
	go func() {
		done <- game.ActivateAbilityByIndex(opponent.PlayerID(), witchesPerm.ID(), 0, []uuid.UUID{human.PlayerID()})
	}()

	select {
	case req := <-human.ChoiceRequests():
		seen := make(map[uuid.UUID]string, len(req.Options))
		for _, opt := range req.Options {
			seen[opt.ID] = opt.Label
		}
		if seen[human.PlayerID()] != "You" {
			t.Fatalf("missing human player target in options: %+v", req.Options)
		}
		if seen[opponent.PlayerID()] != "Witch" {
			t.Fatalf("missing opponent player target in options: %+v", req.Options)
		}
		if seen[bearsPerm.ID()] != "Grizzly Bears" {
			t.Fatalf("missing creature target in options: %+v", req.Options)
		}
		human.ChoiceResponses() <- interactive.ChoiceResponse{SelectedIDs: []uuid.UUID{opponent.PlayerID()}}
	case err := <-done:
		t.Fatalf("activation finished without prompting opponent: %v", err)
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for opponent target prompt")
	}

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ActivateAbilityByIndex: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("activation did not complete")
	}

	game.ResolveStack()
	if human.Life() != 19 || opponent.Life() != 19 {
		t.Fatalf("life after Cuombajj Witches: human=%d opponent=%d, want 19/19", human.Life(), opponent.Life())
	}
}
