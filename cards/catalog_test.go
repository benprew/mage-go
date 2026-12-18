package cards_test

import (
	"testing"

	_ "github.com/benprew/mage-go/cards"
	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage"
)

// uncataloged lists custom cards, which have no printed Oracle text, and
// cards missing from the embedded Scryfall data.
//
// XXX: Mathematics and Pia Nalaar, Consul of Revival need their sets' catalog
// data refetched with cmd/fetchcatalog.
var uncataloged = map[string]bool{
	"Modal Test Artifact":           true,
	"Wraithbloom Cultivator":        true,
	"Mathematics":                   true,
	"Pia Nalaar, Consul of Revival": true,
}

// Text interfaces read a card's Oracle text and printed characteristics
// from the catalog, so every registered card needs an entry.
func TestRegisteredCardsHaveCatalogEntries(t *testing.T) {
	for _, name := range mage.RegisteredCardNames() {
		if uncataloged[name] {
			continue
		}
		if len(catalog.Global().CardByName(name)) == 0 {
			t.Errorf("%s has no catalog entry", name)
		}
	}
}
