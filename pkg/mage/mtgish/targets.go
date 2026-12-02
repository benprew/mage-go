package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileTarget(node taggedNode, scope compileScope) (mage.Target, error) {
	switch node.Tag {
	case "AnyTarget":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.TargetDamageAnyTarget(), nil
	case "TargetPermanent":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.TargetPermanent(filter), nil
	case "TargetSpell":
		filter, err := compileObjectFilter(node.Args, "_Spells", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.TargetSpellOnStack(filter), nil
	case "TargetPlayer":
		if err := requireNullaryTag(node.Args, "_Players", "AnyPlayer", node.argsPath()); err != nil {
			return nil, err
		}
		return mage.TargetPlayer(), nil
	case "TargetGraveyardCard":
		filter, err := compileOwnGraveyardFilter(node, scope)
		if err != nil {
			return nil, err
		}
		if filter.IsZero() {
			return mage.TargetCardInYourGraveyard(), nil
		}
		return mage.TargetCardInYourGraveyard(filter), nil
	default:
		return nil, node.unsupported()
	}
}

func compileOwnGraveyardFilter(target taggedNode, scope compileScope) (mage.ObjectFilter, error) {
	const family = "_CardsInGraveyards"
	node, err := decodeTaggedNode(target.Args, family, target.argsPath())
	if err != nil {
		return mage.ObjectFilter{}, err
	}
	switch node.Tag {
	case "InAPlayersGraveyard":
		if err := requireControllerPlayers(node.Args, node.argsPath()); err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectFilter{}, nil
	case "And":
		parts, err := node.nonemptyArgs("expected at least one filter")
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		var filters []mage.ObjectFilter
		ownGraveyard := false
		for i, part := range parts {
			child, err := decodeTaggedNode(part, family, node.argPath(i))
			if err != nil {
				return mage.ObjectFilter{}, err
			}
			if child.Tag == "InAPlayersGraveyard" {
				if err := requireControllerPlayers(child.Args, child.argsPath()); err != nil {
					return mage.ObjectFilter{}, err
				}
				ownGraveyard = true
				continue
			}
			filter, err := compileFilterNode(child, scope)
			if err != nil {
				return mage.ObjectFilter{}, err
			}
			filters = append(filters, filter)
		}
		if !ownGraveyard {
			return mage.ObjectFilter{}, node.errorAt(node.path, UnsupportedConstruct, "expected a card in your graveyard")
		}
		switch len(filters) {
		case 0:
			return mage.ObjectFilter{}, nil
		case 1:
			return filters[0], nil
		default:
			return mage.ObjectAnd(filters...), nil
		}
	default:
		return mage.ObjectFilter{}, node.unsupported()
	}
}

func requireControllerPlayers(raw json.RawMessage, path string) error {
	single, err := expectTag(raw, "_Players", "SinglePlayer", path)
	if err != nil {
		return err
	}
	return requireNullaryTag(single.Args, "_Player", "You", single.argsPath())
}

func compileObjectFilter(raw json.RawMessage, family, path string, scope compileScope) (mage.ObjectFilter, error) {
	node, err := decodeTaggedNode(raw, family, path)
	if err != nil {
		return mage.ObjectFilter{}, err
	}
	return compileFilterNode(node, scope)
}

func compileFilterNode(node taggedNode, scope compileScope) (mage.ObjectFilter, error) {
	family := node.Family
	switch node.Tag {
	case "AnyPermanent":
		if family == "_Permanents" {
			return mage.ObjectFilter{}, node.rejectArgs()
		}
	case "AnySpell":
		if family == "_Spells" {
			return mage.ObjectFilter{}, node.rejectArgs()
		}
	case "And", "Or":
		parts, err := node.nonemptyArgs("expected at least one filter")
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		filters := make([]mage.ObjectFilter, len(parts))
		for i, part := range parts {
			filter, err := compileObjectFilter(part, family, node.argPath(i), scope)
			if err != nil {
				return mage.ObjectFilter{}, err
			}
			filters[i] = filter
		}
		if node.Tag == "And" {
			return mage.ObjectAnd(filters...), nil
		}
		return mage.ObjectOr(filters...), nil
	case "IsCardtype":
		name, err := node.stringArg()
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		kind, err := core.CardTypeString(name)
		if err != nil || kind.String() != name || name == "Battle" {
			return mage.ObjectFilter{}, node.errorAt(node.argsPath(), UnsupportedConstruct, "unsupported card type "+name)
		}
		return mage.IsCardType(kind), nil
	case "IsLandType", "IsCreatureType":
		name, err := node.stringArg()
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		subtype := mage.ObjectHasSubtype(oracleSubtype(name))
		if node.Tag == "IsLandType" {
			return mage.ObjectAnd(mage.IsCardType(core.TypeLand), subtype), nil
		}
		return subtype, nil
	case "IsColor":
		color, err := compileColor(node.Args, node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectHasColor(color), nil
	case "ControlledByAPlayer":
		if family != "_Permanents" && family != "_Spells" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		if err := requireControllerPlayers(node.Args, node.argsPath()); err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectControlledBy(mage.SelectController()), nil
	case "SinglePermanent", "Other":
		if family != "_Permanents" || scope.spell {
			return mage.ObjectFilter{}, node.unsupported()
		}
		object, err := compilePermanent(node.Args, node.argsPath(), compileScope{selfEntry: scope.selfEntry})
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		other := mage.OtherThan(object)
		if node.Tag == "SinglePermanent" {
			return mage.ObjectNot(other), nil
		}
		return other, nil
	case "HasACounterOfType":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		counter, err := compileCounterType(node.Args, node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectHasCounter(counter), nil
	case "IsTapped", "IsUntapped":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		if err := node.rejectArgs(); err != nil {
			return mage.ObjectFilter{}, err
		}
		if node.Tag == "IsTapped" {
			return mage.IsTapped, nil
		}
		return mage.ObjectIsUntapped(), nil
	case "IsAttacking":
		if family == "_Permanents" {
			return mage.IsAttacking, node.rejectArgs()
		}
	case "PowerIs":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		comparison, err := decodeTaggedNode(node.Args, "_Comparison", node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		value, err := compileInteger(comparison.Args, comparison.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		switch comparison.Tag {
		case "GreaterThanOrEqualTo":
			return mage.HasPowerGTE(value), nil
		case "LessThanOrEqualTo":
			return mage.HasPowerLTE(value), nil
		default:
			return mage.ObjectFilter{}, comparison.unsupported()
		}
	}
	return mage.ObjectFilter{}, node.unsupported()
}

func compileThisPermanentFilter(node taggedNode, scope compileScope) (mage.ObjectFilter, error) {
	args, err := node.tuple(2)
	if err != nil {
		return mage.ObjectFilter{}, err
	}
	if err := requireNullaryTag(args[0], "_Permanent", "ThisPermanent", node.argPath(0)); err != nil {
		return mage.ObjectFilter{}, err
	}
	return compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
}

func compileBattlefieldObjects(raw json.RawMessage, path string, scope compileScope) (mage.ObjectSelector, error) {
	filter, err := compileObjectFilter(raw, "_Permanents", path, scope)
	if err != nil {
		return nil, err
	}
	return mage.BattlefieldObjects(filter), nil
}

func compilePermanent(raw json.RawMessage, path string, scope compileScope) (mage.ObjectSelector, error) {
	node, err := decodeTaggedNode(raw, "_Permanent", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "ThisPermanent":
		if !scope.spell {
			return mage.SourceObject(), node.rejectArgs()
		}
	case "ThatEnteringPermanent":
		if scope.selfEntry {
			// The trigger refers to its own source and can use its last known information.
			return mage.SourceObject(), node.rejectArgs()
		}
	case "Ref_TargetPermanent":
		if err := scope.requireTarget(node, "TargetPermanent"); err != nil {
			return nil, err
		}
		return mage.TargetGroup(0), nil
	}
	return nil, node.unsupported()
}

func compilePlayer(raw json.RawMessage, path string, scope compileScope) (mage.PlayerSelector, error) {
	node, err := decodeTaggedNode(raw, "_Player", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "You":
		return mage.SelectController(), node.rejectArgs()
	case "Ref_TargetPlayer":
		if err := scope.requireTarget(node, "TargetPlayer"); err != nil {
			return nil, err
		}
		return mage.TargetGroup(0), nil
	case "Trigger_ThatPlayer":
		if !scope.eventPlayer {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering player in this ability")
		}
		return mage.EventPlayer(), node.rejectArgs()
	case "ControllerOfTargetSpell":
		if err := scope.requireTarget(node, "TargetSpell"); err != nil {
			return nil, err
		}
		return mage.SpellController(mage.TargetGroup(0)), nil
	case "ControllerOfSpell":
		spell, err := compileSpell(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.SpellController(spell), nil
	default:
		return nil, node.unsupported()
	}
}

func compileSpell(raw json.RawMessage, path string, scope compileScope) (mage.ObjectSelector, error) {
	node, err := decodeTaggedNode(raw, "_Spell", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "Ref_TargetSpell":
		if err := scope.requireTarget(node, "TargetSpell"); err != nil {
			return nil, err
		}
		return mage.TargetGroup(0), nil
	case "Trigger_ThatSpell":
		if !scope.eventSpell {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering spell in this ability")
		}
		return mage.EventSpell(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}
