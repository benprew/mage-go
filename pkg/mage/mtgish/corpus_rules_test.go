package mtgish_test

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

var (
	oracleEnterTapped = regexp.MustCompile(`^(?:This .+|[A-Z].+) enters tapped\.$`)
	oracleWaiver      = regexp.MustCompile(`^Creatures with ([a-z]+walk) can be blocked as though they didn't have [a-z]+walk\.$`)
	oracleRampage     = regexp.MustCompile(`(?i)^rampage [0-9]+$`)
	oracleBoost       = regexp.MustCompile(`(?im)\bgets? ([+-][0-9]+)/([+-][0-9]+)( until end of turn)?(?: and (?:has|have|gains?) [a-z -]+)?\.$`)
	oracleGrant       = regexp.MustCompile(`(?im)\b(?:has|have|gains?) ([a-z -]+?)( until end of turn)?\.$`)
	oracleAnyMana     = regexp.MustCompile(`(?i)^add (one|two|three|four|five|[0-9]+) mana of any (?:one )?color\.$`)
	oracleDraw        = regexp.MustCompile(`(?im)^(?:target player draws|that player draws|you draw|draw) (an additional|a|one|two|three|four|five|[0-9]+) cards?\b`)
	oracleLife        = regexp.MustCompile(`(?i)\b(?:you )?gain ([0-9]+) life\b`)
	oracleDamageTo    = regexp.MustCompile(`(?i)\bdeals ([0-9]+) damage to (?:you|any target|target (?:attacking |tapped )?creature|target player|that player)(?:[.]| unless you pay )`)
	oracleDestroy     = regexp.MustCompile(`(?i)^destroy (?:all|target) [a-z ,'-]+\.(?: (?:It|They) can't be regenerated\.)?$`)
	oracleCounter     = regexp.MustCompile(`(?i)^counter target (?:[a-z]+ )?spell\.$`)
	oracleReturn      = regexp.MustCompile(`(?i)^return target [a-z -]+ (?:to its owner's hand|from your graveyard to your hand)\.$`)
	oracleUpkeep      = regexp.MustCompile(`^At the beginning of (?:your upkeep|each upkeep|each player's upkeep), (.+)$`)
	oracleEndStep     = regexp.MustCompile(`^At the beginning of (?:your|the|each) end step, (.+)$`)
	oracleEntry       = regexp.MustCompile(`^When(?:ever)? .+ enters(?: the battlefield)?, (.+)$`)
	oracleDeath       = regexp.MustCompile(`^When(?:ever)? .+ dies, (.+)$`)
	oracleCast        = regexp.MustCompile(`^Whenever (?:a player|an opponent|you) casts? an? (?:.+ )?spell(?: that's .*?)?, (.+)$`)
	oracleCircle      = regexp.MustCompile(`^The next time a (white|blue|black|red|green) source of your choice would deal damage to you this turn, prevent that damage\.$`)
)

func readExtendedOracleKeyword(text string) (oracleRule, bool) {
	lower := strings.ToLower(text)
	if attr, ok := oracleKeywords[lower]; ok {
		return oracleRule{kind: core.AbilityStatic, keyword: attr}, true
	}
	for attr, subtype := range core.LandwalkAttrs() {
		if lower == strings.ToLower(subtype)+"walk" {
			return oracleRule{kind: core.AbilityStatic, keyword: attr, text: text}, true
		}
	}
	if lower == "legendary landwalk" {
		return oracleRule{kind: core.AbilityStatic, keyword: core.LegendaryLandwalk, text: text}, true
	}
	if strings.HasPrefix(lower, "protection from ") {
		return oracleRule{kind: core.AbilityStatic, text: text}, true
	}
	if oracleRampage.MatchString(text) {
		return oracleRule{kind: core.AbilityTriggered, text: text}, true
	}
	return oracleRule{}, false
}

func readExtendedOracleRule(text string) (oracleRule, bool) {
	if condition, _, ok := strings.Cut(text, ", "); ok && strings.HasPrefix(condition, "When") {
		if strings.HasPrefix(condition, "Whenever one or more ") || strings.Contains(condition, " enters") && strings.Contains(condition, " or ") &&
			condition != "Whenever this creature or another creature you control enters" {
			return oracleRule{}, false
		}
	}
	if oracleEnterTapped.MatchString(text) {
		return oracleRule{kind: core.AbilityStatic, keyword: core.AttrEntersTapped, text: text}, true
	}
	if oracleEntryCounters.MatchString(text) {
		return oracleRule{kind: core.AbilityStatic, text: text}, true
	}
	if oracleWaiver.MatchString(text) {
		return oracleRule{kind: core.AbilityStatic, text: text}, true
	}
	if _, _, ok := oracleTriggerBody(text); ok {
		return oracleRule{kind: core.AbilityTriggered, text: text}, true
	}
	kind := core.AbilitySpell
	effect := text
	temporary := strings.Contains(strings.ToLower(text), "until end of turn")
	if _, actions, ok := splitOracleActivation(text); ok {
		effect = withoutOracleActivationRestriction(actions)
		kind = core.AbilityActivated
		first, _, _ := strings.Cut(effect, ". ")
		first = strings.TrimSuffix(first, ".") + "."
		if oracleAddMana.MatchString(first) || oracleAnyMana.MatchString(first) {
			kind = core.AbilityMana
		}
	} else if !temporary && oracleBoost.MatchString(text) {
		return oracleRule{kind: core.AbilityStatic, text: text}, true
	} else if grant := oracleGrant.FindStringSubmatch(text); grant != nil && !temporary {
		known := true
		for keyword := range strings.SplitSeq(grant[1], " and ") {
			_, ok := readExtendedOracleKeyword(keyword)
			known = known && ok
		}
		if known {
			return oracleRule{kind: core.AbilityStatic, text: text}, true
		}
	}
	recognized := isExtendedOracleAction(effect)
	if !recognized && kind == core.AbilityMana {
		recognized = true
	}
	return oracleRule{kind: kind, text: text}, recognized
}

func splitOracleActivation(text string) (string, string, bool) {
	cost, effect, ok := strings.Cut(text, ": ")
	return cost, effect, ok && (strings.HasPrefix(cost, "{") || strings.HasPrefix(cost, "Sacrifice ") ||
		oracleRemoveCounter.MatchString(cost) || oracleDiscard.MatchString(cost))
}

func oracleTriggerBody(text string) (core.EventType, string, bool) {
	for _, trigger := range []struct {
		pattern *regexp.Regexp
		event   core.EventType
	}{
		{oracleEntry, core.EvtZoneChange}, {oracleDeath, core.EvtZoneChange},
		{oracleCast, core.EvtSpellCast}, {oracleUpkeep, core.EvtUpkeep},
		{oracleDrawStep, core.EvtDrawStep}, {oracleEndStep, core.EvtEndStep},
	} {
		if parts := trigger.pattern.FindStringSubmatch(text); parts != nil && isExtendedOracleAction(parts[len(parts)-1]) {
			return trigger.event, parts[len(parts)-1], true
		}
	}
	return 0, "", false
}

func isExtendedOracleAction(text string) bool {
	for _, pattern := range []*regexp.Regexp{
		oracleAddMana, oracleAnyMana, oracleBoost, oracleGrant, oracleDraw, oracleLife,
		oracleDamageTo, oracleDestroy, oracleCounter, oracleReturn, oracleCircle,
		oraclePutCounters, oracleCreateToken, oraclePreventCombat, oracleDiscard, oracleTap, oracleCounterPayment,
	} {
		if pattern.MatchString(text) {
			return true
		}
	}
	lower := strings.ToLower(text)
	return strings.HasPrefix(lower, "regenerate ") || strings.HasPrefix(lower, "sacrifice this ") ||
		strings.HasPrefix(lower, "sacrifice ") && strings.Contains(lower, " unless you pay ") || lower == "counter it." ||
		strings.HasPrefix(lower, "you may pay ") && strings.Contains(lower, ". if you do, ") ||
		strings.HasPrefix(lower, "target player loses ") || strings.HasPrefix(lower, "you lose ")
}

func checkExtendedCorpusCard(t *testing.T, g *mage.Game, card *mage.Card, rules []oracleRule, enchant string) {
	t.Helper()
	if enchant != "" {
		checkOracleEnchant(t, g, card, enchant)
	}
	for i, ability := range card.Abilities() {
		rule := rules[i]
		if got := ability.Type(); got != rule.kind {
			t.Fatalf("ability %d has type %v, want %v for %q", i, got, rule.kind, rule.text)
		}
		if rule.keyword != 0 {
			if mage.AbilityAttribute(ability) != rule.keyword || rule.keyword != core.AttrEntersTapped && !card.HasKeyword(rule.keyword) {
				t.Errorf("ability %d lacks %v", i, rule.keyword)
			}
			continue
		}
		switch rule.kind {
		case core.AbilityStatic:
			checkOracleStatic(t, ability, rule.text)
		case core.AbilityTriggered:
			trigger, ok := ability.(*mage.GenericTriggered)
			if !ok {
				t.Fatalf("expected a triggered ability for %q", rule.text)
			}
			if event, body, ok := oracleTriggerBody(rule.text); ok {
				if !trigger.CheckEventType(event) {
					t.Errorf("trigger does not check the event in %q", rule.text)
				}
				checkOracleEffects(t, trigger.Effects(), trigger.Targets(), body, rule)
				if action, payment, ok := strings.Cut(body, " unless you pay "); ok && event == core.EvtUpkeep {
					checkOracleUpkeepPayment(t, card, action, strings.TrimSuffix(payment, "."))
				}
				if draw := oracleDrawStep.FindStringSubmatch(rule.text); event == core.EvtDrawStep && draw != nil && oracleDraw.MatchString(body) {
					checkOracleDrawCondition(t, card, draw[1] == "tapped")
				}
			} else if oracleRampage.MatchString(rule.text) {
				if !trigger.CheckEventType(core.EvtBlockersDecl) || !slices.ContainsFunc(trigger.Effects(), func(e mage.Effect) bool {
					return strings.EqualFold(e.Text(), rule.text)
				}) {
					t.Errorf("missing %s trigger", rule.text)
				}
			}
		default:
			if action, ok := ability.(*mage.ActionDefinition); ok {
				body := rule.text
				var costText string
				if cost, effect, ok := splitOracleActivation(rule.text); ok {
					checkOracleActivationCost(t, cost, action.Costs())
					checkOracleActivationWindow(t, card, action, cost, effect)
					costText = cost
					body = withoutOracleActivationRestriction(effect)
				}
				checkOracleEffects(t, action.Effects(), action.Targets(), body, rule)
				if rule.kind == core.AbilityMana {
					checkOracleManaAction(t, card, i, body, rule.mana, action.Costs(), costText)
				}
			}
		}
	}
}

type corpusPayingPlayer struct {
	*mage.BasePlayer
	accept bool
}

func (p *corpusPayingPlayer) ChooseMayAbility(string) bool { return p.accept }

func checkOracleUpkeepPayment(t *testing.T, card *mage.Card, action, payment string) {
	t.Helper()
	if payment == "" || !corpusManaCost.MatchString(payment) {
		t.Skipf("Oracle audit has no check for upkeep cost %q", payment)
	}
	for _, pay := range []bool{false, true} {
		a := &corpusPayingPlayer{BasePlayer: mage.NewBasePlayer("Controller"), accept: pay}
		b := mage.NewBasePlayer("Opponent")
		g := mage.NewGame(a, b)
		source := g.PutOnBattlefield(card.Definition().NewInstance(a.PlayerID()), a.PlayerID())
		cost := core.ParseManaCost(payment)
		fundCorpusSpell(a, cost)
		g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: b.PlayerID()})
		g.PutTriggersOnStack()
		if g.StackSize() != 0 {
			t.Fatal("upkeep ability triggered during opponent's upkeep")
		}
		g.FireEvent(core.GameEvent{Type: core.EvtUpkeep, PlayerID: a.PlayerID()})
		g.PutTriggersOnStack()
		g.ResolveStack()
		if strings.HasPrefix(strings.ToLower(action), "sacrifice ") {
			if (g.FindPermanent(source.ID()) != nil) != pay {
				t.Errorf("wrong sacrifice decision with payment accepted = %t", pay)
			}
		} else if damage := oracleDamageTo.FindStringSubmatch(action + "."); damage != nil {
			want := 20
			if !pay {
				want -= oracleCount(damage[1])
			}
			if a.Life() != want {
				t.Errorf("life = %d, want %d", a.Life(), want)
			}
		} else {
			t.Skipf("Oracle audit has no check for unpaid upkeep action %q", action)
		}
		if want := cost.CMC(); pay && a.ManaPool().TotalMana() != 0 || !pay && a.ManaPool().TotalMana() != want {
			t.Errorf("wrong mana payment with payment accepted = %t", pay)
		}
	}
}

func checkOracleManaAction(t *testing.T, card *mage.Card, index int, effect string, fixed []core.Color, costs []mage.Cost, costText string) {
	t.Helper()
	var choice int
	first, _, _ := strings.Cut(effect, ". ")
	first = strings.TrimSuffix(first, ".") + "."
	switch {
	case len(fixed) != 0:
	case oracleAddMana.MatchString(first):
		symbols := oracleAddMana.FindStringSubmatch(first)[1]
		for i := 1; i < len(symbols); i += 3 {
			fixed = append(fixed, core.Color(strings.IndexByte("CWUBRG", symbols[i])))
		}
	case oracleAnyMana.MatchString(first):
		choice = oracleCount(oracleAnyMana.FindStringSubmatch(first)[1])
	default:
		t.Skipf("Oracle audit has no check for mana effect %q", effect)
	}
	a := mage.NewBasePlayer("Controller")
	g := mage.NewGame(a, mage.NewBasePlayer("Opponent"))
	source := g.PutOnBattlefield(card.Definition().NewInstance(a.PlayerID()), a.PlayerID())
	g.UntapPermanent(source)
	source.RevokeBaseAttr(core.AttrSummonSick)
	g.PutTriggersOnStack()
	stackSize := g.StackSize()
	for _, cost := range costs {
		if mana, ok := cost.(*mage.ManaCostPayment); ok {
			fundCorpusSpell(a, mana.MC)
		}
	}
	for part := range strings.SplitSeq(costText, ", ") {
		if match := oracleRemoveCounter.FindStringSubmatch(part); match != nil {
			g.AddCountersWithReplacement(source, oracleCounterType(t, match[2]), oracleCount(match[1]), uuid.Nil(), false)
		}
		if match := oracleDiscard.FindStringSubmatch(part); match != nil {
			for range oracleCount(match[1]) {
				a.AddToHand(mage.NewLand("Discard Land"))
			}
		}
	}
	if err := g.ActivateAbilityByIndex(a.PlayerID(), source.ID(), index, nil); err != nil {
		t.Fatal(err)
	}
	if g.StackSize() != stackSize {
		t.Fatal("mana ability used the stack")
	}
	if choice == 0 {
		checkCorpusMana(t, a, fixed)
		return
	}
	if a.ManaPool().TotalMana() != choice || !slices.ContainsFunc(core.Colors(), func(c core.Color) bool {
		return a.ManaPool().Count(c) == choice
	}) {
		t.Errorf("expected %d mana of a single chosen color", choice)
	}
}

func checkOracleEnchant(t *testing.T, g *mage.Game, card *mage.Card, text string) {
	t.Helper()
	want, err := core.CardTypeString(text)
	if err != nil || !slices.Contains([]core.CardType{core.TypeLand, core.TypeCreature, core.TypeArtifact, core.TypeEnchantment}, want) {
		t.Skipf("Oracle audit has no enchant check for %q", text)
	}
	targets := card.CastTargets()
	if len(targets) != 1 {
		t.Fatal("Aura requires one cast target")
	}
	choices := []struct {
		kind core.CardType
		card *mage.Card
	}{
		{core.TypeCreature, mage.NewCreature("Creature", "{1}", 1, 1)},
		{core.TypeArtifact, mage.NewArtifact("Artifact", "{1}")},
		{core.TypeEnchantment, mage.NewEnchantment("Enchantment", "{1}")},
		{core.TypeLand, mage.NewLand("Land")},
	}
	for _, choice := range choices {
		g.PutOnBattlefield(choice.card, card.Owner())
	}
	possible := mage.PossibleTargets(targets[0], card.Owner(), card, g, mage.TargetingContext{})
	for _, choice := range choices {
		if slices.Contains(possible, choice.card.ID()) != (choice.kind == want) {
			t.Errorf("enchant %s has the wrong restriction for %s", text, choice.kind)
		}
	}
}

func checkOracleStatic(t *testing.T, ability mage.Ability, text string) {
	t.Helper()
	if match := oracleEntryCounters.FindStringSubmatch(text); match != nil {
		checkOracleEntryCounters(t, ability, match)
		return
	}
	if quality, ok := strings.CutPrefix(strings.ToLower(text), "protection from "); ok {
		protection, ok := ability.(*mage.ProtectionAbility)
		if !ok {
			t.Fatalf("expected protection for %q", text)
		}
		var colors []core.Color
		for part := range strings.SplitSeq(quality, " and from ") {
			if c, err := core.ColorString(part); err == nil {
				colors = append(colors, c)
			}
		}
		if len(colors) > 0 && !slices.Equal(protection.FromColors, colors) {
			t.Errorf("protection colors = %v, want %v", protection.FromColors, colors)
		}
		if quality == "zombies" && !protection.Blocks(mage.NewCreature("Zombie", "{B}", 1, 1, mage.WithSubTypes("Zombie"))) {
			t.Error("protection does not match the Zombie subtype")
		}
		return
	}
	static, ok := ability.(*mage.StaticAbilityHolder)
	if !ok {
		t.Fatalf("expected continuous effects for %q", text)
	}
	if oracleBoost.MatchString(text) && !slices.ContainsFunc(static.Effects, func(e mage.ContinuousEffect) bool { return e.GetLayer() == core.LayerPT }) {
		t.Errorf("missing a power and toughness effect for %q", text)
	}
	if (oracleWaiver.MatchString(text) || oracleGrant.MatchString(text)) &&
		!slices.ContainsFunc(static.Effects, func(e mage.ContinuousEffect) bool { return e.GetLayer() == core.LayerAbility }) {
		t.Errorf("missing an ability effect for %q", text)
	}
}

func checkOracleActivationCost(t *testing.T, text string, costs []mage.Cost) {
	t.Helper()
	var mana, remove, discard string
	var tap, sacrifice bool
	for part := range strings.SplitSeq(text, ", ") {
		switch {
		case part == "{T}":
			tap = true
		case strings.HasPrefix(part, "Sacrifice "):
			sacrifice = true
		case oracleRemoveCounter.MatchString(part):
			match := oracleRemoveCounter.FindStringSubmatch(part)
			remove = fmt.Sprintf("Remove %d %s counter(s)", oracleCount(match[1]), oracleCounterType(t, match[2]))
		case oracleDiscard.MatchString(part):
			count := oracleCount(oracleDiscard.FindStringSubmatch(part)[1])
			discard = "Discard a card"
			if count != 1 {
				discard = fmt.Sprintf("Discard %d cards", count)
			}
		case part != "" && corpusManaCost.MatchString(part):
			mana += part
		default:
			t.Skipf("Oracle audit has no check for activation cost %q", text)
		}
	}
	for _, cost := range costs {
		switch typed := cost.(type) {
		case *mage.ManaCostPayment:
			if mana == "" || !reflect.DeepEqual(typed.MC, core.ParseManaCost(mana)) {
				t.Errorf("mana payment = %v, want %s", typed.MC, mana)
			}
			mana = ""
		default:
			switch cost.Text() {
			case "{T}":
				tap = false
			case "Sacrifice ~":
				sacrifice = false
			case remove:
				remove = ""
			case discard:
				discard = ""
			default:
				t.Errorf("unexpected activation cost %q", cost.Text())
			}
		}
	}
	if mana != "" || remove != "" || discard != "" || tap || sacrifice || len(costs) != len(strings.Split(text, ", ")) {
		t.Errorf("activation costs do not match %q", text)
	}
}

func checkOracleEffects(t *testing.T, effects []mage.Effect, targets []mage.Target, text string, rule oracleRule) {
	t.Helper()
	lower := strings.ToLower(text)
	wantTarget := strings.Contains(lower, "target ") || strings.Contains(lower, "any target.")
	if rule.text == "" {
		wantTarget = rule.damage > 0
	}
	if wantTarget != (len(targets) == 1) || len(targets) > 1 {
		t.Errorf("target count %d does not match %q", len(targets), text)
	}
	properties := make([]mage.EffectProperties, len(effects))
	for i, effect := range effects {
		properties[i] = effect.Properties()
	}
	if m := oracleBoost.FindStringSubmatch(text); m != nil {
		power, toughness := oracleCount(m[1]), oracleCount(m[2])
		if !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.PowerBoost == power && p.ToughnessBoost == toughness }) {
			t.Errorf("missing adjustment %s/%s", m[1], m[2])
		}
	}
	if m := oracleGrant.FindStringSubmatch(text); m != nil && m[2] != "" {
		keyword, ok := readExtendedOracleKeyword(m[1])
		if ok && !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.GrantedKeyword == keyword.keyword }) {
			t.Errorf("missing grant of %s", m[1])
		}
	}
	if m := oracleDraw.FindStringSubmatch(text); m != nil {
		if !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.DrawCount == oracleCount(m[1]) }) {
			t.Errorf("missing draw of %s", m[1])
		}
	}
	damage := rule.damage
	if m := oracleDamageTo.FindStringSubmatch(text); m != nil {
		damage = oracleCount(m[1])
	}
	if damage > 0 && !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool {
		if p.DamageValue == nil {
			return false
		}
		amount, fixed := mage.StaticInt(p.DamageValue)
		return fixed && amount == damage
	}) {
		t.Errorf("missing %d damage", damage)
	}
	if m := oracleLife.FindStringSubmatch(text); m != nil {
		if !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.LifeGain == oracleCount(m[1]) }) {
			t.Errorf("missing gain of %s life", m[1])
		}
	}
	if strings.HasPrefix(text, "Regenerate ") && !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.Regenerates }) {
		t.Error("missing regeneration")
	}
	if line, _, _ := strings.Cut(text, "\n"); oracleDestroy.MatchString(line) {
		noRegen := strings.Contains(line, "can't be regenerated")
		mass := strings.HasPrefix(strings.ToLower(line), "destroy all ")
		if !slices.ContainsFunc(effects, func(e mage.Effect) bool {
			p := e.Properties()
			return e.Text() == "destroy" && p.Mass == mass && p.Destroys != noRegen
		}) {
			t.Errorf("destruction does not match %q", line)
		}
	}
	if line, _, _ := strings.Cut(text, "\n"); oracleCounter.MatchString(line) {
		if len(targets) == 1 {
			if _, ok := targets[0].(*mage.SpellOnStackTarget); !ok {
				t.Errorf("counterspell target is %T", targets[0])
			}
		}
		if !slices.ContainsFunc(effects, func(e mage.Effect) bool { return e.Text() == "counter target spell" }) {
			t.Error("missing counter effect")
		}
	}
	if payment := oracleCounterPayment.FindStringSubmatch(text); payment != nil {
		checkOracleCounterPayment(t, effects, payment[1], len(targets) > 0)
	}
	if lower == "counter it." && !slices.ContainsFunc(effects, func(e mage.Effect) bool { return e.Text() == "counter that spell" }) {
		t.Error("missing counter for the triggering spell")
	}
	if oracleTap.MatchString(text) && !slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.Taps }) {
		t.Error("missing tap effect")
	}
	if discard := oracleDiscard.FindStringSubmatch(text); discard != nil {
		expected := fmt.Sprintf("discards %d card(s)%s", oracleCount(discard[1]), strings.ToLower(discard[2]))
		if !slices.ContainsFunc(effects, func(e mage.Effect) bool { return strings.Contains(e.Text(), expected) }) {
			t.Errorf("missing discard effect for %q", discard[0])
		}
	}
	if strings.HasPrefix(lower, "sacrifice this ") && !strings.Contains(lower, " unless ") &&
		!slices.ContainsFunc(properties, func(p mage.EffectProperties) bool { return p.SacrificesSource }) {
		t.Error("missing source sacrifice")
	}
	if m := oracleCircle.FindStringSubmatch(text); m != nil && !slices.ContainsFunc(effects, func(e mage.Effect) bool {
		return strings.Contains(strings.ToLower(e.Text()), "chosen "+m[1]+" source")
	}) {
		t.Errorf("missing chosen %s source prevention", m[1])
	}
	if oraclePreventCombat.MatchString(text) && !slices.ContainsFunc(effects, func(e mage.Effect) bool {
		return e.Text() == "prevent all combat damage that would be dealt this turn"
	}) {
		t.Error("missing combat damage prevention")
	}
	checkOracleCounterEffects(t, effects, text, len(targets) > 0)
	checkOracleTokenEffects(t, effects, text)
}

func oracleCount(text string) int {
	switch strings.ToLower(text) {
	case "a", "an additional", "one":
		return 1
	case "two":
		return 2
	case "three":
		return 3
	case "four":
		return 4
	case "five":
		return 5
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		panic("invalid Oracle count: " + text)
	}
	return n
}
