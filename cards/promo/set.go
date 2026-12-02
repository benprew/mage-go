package promo

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed PHPR.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/promo/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("PHPR", "HarperPrism Book Promos", catalogData)
}
