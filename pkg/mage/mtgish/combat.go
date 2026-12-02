package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileLandwalk(raw json.RawMessage, path string) (core.Attr, error) {
	node, err := decodeTaggedNode(raw, "_Permanents", path)
	if err != nil {
		return 0, err
	}
	switch node.Tag {
	case "IsLandType":
		subtype, err := node.stringArg()
		if err != nil {
			return 0, err
		}
		if attr := core.LandwalkAttr(subtype); attr != 0 {
			return attr, nil
		}
	case "IsSupertype":
		name, err := node.stringArg()
		if err != nil {
			return 0, err
		}
		if name == "Legendary" {
			return core.LegendaryLandwalk, nil
		}
	}
	return 0, node.errorAt(path, UnsupportedConstruct, "unsupported landwalk restriction")
}

func compileColor(raw json.RawMessage, path string) (core.Color, error) {
	node, err := decodeTaggedNode(raw, "_Color", path)
	if err != nil {
		return 0, err
	}
	if err := node.rejectArgs(); err != nil {
		return 0, err
	}
	color, ok := namedColors[node.Tag]
	if !ok {
		return 0, node.unsupported()
	}
	return color, nil
}

var namedColors = map[string]core.Color{
	"White": core.White, "Blue": core.Blue, "Black": core.Black,
	"Red": core.Red, "Green": core.Green,
}

func compileProtection(raw json.RawMessage, path string) (*mage.ProtectionAbility, error) {
	node, err := decodeTaggedNode(raw, "_Protectable", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "FromColor":
		list, err := expectTag(node.Args, "_ProtectableColor", "Colors", node.argsPath())
		if err != nil {
			return nil, err
		}
		args, err := list.nonemptyArgs("expected at least one color")
		if err != nil {
			return nil, err
		}
		colors := make([]core.Color, len(args))
		for i, arg := range args {
			color, err := compileColor(arg, list.argPath(i))
			if err != nil {
				return nil, err
			}
			colors[i] = color
		}
		return mage.ProtectionFromColors(colors...), nil
	case "FromTypes":
		filter, err := expectTag(node.Args, "_Cards", "IsCreatureType", node.argsPath())
		if err != nil {
			return nil, err
		}
		subtype, err := filter.stringArg()
		if err != nil {
			return nil, err
		}
		return mage.ProtectionFromSubType(oracleSubtype(subtype)), nil
	default:
		return nil, node.unsupported()
	}
}

func compileLandwalkWaiver(node taggedNode) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	filter, err := expectTag(args[0], "_Permanents", "And", node.argPath(0))
	if err != nil {
		return nil, err
	}
	predicates, err := filter.tuple(2)
	if err != nil {
		return nil, err
	}
	creature, err := expectTag(predicates[0], "_Permanents", "IsCardtype", filter.argPath(0))
	if err != nil {
		return nil, err
	}
	kind, err := creature.stringArg()
	if err != nil {
		return nil, err
	}
	if kind != "Creature" {
		return nil, creature.errorAt(creature.argsPath(), UnsupportedConstruct, "the waiver must apply to every creature with the specified landwalk")
	}
	has, err := expectTag(predicates[1], "_Permanents", "HasAbility", filter.argPath(1))
	if err != nil {
		return nil, err
	}
	check, err := expectTag(has.Args, "_CheckHasable", "Landwalk", has.argsPath())
	if err != nil {
		return nil, err
	}
	attr, err := compileLandwalk(check.Args, check.argsPath())
	if err != nil {
		return nil, err
	}
	rulesPath := node.argPath(1)
	raw, err := node.singleListItem(args[1], rulesPath, "expected one blocking rule")
	if err != nil {
		return nil, err
	}
	rule, err := expectTag(raw, "_PermanentRule", "CanBeBlockedAsThoughItDidntHave", indexPath(rulesPath, 0))
	if err != nil {
		return nil, err
	}
	waiver, err := expectTag(rule.Args, "_CheckHasable", "Landwalk", rule.argsPath())
	if err != nil {
		return nil, err
	}
	waived, err := compileLandwalk(waiver.Args, waiver.argsPath())
	if err != nil {
		return nil, err
	}
	if waived != attr || waived == core.LegendaryLandwalk {
		return nil, waiver.errorAt(waiver.argsPath(), UnsupportedConstruct, "the waiver must match the supported landwalk in the filter")
	}
	return mage.StaticAbility(mage.NullifyLandwalkEffect(waived)), nil
}

func compileEachPermanentRuleEffect(node taggedNode) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	rulesPath := node.argPath(1)
	var rawRules []json.RawMessage
	if err := decodeValue(args[1], rulesPath, &rawRules); err != nil {
		return nil, withNode(err, node)
	}
	if len(rawRules) == 0 {
		return nil, node.errorAt(rulesPath, InvalidInput, "expected at least one permanent rule")
	}
	if len(rawRules) == 1 {
		if first, err := decodeTaggedNode(rawRules[0], "_PermanentRule", indexPath(rulesPath, 0)); err == nil && first.Tag == "CanBeBlockedAsThoughItDidntHave" {
			return compileLandwalkWaiver(node)
		}
	}
	filter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{})
	if err != nil {
		return nil, err
	}
	effects := make([]mage.ContinuousEffect, 0, len(rawRules))
	for i, raw := range rawRules {
		rule, err := decodeTaggedNode(raw, "_PermanentRule", indexPath(rulesPath, i))
		if err != nil {
			return nil, err
		}
		if attr, ok := grantedPermanentRuleAttrs[rule.Tag]; ok {
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.GrantKeywordToMatchingPermanents(attr, filter))
			continue
		}
		switch rule.Tag {
		case "CantAttack":
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.RevokeAttrFromMatchingPermanents(core.AttrCanAttack, filter))
		case "CantBlock":
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.RevokeAttrFromMatchingPermanents(core.AttrCanBlock, filter))
		case "CantBeTheTargetOfSpells":
			if err := requireNullaryTag(rule.Args, "_Spells", "AnySpell", rule.argsPath()); err != nil {
				return nil, err
			}
			effects = append(effects, mage.GrantKeywordToMatchingPermanents(core.AttrCantBeTargetedBySpells, filter))
		default:
			return nil, rule.unsupported()
		}
	}
	return mage.StaticAbility(effects...), nil
}

func compilePermanentRuleEffect(node taggedNode, spec *mage.CardDefinitionSpec) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	subjectPath := node.argPath(0)
	subject, err := decodeTaggedNode(args[0], "_Permanent", subjectPath)
	if err != nil {
		return nil, err
	}
	var host bool
	switch subject.Tag {
	case "ThisPermanent":
		if err := subject.rejectArgs(); err != nil {
			return nil, err
		}
	case "HostPermanent":
		if err := subject.rejectArgs(); err != nil {
			return nil, err
		}
		if !isAura(spec) {
			return nil, subject.errorAt(subjectPath, UnsupportedConstruct, "host effects require an Aura")
		}
		host = true
	default:
		return nil, subject.unsupported()
	}

	rulesPath := node.argPath(1)
	var rawRules []json.RawMessage
	if err := decodeValue(args[1], rulesPath, &rawRules); err != nil {
		return nil, withNode(err, node)
	}
	if len(rawRules) == 0 {
		return nil, node.errorAt(rulesPath, InvalidInput, "expected at least one permanent rule")
	}

	scope := compileScope{aura: isAura(spec)}
	var effects []mage.ContinuousEffect
	var singleAttr core.Attr
	for i, raw := range rawRules {
		rule, err := decodeTaggedNode(raw, "_PermanentRule", indexPath(rulesPath, i))
		if err != nil {
			return nil, err
		}
		effect, attr, err := compilePermanentRule(rule, host, scope)
		if err != nil {
			return nil, err
		}
		if len(rawRules) == 1 && !host && attr != 0 {
			singleAttr = attr
		}
		effects = append(effects, effect)
	}
	if singleAttr != 0 {
		return mage.NewAttributeAbility(singleAttr), nil
	}
	return mage.StaticAbility(effects...), nil
}

var grantedPermanentRuleAttrs = map[string]core.Attr{
	"MustAttack":                                     core.AttrMustAttack,
	"DoesntUntapDuringControllersUntap":              core.AttrDoesNotUntap,
	"MayChooseNotToUntapDuringUntap":                 core.AttrMayNotUntap,
	"CantBeBlocked":                                  core.UnblockableKW,
	"CantBeBlockedByMoreThanOne":                     core.AttrCantBeBlockedByMoreThanOne,
	"CanBlockCreaturesWithShadowAsThoughItHadShadow": core.CanBlockShadow,
	"CanBlockAnAdditionalCreature":                   core.CanBlockAdditional,
}

func compilePermanentRule(rule taggedNode, host bool, scope compileScope) (mage.ContinuousEffect, core.Attr, error) {
	if attr, ok := grantedPermanentRuleAttrs[rule.Tag]; ok {
		if err := rule.rejectArgs(); err != nil {
			return nil, 0, err
		}
		if host {
			return mage.GrantAbilityToAttached(attr, core.AttachAura), 0, nil
		}
		return mage.SourceGrantAttr(attr), attr, nil
	}

	switch rule.Tag {
	case "CantBlock":
		if err := rule.rejectArgs(); err != nil {
			return nil, 0, err
		}
		if host {
			return mage.AttachedRevokeAttr(core.AttrCanBlock, core.AttachAura), 0, nil
		}
		return mage.SourceRevokeAttr(core.AttrCanBlock), 0, nil
	case "CantAttack":
		if err := rule.rejectArgs(); err != nil {
			return nil, 0, err
		}
		if host {
			return mage.AttachedRevokeAttr(core.AttrCanAttack, core.AttachAura), 0, nil
		}
		return mage.SourceRevokeAttr(core.AttrCanAttack), 0, nil
	case "CanBlockOnly":
		if host {
			return nil, 0, rule.unsupported()
		}
		filter, err := compileObjectFilter(rule.Args, "_Permanents", rule.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		return mage.SourceCanBlockOnly(filter), 0, nil
	case "CantBlockAttackers":
		if host {
			return nil, 0, rule.unsupported()
		}
		filter, err := compileObjectFilter(rule.Args, "_Permanents", rule.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		return mage.SourceCanBlockOnly(mage.ObjectNot(filter)), 0, nil
	case "CantBeBlockedByDefenders":
		if host {
			return nil, 0, rule.unsupported()
		}
		filter, err := compileObjectFilter(rule.Args, "_Permanents", rule.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		return mage.SourceCantBeBlockedExceptBy(mage.ObjectNot(filter)), 0, nil
	case "CantBeBlockedExceptByDefenders":
		filter, err := compileObjectFilter(rule.Args, "_Permanents", rule.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		if host {
			return mage.AttachedCantBeBlockedExceptBy(filter), 0, nil
		}
		return mage.SourceCantBeBlockedExceptBy(filter), 0, nil
	case "CantAttackUnlessCost":
		costs, err := compileCosts(rule.Args, rule.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		if len(costs) != 1 {
			return nil, 0, rule.errorAt(rule.argsPath(), UnsupportedConstruct, "attack cost supports a single cost")
		}
		if host {
			return mage.AttachedCantAttackUnlessPays(costs[0]), 0, nil
		}
		return mage.SourceCantAttackUnlessPays(costs[0]), 0, nil
	case "CantAttackUnlessDefendingPlayer":
		if host {
			return nil, 0, rule.unsupported()
		}
		cond, err := expectTag(rule.Args, "_Condition", "PlayerPassesFilter", rule.argsPath())
		if err != nil {
			return nil, 0, err
		}
		condArgs, err := cond.tuple(2)
		if err != nil {
			return nil, 0, err
		}
		if err := requireNullaryTag(condArgs[0], "_Player", "DefendingPlayer", cond.argPath(0)); err != nil {
			return nil, 0, err
		}
		controls, err := expectTag(condArgs[1], "_Players", "ControlsA", cond.argPath(1))
		if err != nil {
			return nil, 0, err
		}
		filter, err := compileObjectFilter(controls.Args, "_Permanents", controls.argsPath(), scope)
		if err != nil {
			return nil, 0, err
		}
		return mage.SourceCantAttackUnlessDefenderControls(filter), 0, nil
	default:
		return nil, 0, rule.unsupported()
	}
}
