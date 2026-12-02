package arabian

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed ARN.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/arabian/mtgish.jsonl"); err != nil {
		panic(err)
	}
	catalog.RegisterSet("ARN", "Arabian Nights", catalogData)
}
