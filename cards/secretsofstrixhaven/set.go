package secretsofstrixhaven

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed SOS.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/secretsofstrixhaven/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("SOS", "Secrets of Strixhaven", catalogData)
}
