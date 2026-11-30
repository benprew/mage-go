package thedark

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed DRK.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.LoadJSONL(strings.NewReader(mtgishData), "cards/thedark/mtgish.jsonl", mage.DefaultRegistry); err != nil {
		panic(err)
	}
	catalog.RegisterSet("DRK", "The Dark", catalogData)
}
