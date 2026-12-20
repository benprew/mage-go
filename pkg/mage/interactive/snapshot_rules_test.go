package interactive

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func TestSnapshotOmitsRulesText(t *testing.T) {
	game, player, _ := makeGame()
	card := mage.NewCreature("Bird", "{U}", 1, 1, mage.WithKeyword(core.Flying))
	player.AddToHand(card)
	game.AddToBattlefield(mage.NewPermanent(card.NewCopy(), player.PlayerID()))

	data, err := json.Marshal(SnapshotGameState(game, 0))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("\"RulesText\":")) {
		t.Fatal("snapshot JSON includes RulesText")
	}
}

func TestSnapshotSummoningSickness(t *testing.T) {
	for _, tc := range []struct {
		name     string
		card     *mage.Card
		faceDown bool
		want     bool
	}{
		{"new creature", mage.NewCreature("Bear", "{2}", 2, 2), false, true},
		{"haste", mage.NewCreature("Runner", "{R}", 1, 1, mage.WithKeyword(core.Haste)), false, false},
		{"artifact", mage.NewArtifact("Stone", "{1}"), false, false},
		{"face down", mage.NewCreature("Runner", "{R}", 1, 1, mage.WithKeyword(core.Haste)), true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, player, _ := makeGame()
			perm := mage.NewPermanent(tc.card, player.PlayerID())
			perm.FaceDown = tc.faceDown
			g.AddToBattlefield(perm)
			if got := SnapshotGameState(g, 0).You.Battlefield[0].SummonSick; got != tc.want {
				t.Errorf("SummonSick = %t, want %t", got, tc.want)
			}
			if got := perm.CanTapForEffect(g); got != !tc.want {
				t.Errorf("CanTapForEffect = %t, want %t", got, !tc.want)
			}
		})
	}
}

func TestSnapshotSummoningSicknessTracksChanges(t *testing.T) {
	g, player, _ := makeGame()
	land := mage.NewPermanent(mage.NewLand("Test Land"), player.PlayerID())
	g.AddToBattlefield(land)

	check := func(stage string, want bool) {
		t.Helper()
		if got := SnapshotGameState(g, 0).You.Battlefield[0].SummonSick; got != want {
			t.Errorf("%s: SummonSick = %t, want %t", stage, got, want)
		}
		if got := land.CanTapForEffect(g); got != !want {
			t.Errorf("%s: CanTapForEffect = %t, want %t", stage, got, !want)
		}
		if got := land.CanDeclareAsAttacker(g); got != (land.HasType(core.TypeCreature) && !want) {
			t.Errorf("%s: CanDeclareAsAttacker = %t", stage, got)
		}
	}
	check("new land", false)
	g.AddContinuousEffect(mage.AnimateTargetLand(land.ID(), mage.AnimateLandOptions{Power: 1, Toughness: 1}, core.Indefinite))
	check("animated land", true)
	g.AddContinuousEffect(mage.TemporaryKeyword(land.ID(), core.Haste))
	check("gained haste", false)
	g.RunStepWithPriority(core.Cleanup)
	check("lost haste", true)
	g.RunStepWithPriority(core.Untap)
	check("next untap", false)
}

func TestFaceDownCreatureWithTemporaryHaste(t *testing.T) {
	g, player, _ := makeGame()
	perm := mage.NewPermanent(mage.NewCreature("Runner", "{R}", 1, 1, mage.WithKeyword(core.Haste)), player.PlayerID())
	perm.FaceDown = true
	g.AddToBattlefield(perm)

	g.AddContinuousEffect(mage.TemporaryKeyword(perm.ID(), core.Haste))
	if SnapshotGameState(g, 0).You.Battlefield[0].SummonSick || !perm.CanDeclareAsAttacker(g) {
		t.Fatal("granted haste should let the face-down creature attack")
	}
	g.RunStepWithPriority(core.Cleanup)
	if !SnapshotGameState(g, 0).You.Battlefield[0].SummonSick || perm.CanDeclareAsAttacker(g) {
		t.Fatal("printed haste should stay hidden after granted haste expires")
	}
}

func TestSnapshotIncludesAnteCardsByCurrentOwner(t *testing.T) {
	human := NewHumanPlayer("You")
	opp := mage.NewBasePlayer("Opponent")
	yourCard := mage.NewCreature("Grizzly Bears", "{1}{G}", 2, 2)
	yourCard.SetOwner(human.PlayerID())
	oppCard := mage.NewArtifact("Black Lotus", "{0}")
	oppCard.SetOwner(opp.PlayerID())
	human.AddToLibrary(yourCard)
	opp.AddToLibrary(oppCard)

	g, err := mage.NewGameWithAnte(human, opp, []*mage.Card{yourCard}, []*mage.Card{oppCard})
	if err != nil {
		t.Fatal(err)
	}

	snap := SnapshotGameState(g, 0)
	if len(snap.You.Ante) != 1 || snap.You.Ante[0].ID != yourCard.ID() || snap.You.Ante[0].Name != "Grizzly Bears" {
		t.Fatalf("You.Ante = %+v, want Grizzly Bears", snap.You.Ante)
	}
	if len(snap.Opponent.Ante) != 1 || snap.Opponent.Ante[0].ID != oppCard.ID() || snap.Opponent.Ante[0].Name != "Black Lotus" {
		t.Fatalf("Opponent.Ante = %+v, want Black Lotus", snap.Opponent.Ante)
	}

	if err := g.ChangeOwner(oppCard.ID(), human.PlayerID()); err != nil {
		t.Fatal(err)
	}
	snap = SnapshotGameState(g, 0)
	if len(snap.You.Ante) != 2 || len(snap.Opponent.Ante) != 0 {
		t.Fatalf("after owner change: You.Ante=%d Opponent.Ante=%d, want 2 and 0", len(snap.You.Ante), len(snap.Opponent.Ante))
	}
}

func TestGetAvailableActionsLabelsAnteTargets(t *testing.T) {
	human := NewHumanPlayer("You")
	opp := mage.NewBasePlayer("Opponent")
	yourAnte := mage.NewCreature("Grizzly Bears", "{1}{G}", 2, 2)
	yourAnte.SetOwner(human.PlayerID())
	oppAnte := mage.NewArtifact("Black Lotus", "{0}")
	oppAnte.SetOwner(opp.PlayerID())
	human.AddToLibrary(yourAnte)
	opp.AddToLibrary(oppAnte)

	g, err := mage.NewGameWithAnte(human, opp, []*mage.Card{yourAnte}, []*mage.Card{oppAnte})
	if err != nil {
		t.Fatal(err)
	}
	spell := mage.NewSorcery("Ante Spell", "{B}", mage.NewTargetedSpell(mage.TargetCardInAnte(), mage.ExchangeTargetAnteCardWithLibraryTop()))
	spell.SetOwner(human.PlayerID())
	human.AddToHand(spell)
	human.ManaPool().Add(core.Black, 1)
	g.SetStep(core.PrecombatMain)

	var found *ActionOption
	for _, opt := range GetAvailableActions(g, human.PlayerID()) {
		if opt.CardID == spell.ID() {
			copyOpt := opt
			found = &copyOpt
			break
		}
	}
	if found == nil {
		t.Fatal("ante spell action not offered")
	}
	if len(found.ValidTargets) != 2 || len(found.ValidTargetLabels) != 2 {
		t.Fatalf("targets = %v labels = %v, want 2 targets and 2 labels", found.ValidTargets, found.ValidTargetLabels)
	}
	if found.ValidTargetLabels[0] != "Grizzly Bears" || found.ValidTargetLabels[1] != "Black Lotus" {
		t.Fatalf("ValidTargetLabels = %v, want [Grizzly Bears Black Lotus]", found.ValidTargetLabels)
	}
}
