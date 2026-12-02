package sixthedition

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed 6ED.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/sixthedition/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("6ED", "Classic Sixth Edition", catalogData)
}
