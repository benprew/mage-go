package limited

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed LEA.json
var catalogData []byte

// Beta adds Volcanic Island, which this package also implements.
//
//go:embed LEB.json
var betaCatalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/limited/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("LEA", "Limited Edition Alpha", catalogData)
	catalog.RegisterSet("LEB", "Limited Edition Beta", betaCatalogData)
}
