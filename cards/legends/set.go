package legends

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/catalog"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed LEG.json
var catalogData []byte

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.LoadJSONL(strings.NewReader(mtgishData), "cards/legends/mtgish.jsonl", mage.DefaultRegistry); err != nil {
		panic(err)
	}
	catalog.RegisterSet("LEG", "Legends", catalogData)
}
