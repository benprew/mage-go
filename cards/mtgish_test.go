package cards_test

import (
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
)

func TestRegisteredMtgishDefinitions(t *testing.T) {
	for _, name := range []string{
		"Lightning Bolt", "Prodigal Sorcerer", "Llanowar Elves", "Dark Ritual",
		"Forest", "Volcanic Island", "Mox Emerald", "Shock",
		"Flying Men", "Ornithopter", "Crimson Kobolds", "Squire", "Icatian Phalanx",
		"Sisters of the Flame", "Windseeker Centaur", "Flame Lash", "Noxious Newt",
		"White Knight", "Frozen Shade", "Giant Growth", "Disenchant", "Black Lotus",
		"Affa Guard Hound", "Holy Strength", "Circle of Protection: Red", "Last Gasp",
		"Triskelion", "Icatian Javelineers", "Thallid", "Boris Devilboon", "The Hive", "Pterafractyl",
		"Dragon Fodder", "Lifecrafter's Gift", "Mirrodin's Core", "Cathars' Crusade",
		"Force Spike", "Disrupting Scepter", "Howling Mine", "Nether Void", "Ball Lightning",
		"Charging Strifeknight", "Feral Hydra", "Library of Alexandria", "Onulet", "Svyelunite Priest",
	} {
		t.Run(name, func(t *testing.T) {
			owner := uuid.New()
			card, err := mage.CreateInstance(name, owner)
			if err != nil {
				t.Fatal(err)
			}
			other, err := mage.CreateCard(name)
			if err != nil {
				t.Fatal(err)
			}
			if card.Name() != name || card.Owner() != owner || card.Definition() != other.Definition() || card.ID() == other.ID() {
				t.Fatal("registry must create separate instances from the same definition")
			}
		})
	}
}
