package mtgish_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

const (
	countPattern   = `a|one|two|three|four|five|[0-9]+`
	counterPattern = `[+-][0-9]+/[+-][0-9]+|[a-z]+`
	colorPattern   = `white|blue|black|red|green|colorless`
)

var (
	oracleEntryCounters = regexp.MustCompile(`(?i)^.+ enters(?: the battlefield)? with (X|` + countPattern + `) (` + counterPattern + `) counters? on it\.$`)
	oraclePutCounters   = regexp.MustCompile(`(?i)\bput (` + countPattern + `) (` + counterPattern + `) counters? on (each |target |this |it\b|(?-i:\p{Lu})\p{L}*)`)
	oracleRemoveCounter = regexp.MustCompile(`(?i)^remove (` + countPattern + `) (` + counterPattern + `) counters? from .+$`)
	oraclePreventCombat = regexp.MustCompile(`(?i)^prevent all combat damage that would be dealt this turn\.$`)
	oracleOptionalPay   = regexp.MustCompile(`(?i)\byou may pay ((?:\{[a-z0-9/]+\})+)\. if you do, `)
	oracleCreateToken   = regexp.MustCompile(`(?i)\bcreate (` + countPattern + `) (?:(Food|Treasure)|(-?[0-9]+)/(-?[0-9]+) ((?:` + colorPattern + `)(?:(?:,? |,? and )(?:` + colorPattern + `))*) (?:(.+?) )?((?:artifact |enchantment )?creature)) tokens?(?: with ([a-z ,'-]+?))?(?: named ([^.\n]+))?[.\n]`)
)

func oracleCounterType(t *testing.T, name string) core.CounterType {
	t.Helper()
	for counter := range core.NumCounters {
		if strings.EqualFold(counter.String(), name) {
			return counter
		}
	}
	t.Skipf("Oracle audit has no counter type for %q", name)
	return 0
}

func checkOracleEntryCounters(t *testing.T, ability mage.Ability, match []string) {
	t.Helper()
	counter := oracleCounterType(t, match[2])
	if strings.EqualFold(match[1], "X") {
		entry, ok := ability.(*mage.EntersWithXCountersAbility)
		if !ok || entry.CounterType != counter {
			t.Errorf("entry ability %v does not match %q", ability, match[0])
		}
		return
	}
	entry, ok := ability.(*mage.EntersWithNCountersAbility)
	if !ok || entry.CounterType != counter || entry.Count != oracleCount(match[1]) {
		t.Errorf("entry ability %v does not match %q", ability, match[0])
	}
}

func checkOracleCounterEffects(t *testing.T, effects []mage.Effect, text string, targeted bool) {
	t.Helper()
	for _, match := range oraclePutCounters.FindAllStringSubmatch(text, -1) {
		counter := oracleCounterType(t, match[2])
		recipient := "it"
		switch strings.ToLower(match[3]) {
		case "each ":
			recipient = "each matching permanent"
		case "target ":
			recipient = "target"
		case "it":
			if targeted {
				recipient = "target"
			}
		}
		want := fmt.Sprintf("put %d %s counter(s) on %s", oracleCount(match[1]), counter, recipient)
		payment := oracleOptionalPay.FindStringSubmatch(text)
		index := slices.IndexFunc(effects, func(e mage.Effect) bool {
			return e.Text() == want || payment != nil && e.Text() == want+" if you "+payment[1]
		})
		if index == -1 {
			t.Errorf("missing %q for %q", want, match[0])
			return
		}
		effects = effects[index+1:]
	}
}

func checkOracleTokenEffects(t *testing.T, effects []mage.Effect, text string) {
	t.Helper()
	for _, match := range oracleCreateToken.FindAllStringSubmatch(text, -1) {
		index := slices.IndexFunc(effects, func(e mage.Effect) bool {
			return strings.HasPrefix(e.Text(), "create ")
		})
		if index == -1 {
			t.Errorf("missing token creation for %q", match[0])
			return
		}
		controller := &corpusPayingPlayer{BasePlayer: mage.NewBasePlayer("Controller"), accept: true}
		if payment := oracleOptionalPay.FindStringSubmatch(text); payment != nil {
			fundCorpusSpell(controller, core.ParseManaCost(payment[1]))
		}
		game := mage.NewGame(controller, mage.NewBasePlayer("Opponent"))
		if err := effects[index].Apply(mage.NewEffectContext(game, uuid.Nil(), controller.PlayerID(), nil)); err != nil {
			t.Fatal(err)
		}
		effects = effects[index+1:]
		tokens := game.FilterBattlefield(mage.ObjectFilter{})
		if want := oracleCount(match[1]); len(tokens) != want {
			t.Errorf("created %d tokens, want %d for %q", len(tokens), want, match[0])
		}
		for _, token := range tokens {
			if !token.IsToken || token.Card.Owner() != controller.PlayerID() || token.ControllerID() != controller.PlayerID() {
				t.Error("created token has the wrong owner or controller")
			}
			if match[2] != "" {
				checkOraclePredefinedToken(t, token, match[2])
			} else {
				checkOracleCreatureToken(t, game, token, match)
			}
		}
	}
}

func checkOraclePredefinedToken(t *testing.T, token *mage.Permanent, name string) {
	t.Helper()
	kind := core.AbilityActivated
	if name == "Treasure" {
		kind = core.AbilityMana
	}
	abilities := token.Card.Abilities()
	hasColor := slices.ContainsFunc(token.Colors(), func(color core.Color) bool { return color != core.Colorless })
	if token.Name() != name || !token.HasType(core.TypeArtifact) || token.HasType(core.TypeCreature) ||
		!token.HasSubType(name) || hasColor || len(abilities) != 1 || abilities[0].Type() != kind {
		t.Errorf("token characteristics do not match %s", name)
	}
}

func checkOracleCreatureToken(t *testing.T, game *mage.Game, token *mage.Permanent, match []string) {
	t.Helper()
	colors := make([]core.Color, 0, 5)
	for colorName := range strings.FieldsSeq(strings.ReplaceAll(match[5], ",", "")) {
		if colorName != "and" && colorName != "colorless" {
			color, err := core.ColorString(colorName)
			if err != nil {
				t.Fatal(err)
			}
			colors = append(colors, color)
		}
	}
	subtypes := strings.Fields(match[6])
	name := match[9]
	if name == "" {
		name = strings.TrimSpace(match[6] + " Token")
	}
	types := strings.Fields(match[7])
	colorsGot := token.Colors()
	slices.Sort(colorsGot)
	slices.Sort(colors)
	if token.Name() != name || !slices.Equal(colorsGot, colors) || !slices.Equal(token.SubTypes(), subtypes) ||
		!token.HasType(core.TypeCreature) || token.HasType(core.TypeArtifact) != slices.Contains(types, "artifact") ||
		token.HasType(core.TypeEnchantment) != slices.Contains(types, "enchantment") ||
		token.CurrentPower(game) != oracleCount(match[3]) || token.CurrentToughness(game) != oracleCount(match[4]) {
		t.Errorf("token characteristics do not match %q", match[0])
	}
	keywordText := strings.ReplaceAll(match[8], ", and ", " and ")
	keywordText = strings.ReplaceAll(keywordText, ", ", " and ")
	var numKeywords int
	for keyword := range strings.SplitSeq(keywordText, " and ") {
		if keyword == "" {
			continue
		}
		attr, ok := readExtendedOracleKeyword(keyword)
		if !ok || attr.keyword == 0 {
			t.Skipf("Oracle audit has no token keyword check for %q", keyword)
		}
		if !token.HasKeyword(attr.keyword) {
			t.Errorf("token lacks %s", keyword)
		}
		numKeywords++
	}
	if got := len(token.Card.Abilities()); got != numKeywords {
		t.Errorf("token has %d abilities, want %d", got, numKeywords)
	}
}
