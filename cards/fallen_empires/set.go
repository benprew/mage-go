package fallen_empires

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed FEM.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/fallen_empires/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("FEM", "Fallen Empires", catalogData)
}
