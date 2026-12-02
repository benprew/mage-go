package cards_test

import (
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/catalog"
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
		"Jandor's Saddlebags", "Ley Druid",
		"Capsize", "Dauthi Marauder", "Cadaverous Knight", "Adarkar Wastes",
		"Acidic Sliver", "Enlightened Tutor", "Wasteland", "Emerald Medallion", "Chaos Charm",
		"Sandbar Crocodile", "Teferi's Veil", "Elvish Berserker", "Sidar Jabari",
		"Brass-Talon Chimera", "Altar of Dementia", "Fireslinger", "Snake Basket",
		"Reckless Spite", "Breath of Life", "Hammer of Bogardan", "Evacuation",
		"Time Warp", "Invulnerability", "Dense Foliage", "Chill", "Aura of Silence", "Horn of Greed",
		"Choking Sands", "Dream Prowler", "Skyshroud Elite", "Mogg Squad",
		"Convalescence", "Misers' Cage", "Hydroblast", "Maro", "Lhurgoyf",
		"Stalking Stones", "Root Maze", "Forked Lightning", "Necratog",
		"Dread Specter", "Parapet", "Foriysian Brigade", "Smite", "Quirion Elves", "Hatred", "Goblin Grenadiers",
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

func TestImportedSetRegistration(t *testing.T) {
	for _, tt := range []struct {
		code, setName, collectorNumber, cardName string
	}{
		{"MIR", "Mirage", "60", "Daring Apprentice"},
		{"VIS", "Visions", "12", "Longbow Archer"},
		{"WTH", "Weatherlight", "153", "Mind Stone"},
		{"TMP", "Tempest", "315", "Ancient Tomb"},
		{"STH", "Stronghold", "33", "Hesitation"},
		{"EXO", "Exodus", "126", "Spike Hatcher"},
		{"5ED", "Fifth Edition", "12", "Blinking Spirit"},
		{"6ED", "Classic Sixth Edition", "165", "Anaba Shaman"},
		{"POR", "Portal", "120", "Burning Cloak"},
	} {
		t.Run(tt.code, func(t *testing.T) {
			set, ok := catalog.Global().GetSetInfo(tt.code)
			if !ok || set.Name != tt.setName {
				t.Fatalf("set %s = %q, want %q", tt.code, set.Name, tt.setName)
			}
			printing, ok := catalog.Global().CardBySetAndNumber(tt.code, tt.collectorNumber)
			if !ok || printing.Name != tt.cardName {
				t.Fatalf("printing %s:%s = %q, want %q", tt.code, tt.collectorNumber, printing.Name, tt.cardName)
			}
			if _, err := mage.CreateInstance(printing.Name, uuid.New()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
