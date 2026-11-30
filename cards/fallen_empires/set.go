package fallen_empires

import (
	_ "embed"
	"strings"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/mtgish"
)

//go:embed mtgish.jsonl
var mtgishData string

func init() {
	if err := mtgish.LoadJSONL(strings.NewReader(mtgishData), "cards/fallen_empires/mtgish.jsonl", mage.DefaultRegistry); err != nil {
		panic(err)
	}
}
