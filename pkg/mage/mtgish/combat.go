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
