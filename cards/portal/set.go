package portal

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed POR.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/portal/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("POR", "Portal", catalogData)
}
