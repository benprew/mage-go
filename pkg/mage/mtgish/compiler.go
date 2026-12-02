// Package mtgish compiles mtgish JSON rules into engine card definitions.
package mtgish

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// Compile validates all card rules before it returns a shared definition.
// Unsupported rules and fields cause an error with the card name and source path.
func Compile(card MtgishCard) (*mage.CardDefinition, error) {
	spec, err := card.ToCardDefinitionSpec()
	if err != nil {
		return nil, err
	}
	hasSpellActions := false
	spellSacrificed := false
	spellExtraX := false
	for i, raw := range card.Rules {
		ability, err := compileRule(raw, indexPath("/Rules", i), hasSpellActions, &spellSacrificed, &spellExtraX, &spec)
		if err != nil {
			return nil, withCard(err, card.Name)
		}
		if ability != nil {
			spec.Abilities = append(spec.Abilities, ability)
			hasSpellActions = hasSpellActions || ability.Type() == core.AbilitySpell
		}
	}
	if isAura(&spec) && len(spec.CastTargets) == 0 {
		return nil, withCard(diagnostic("/Rules", InvalidInput, "_Rule", "EnchantPermanent", "an Aura requires an enchant restriction"), card.Name)
	}
	if slices.Contains(spec.TypeLine.CardTypes, core.TypeLand) {
		seen := make(map[core.Color]bool)
		for _, subtype := range spec.TypeLine.SubTypes {
			color, ok := basicLandColors[subtype]
			if ok && !seen[color] {
				spec.Abilities = append(spec.Abilities, mage.NewManaAbility(color))
				seen[color] = true
			}
		}
	}
	definition, err := mage.NewCardDefinition(spec)
	if err != nil {
		return nil, withCard(err, card.Name)
	}
	return definition, nil
}

type taggedNode struct {
	Family string
	Tag    string
	Args   json.RawMessage
	path   string
}

func decodeTaggedNode(raw json.RawMessage, family, path string) (taggedNode, error) {
	fields, err := objectFields(raw, path)
	if err != nil {
		return taggedNode{}, err
	}
	node := taggedNode{Family: family, Args: fields["args"], path: path}
	tagErr := decodeValue(fields[family], pointerPath(path, family), &node.Tag)
	if err := checkFields(fields, path, family, "args"); err != nil {
		return taggedNode{}, withNode(err, node)
	}
	if tagErr != nil {
		return taggedNode{}, withNode(tagErr, node)
	}
	if node.Tag == "" {
		return taggedNode{}, diagnostic(pointerPath(path, family), InvalidInput, family, "", "expected a nonempty tag")
	}
	return node, nil
}

func withNode(err error, node taggedNode) error {
	if source, ok := errors.AsType[*CompileError](err); ok {
		result := *source
		result.Family, result.Tag = node.Family, node.Tag
		return &result
	}
	return err
}

func (n taggedNode) argsPath() string {
	return pointerPath(n.path, "args")
}

func (n taggedNode) argPath(index int) string {
	return indexPath(n.argsPath(), index)
}

func (n taggedNode) errorAt(path string, code DiagnosticCode, message string) error {
	return diagnostic(path, code, n.Family, n.Tag, message)
}

func (n taggedNode) unsupported() error {
	return n.errorAt(n.path, UnsupportedConstruct, fmt.Sprintf("unsupported %s tag %q", n.Family, n.Tag))
}

func (n taggedNode) requireArgs() error {
	if len(n.Args) == 0 || isNull(n.Args) {
		return n.errorAt(n.argsPath(), InvalidInput, "required value is missing or null")
	}
	return nil
}

func (n taggedNode) rejectArgs() error {
	if len(n.Args) != 0 {
		return n.errorAt(n.argsPath(), InvalidInput, "tag does not accept args")
	}
	return nil
}

func (n taggedNode) decodeArgs(value any) error {
	if err := decodeValue(n.Args, n.argsPath(), value); err != nil {
		return withNode(err, n)
	}
	return nil
}

func (n taggedNode) stringArg() (string, error) {
	var value string
	if err := n.decodeArgs(&value); err != nil {
		return "", err
	}
	if value == "" {
		return "", n.errorAt(n.argsPath(), InvalidInput, "expected a nonempty string")
	}
	return value, nil
}

func (n taggedNode) integerArg() (int, error) {
	var value int32
	err := n.decodeArgs(&value)
	return int(value), err
}

func (n taggedNode) nonemptyArgs(message string) ([]json.RawMessage, error) {
	var args []json.RawMessage
	if err := n.decodeArgs(&args); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, n.errorAt(n.argsPath(), InvalidInput, message)
	}
	return args, nil
}

func (n taggedNode) tuple(size int) ([]json.RawMessage, error) {
	var args []json.RawMessage
	if err := n.decodeArgs(&args); err != nil {
		return nil, err
	}
	if len(args) != size {
		return nil, n.errorAt(n.argsPath(), InvalidInput, fmt.Sprintf("expected %d arguments, got %d", size, len(args)))
	}
	return args, nil
}

func (n taggedNode) singleChild(family string) (taggedNode, error) {
	args, err := n.tuple(1)
	if err != nil {
		return taggedNode{}, err
	}
	return decodeTaggedNode(args[0], family, n.argPath(0))
}

func (n taggedNode) singleListItem(raw json.RawMessage, path, message string) (json.RawMessage, error) {
	var items []json.RawMessage
	if err := decodeValue(raw, path, &items); err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, n.errorAt(path, UnsupportedConstruct, message)
	}
	return items[0], nil
}

func expectTag(raw json.RawMessage, family, tag, path string) (taggedNode, error) {
	node, err := decodeTaggedNode(raw, family, path)
	if err != nil {
		return taggedNode{}, err
	}
	if node.Tag != tag {
		return taggedNode{}, node.unsupported()
	}
	return node, nil
}

func requireNullaryTag(raw json.RawMessage, family, tag, path string) error {
	node, err := expectTag(raw, family, tag, path)
	if err != nil {
		return err
	}
	return node.rejectArgs()
}

func compileRule(raw json.RawMessage, path string, hasSpellActions bool, spellSacrificed, spellExtraX *bool, spec *mage.CardDefinitionSpec) (mage.Ability, error) {
	if err := validateJSONDepth(raw, path, 2); err != nil {
		return nil, err
	}
	node, err := decodeTaggedNode(raw, "_Rule", path)
	if err != nil {
		return nil, err
	}
	if keyword, ok := keywords[node.Tag]; ok {
		if len(node.Args) != 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "keyword does not accept args")
		}
		return mage.NewAttributeAbility(keyword), nil
	}

	switch node.Tag {
	case "Landwalk":
		attr, err := compileLandwalk(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		return mage.NewAttributeAbility(attr), nil
	case "Protection":
		return compileProtection(node.Args, node.argsPath())
	case "Rampage":
		amount, err := node.integerArg()
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "rampage requires a positive amount")
		}
		return mage.RampageTrigger(amount), nil
	case "Flanking":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.FlankingTrigger(), nil
	case "CumulativeUpkeep":
		return compileCumulativeUpkeep(node)
	case "PlayerEffect":
		return compilePlayerEffectRule(node, false)
	case "EachPlayerEffect":
		return compilePlayerEffectRule(node, true)
	case "PermanentRuleEffect":
		return compilePermanentRuleEffect(node, spec)
	case "EachPermanentRuleEffect":
		return compileEachPermanentRuleEffect(node)
	case "If":
		return compileConditionalStaticRule(node, spec)
	case "FromGraveyard":
		inner, err := decodeTaggedNode(node.Args, "_Rule", node.argsPath())
		if err != nil {
			return nil, err
		}
		if inner.Tag != "Activated" && inner.Tag != "ActivatedWithModifiers" {
			return nil, inner.unsupported()
		}
		return compileActivatedRuleWithZone(inner, false, true)
	case "TriggerA", "TriggerI":
		return compileTriggerRule(node, isAura(spec))
	case "EnchantPermanent":
		return nil, compileEnchant(node, spec)
	case "PermanentLayerEffect":
		return compileStaticLayers(node, spec, true)
	case "EachPermanentLayerEffect":
		return compileStaticLayers(node, spec, false)
	case "SpellActions":
		if hasSpellActions {
			return nil, node.errorAt(path, UnsupportedConstruct, "multiple SpellActions sections")
		}
		if err := node.requireArgs(); err != nil {
			return nil, err
		}
		return compileActionDefinition(node.Args, node.argsPath(), mage.ActionSpell, nil, compileScope{
			spell:          true,
			hasX:           spec.ManaCost.HasX || *spellExtraX,
			sacrificedCost: *spellSacrificed,
		})
	case "CastEffect":
		return nil, compileCastEffect(node, spellSacrificed, spellExtraX, spec)
	case "Buyback":
		return nil, compileBuyback(node, spec)
	case "Activated", "ActivatedWithModifiers":
		return compileActivatedRule(node, isAura(spec))
	case "AsPermanentEnters":
		return compileEntryReplacement(node, spec.ManaCost.HasX)
	case "ReplaceWouldEnter":
		return compileGlobalEntryReplacement(node)
	case "CDA_Power":
		val, err := compileValueSource(node.Args, node.argsPath(), compileScope{})
		if err != nil {
			return nil, err
		}
		spec.PowerStar = true
		return mage.StaticAbility(mage.SetSourceBasePower(val)), nil
	case "CDA_Toughness":
		val, err := compileValueSource(node.Args, node.argsPath(), compileScope{})
		if err != nil {
			return nil, err
		}
		spec.ToughnessStar = true
		return mage.StaticAbility(mage.SetSourceBaseToughness(val)), nil
	default:
		return nil, node.errorAt(path, UnsupportedConstruct, fmt.Sprintf("unsupported rule %q", node.Tag))
	}
}

func compileCastEffect(node taggedNode, spellSacrificed, spellExtraX *bool, spec *mage.CardDefinitionSpec) error {
	effect, err := decodeTaggedNode(node.Args, "_CastEffect", node.argsPath())
	if err != nil {
		return err
	}
	switch effect.Tag {
	case "AdditionalCastingCost", "AdditionalCastingCostX":
		scope := compileScope{spell: true, allowXCost: effect.Tag == "AdditionalCastingCostX"}
		costs, err := compileCostsWithScope(effect.Args, effect.argsPath(), &scope)
		if err != nil {
			return err
		}
		if scope.sacrificedCost {
			*spellSacrificed = true
		}
		if scope.hasX {
			*spellExtraX = true
		}
		spec.AdditionalCosts = append(spec.AdditionalCosts, costs...)
		return nil
	case "CantBeCastUnless":
		if spec.CastCondition != nil {
			return effect.errorAt(effect.path, UnsupportedConstruct, "multiple cast conditions")
		}
		cond, err := compileCondition(effect.Args, effect.argsPath(), compileScope{spell: true})
		if err != nil {
			return err
		}
		spec.CastCondition = cond
		return nil
	case "MayCastAsThoughItHadFlashWithSpecialAction":
		if err := validateFlashSacrificeAction(effect); err != nil {
			return err
		}
		spec.FlashSacrifice = true
		return nil
	default:
		return effect.unsupported()
	}
}

func validateFlashSacrificeAction(effect taggedNode) error {
	rawAction, err := effect.singleListItem(effect.Args, effect.argsPath(), "expected one flash special action")
	if err != nil {
		return withNode(err, effect)
	}
	ft, err := expectTag(rawAction, "_Action", "CreateFutureTrigger", indexPath(effect.argsPath(), 0))
	if err != nil {
		return err
	}
	ftArgs, err := ft.tuple(2)
	if err != nil {
		return err
	}
	if err := requireNullaryTag(ftArgs[0], "_FutureTrigger", "AtTheBeginningOfTheNextCleanupStep", ft.argPath(0)); err != nil {
		return err
	}
	al, err := expectTag(ftArgs[1], "_Actions", "ActionList", ft.argPath(1))
	if err != nil {
		return err
	}
	rawSac, err := al.singleListItem(al.Args, al.argsPath(), "expected one cleanup action")
	if err != nil {
		return withNode(err, al)
	}
	pa, err := expectTag(rawSac, "_Action", "PlayerAction", indexPath(al.argsPath(), 0))
	if err != nil {
		return err
	}
	paArgs, err := pa.tuple(2)
	if err != nil {
		return err
	}
	ctrl, err := expectTag(paArgs[0], "_Player", "ControllerOfPermanent", pa.argPath(0))
	if err != nil {
		return err
	}
	if err := requireNullaryTag(ctrl.Args, "_Permanent", "ThePermanentThisSpellBecame", ctrl.argsPath()); err != nil {
		return err
	}
	sac, err := expectTag(paArgs[1], "_Action", "SacrificePermanent", pa.argPath(1))
	if err != nil {
		return err
	}
	return requireNullaryTag(sac.Args, "_Permanent", "ThePermanentThisSpellBecame", sac.argsPath())
}

func compileConditionalStaticRule(node taggedNode, spec *mage.CardDefinitionSpec) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	cond, err := compileCondition(args[0], node.argPath(0), compileScope{aura: isAura(spec)})
	if err != nil {
		return nil, err
	}
	rulesPath := node.argPath(1)
	var rawRules []json.RawMessage
	if err := decodeValue(args[1], rulesPath, &rawRules); err != nil {
		return nil, withNode(err, node)
	}
	if len(rawRules) == 0 {
		return nil, node.errorAt(rulesPath, InvalidInput, "expected at least one conditional rule")
	}
	var wrapped []mage.ContinuousEffect
	for i, raw := range rawRules {
		sub, err := decodeTaggedNode(raw, "_Rule", indexPath(rulesPath, i))
		if err != nil {
			return nil, err
		}
		var ability mage.Ability
		switch sub.Tag {
		case "PermanentRuleEffect":
			ability, err = compilePermanentRuleEffect(sub, spec)
		case "EachPermanentRuleEffect":
			ability, err = compileEachPermanentRuleEffect(sub)
		case "PermanentLayerEffect":
			ability, err = compileStaticLayers(sub, spec, true)
		case "EachPermanentLayerEffect":
			ability, err = compileStaticLayers(sub, spec, false)
		case "PlayerEffect":
			ability, err = compilePlayerEffectRule(sub, false)
		case "EachPlayerEffect":
			ability, err = compilePlayerEffectRule(sub, true)
		default:
			if kw, ok := keywords[sub.Tag]; ok {
				if err := sub.rejectArgs(); err != nil {
					return nil, err
				}
				wrapped = append(wrapped, mage.ConditionalContinuousEffect(cond, mage.SourceGrantAttr(kw)))
				continue
			}
			return nil, sub.unsupported()
		}
		if err != nil {
			return nil, err
		}
		switch ab := ability.(type) {
		case *mage.StaticAbilityHolder:
			for _, eff := range ab.Effects {
				wrapped = append(wrapped, mage.ConditionalContinuousEffect(cond, eff))
			}
		case *mage.AttributeAbility:
			wrapped = append(wrapped, mage.ConditionalContinuousEffect(cond, mage.SourceGrantAttr(ab.Attribute())))
		default:
			return nil, sub.unsupported()
		}
	}
	return mage.StaticAbility(wrapped...), nil
}

func compileGlobalEntryReplacement(node taggedNode) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	event, err := expectTag(args[0], "_ReplacableEventWouldEnter", "APermanentWouldEnterTheBattlefield", node.argPath(0))
	if err != nil {
		return nil, err
	}
	filter, err := compileObjectFilter(event.Args, "_Permanents", event.argsPath(), compileScope{})
	if err != nil {
		return nil, err
	}
	replPath := node.argPath(1)
	rawRepl, err := node.singleListItem(args[1], replPath, "expected one entry replacement")
	if err != nil {
		return nil, withNode(err, node)
	}
	if err := requireNullaryTag(rawRepl, "_ReplacementActionWouldEnter", "EntersTapped", indexPath(replPath, 0)); err != nil {
		return nil, err
	}
	return mage.StaticAbility(mage.MatchingPermanentsEnterTapped(filter)), nil
}

func compileBuyback(node taggedNode, spec *mage.CardDefinitionSpec) error {
	if !slices.Contains(spec.TypeLine.CardTypes, core.TypeInstant) && !slices.Contains(spec.TypeLine.CardTypes, core.TypeSorcery) {
		return node.errorAt(node.path, InvalidInput, "buyback requires an instant or sorcery")
	}
	costs, err := compileCosts(node.Args, node.argsPath(), compileScope{spell: true})
	if err != nil {
		return err
	}
	spec.AdditionalCosts = append(spec.AdditionalCosts, mage.BuybackCost(costs...))
	return nil
}

func compileCumulativeUpkeep(node taggedNode) (mage.Ability, error) {
	costNode, err := decodeTaggedNode(node.Args, "_Cost", node.argsPath())
	if err != nil {
		return nil, err
	}
	switch costNode.Tag {
	case "PayMana":
		cost, err := compileManaPayment(costNode)
		if err != nil {
			return nil, err
		}
		return mage.CumulativeUpkeepTrigger(cost), nil
	case "PayLife":
		amount, err := compileInteger(costNode.Args, costNode.argsPath())
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, costNode.errorAt(costNode.argsPath(), InvalidInput, "life payment must be positive")
		}
		return mage.CumulativeUpkeepTrigger(mage.LifePayCost(amount)), nil
	default:
		return nil, costNode.unsupported()
	}
}

func compilePlayerEffectRule(node taggedNode, each bool) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	var players mage.PlayerSelector
	var isYou, isAll bool
	if each {
		pNode, err := decodeTaggedNode(args[0], "_Players", node.argPath(0))
		if err != nil {
			return nil, err
		}
		switch pNode.Tag {
		case "AnyPlayer":
			if err := pNode.rejectArgs(); err != nil {
				return nil, err
			}
			players = mage.SelectEachPlayer()
			isAll = true
		case "Opponent":
			if err := pNode.rejectArgs(); err != nil {
				return nil, err
			}
			players = mage.SelectEachOpponent()
		case "SinglePlayer":
			if err := requireNullaryTag(pNode.Args, "_Player", "You", pNode.argsPath()); err != nil {
				return nil, err
			}
			players = mage.SelectController()
			isYou = true
		default:
			return nil, pNode.unsupported()
		}
	} else {
		if err := requireNullaryTag(args[0], "_Player", "You", node.argPath(0)); err != nil {
			return nil, err
		}
		players = mage.SelectController()
		isYou = true
	}
	listPath := node.argPath(1)
	var rawEffects []json.RawMessage
	if err := decodeValue(args[1], listPath, &rawEffects); err != nil {
		return nil, withNode(err, node)
	}
	if len(rawEffects) == 0 {
		return nil, node.errorAt(listPath, InvalidInput, "expected at least one player effect")
	}
	effects := make([]mage.ContinuousEffect, 0, len(rawEffects))
	for i, raw := range rawEffects {
		eff, err := decodeTaggedNode(raw, "_PlayerEffect", indexPath(listPath, i))
		if err != nil {
			return nil, err
		}
		switch eff.Tag {
		case "DecreaseSpellCost":
			decArgs, err := eff.tuple(2)
			if err != nil {
				return nil, err
			}
			filter, err := compileObjectFilter(decArgs[0], "_Spells", eff.argPath(0), compileScope{})
			if err != nil {
				return nil, err
			}
			symsPath := eff.argPath(1)
			rawSym, err := eff.singleListItem(decArgs[1], symsPath, "expected one cost reduction symbol")
			if err != nil {
				return nil, withNode(err, eff)
			}
			sym, err := expectTag(rawSym, "_CostReductionSymbol", "CostReduceGeneric", indexPath(symsPath, 0))
			if err != nil {
				return nil, err
			}
			amount, err := sym.integerArg()
			if err != nil {
				return nil, err
			}
			if amount <= 0 {
				return nil, sym.errorAt(sym.argsPath(), InvalidInput, "cost reduction must be positive")
			}
			if isYou {
				effects = append(effects, mage.ReduceSpellCostStatic(mage.SpellMatchesFilter(filter), mage.FixedAmount(amount), nil))
			} else {
				effects = append(effects, mage.ReduceSpellCostForPlayersStatic(players, mage.SpellMatchesFilter(filter), mage.FixedAmount(amount)))
			}
		case "IncreaseSpellCost":
			incArgs, err := eff.tuple(2)
			if err != nil {
				return nil, err
			}
			filter, err := compileObjectFilter(incArgs[0], "_Spells", eff.argPath(0), compileScope{})
			if err != nil {
				return nil, err
			}
			costNode, err := expectTag(incArgs[1], "_Cost", "PayMana", eff.argPath(1))
			if err != nil {
				return nil, err
			}
			payment, err := compileManaPayment(costNode)
			if err != nil {
				return nil, err
			}
			mc := payment.MC
			if mc.Generic <= 0 || mc.White != 0 || mc.Blue != 0 || mc.Black != 0 || mc.Red != 0 || mc.Green != 0 || mc.Colorless != 0 || mc.HasX || len(mc.Hybrid) != 0 {
				return nil, costNode.errorAt(costNode.argsPath(), UnsupportedConstruct, "only generic mana spell cost increases are supported")
			}
			effects = append(effects, mage.IncreaseSpellCostStatic(players, mage.SpellMatchesFilter(filter), mage.FixedAmount(mc.Generic)))
		case "MayCastSpellsAsThoughTheyHadFlash":
			filter, err := compileObjectFilter(eff.Args, "_Spells", eff.argsPath(), compileScope{})
			if err != nil {
				return nil, err
			}
			switch {
			case isYou:
				effects = append(effects, mage.CastAsThoughHadFlash(filter))
			case isAll:
				effects = append(effects, mage.CastAsThoughHadFlashGlobal(filter))
			default:
				return nil, eff.unsupported()
			}
		case "HasNoMaximumHandSize":
			if err := eff.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.NoMaxHandSizeForPlayers(players))
		default:
			return nil, eff.unsupported()
		}
	}
	return mage.StaticAbility(effects...), nil
}

var keywords = map[string]core.Attr{
	"Flying": core.Flying, "FirstStrike": core.FirstStrike, "DoubleStrike": core.DoubleStrike,
	"Deathtouch": core.Deathtouch, "Defender": core.Defender, "Flash": core.Flash,
	"Haste": core.Haste, "Hexproof": core.Hexproof, "Indestructible": core.Indestructible,
	"Lifelink": core.Lifelink, "Menace": core.Menace, "Reach": core.Reach,
	"Shroud": core.Shroud, "Trample": core.Trample, "Vigilance": core.Vigilance,
	"Banding": core.Banding, "Fear": core.Fear, "Shadow": core.Shadow, "Phasing": core.Phasing,
}

var basicLandColors = map[string]core.Color{
	"Plains": core.White, "Island": core.Blue, "Swamp": core.Black, "Mountain": core.Red, "Forest": core.Green,
}
