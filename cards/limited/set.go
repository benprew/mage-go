package limited

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.DefaultLoader.LoadJSONL(strings.NewReader(mtgishData), "cards/limited/mtgish.jsonl"); err != nil {
		panic(err)
	}
}
