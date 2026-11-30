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
	color, err := core.ColorString(node.Tag)
	if err != nil || color.String() != node.Tag || color < core.White || color > core.Green {
		return 0, node.unsupported()
	}
	return color, nil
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
		var args []json.RawMessage
		if err := list.decodeArgs(&args); err != nil {
			return nil, err
		}
		if len(args) == 0 {
			return nil, list.errorAt(list.argsPath(), InvalidInput, "expected at least one color")
		}
		colors := make([]core.Color, len(args))
		for i, arg := range args {
			color, err := compileColor(arg, indexPath(list.argsPath(), i))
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
	filter, err := expectTag(args[0], "_Permanents", "And", indexPath(node.argsPath(), 0))
	if err != nil {
		return nil, err
	}
	predicates, err := filter.tuple(2)
	if err != nil {
		return nil, err
	}
	creature, err := expectTag(predicates[0], "_Permanents", "IsCardtype", indexPath(filter.argsPath(), 0))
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
	has, err := expectTag(predicates[1], "_Permanents", "HasAbility", indexPath(filter.argsPath(), 1))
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
	rulesPath := indexPath(node.argsPath(), 1)
	var rules []json.RawMessage
	if err := decodeValue(args[1], rulesPath, &rules); err != nil {
		return nil, err
	}
	if len(rules) != 1 {
		return nil, node.errorAt(rulesPath, UnsupportedConstruct, "expected one blocking rule")
	}
	rule, err := expectTag(rules[0], "_PermanentRule", "CanBeBlockedAsThoughItDidntHave", indexPath(rulesPath, 0))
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
