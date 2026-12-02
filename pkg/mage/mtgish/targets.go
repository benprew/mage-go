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
	case "NumberTargetPermanents":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		countNode, err := decodeTaggedNode(args[0], "_GameNumber", node.argPath(0))
		if err != nil {
			return nil, err
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		switch countNode.Tag {
		case "Integer":
			n, err := countNode.integerArg()
			if err != nil {
				return nil, err
			}
			if n <= 0 {
				return nil, countNode.errorAt(countNode.argsPath(), InvalidInput, "target count must be positive")
			}
			return mage.TargetNPermanents(n, filter), nil
		case "ValueX":
			if !scope.hasX {
				return nil, countNode.errorAt(countNode.path, UnsupportedConstruct, "X targets require X in the cost")
			}
			if err := countNode.rejectArgs(); err != nil {
				return nil, err
			}
			return mage.TargetXPermanents(filter), nil
		default:
			return nil, countNode.unsupported()
		}
	case "TargetSpell":
		filter, err := compileObjectFilter(node.Args, "_Spells", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.TargetSpellOnStack(filter), nil
	case "TargetPlayer":
		playerNode, err := decodeTaggedNode(node.Args, "_Players", node.argsPath())
		if err != nil {
			return nil, err
		}
		switch playerNode.Tag {
		case "AnyPlayer":
			return mage.TargetPlayer(), playerNode.rejectArgs()
		case "Opponent":
			return mage.TargetOpponent(), playerNode.rejectArgs()
		default:
			return nil, playerNode.unsupported()
		}
	case "TargetPlayerOrPermanent":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		playerNode, err := decodeTaggedNode(args[0], "_Players", node.argPath(0))
		if err != nil {
			return nil, err
		}
		permNode, err := expectTag(args[1], "_Permanents", "IsCardtype", node.argPath(1))
		if err != nil {
			return nil, err
		}
		permType, err := permNode.stringArg()
		if err != nil {
			return nil, err
		}
		if permType != "Planeswalker" {
			return nil, permNode.errorAt(permNode.argsPath(), UnsupportedConstruct, "expected Planeswalker target")
		}
		switch playerNode.Tag {
		case "AnyPlayer":
			return mage.TargetPlayerOrPlaneswalker(), playerNode.rejectArgs()
		case "Opponent":
			return mage.TargetOpponentOrPlaneswalker(), playerNode.rejectArgs()
		default:
			return nil, playerNode.unsupported()
		}
	case "TargetGraveyardCard":
		filter, err := compileOwnGraveyardFilterNode(node.Args, node.argsPath(), scope)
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

func compileOwnGraveyardFilterNode(raw json.RawMessage, path string, scope compileScope) (mage.ObjectFilter, error) {
	const family = "_CardsInGraveyards"
	node, err := decodeTaggedNode(raw, family, path)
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

func compileGraveyardCountFilter(raw json.RawMessage, path string, scope compileScope) (mage.PlayerSelector, mage.ObjectFilter, error) {
	const family = "_CardsInGraveyards"
	node, err := decodeTaggedNode(raw, family, path)
	if err != nil {
		return nil, mage.ObjectFilter{}, err
	}
	switch node.Tag {
	case "InAPlayersGraveyard":
		who, err := compileControllerFilterPlayers(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, mage.ObjectFilter{}, err
		}
		return who, mage.ObjectFilter{}, nil
	case "And":
		parts, err := node.nonemptyArgs("expected at least one graveyard filter")
		if err != nil {
			return nil, mage.ObjectFilter{}, err
		}
		var who mage.PlayerSelector
		var filters []mage.ObjectFilter
		for i, part := range parts {
			child, err := decodeTaggedNode(part, family, node.argPath(i))
			if err != nil {
				return nil, mage.ObjectFilter{}, err
			}
			if child.Tag == "InAPlayersGraveyard" {
				if who != nil {
					return nil, mage.ObjectFilter{}, child.unsupported()
				}
				who, err = compileControllerFilterPlayers(child.Args, child.argsPath(), scope)
				if err != nil {
					return nil, mage.ObjectFilter{}, err
				}
				continue
			}
			f, err := compileFilterNode(child, scope)
			if err != nil {
				return nil, mage.ObjectFilter{}, err
			}
			filters = append(filters, f)
		}
		switch len(filters) {
		case 0:
			return who, mage.ObjectFilter{}, nil
		case 1:
			return who, filters[0], nil
		default:
			return who, mage.ObjectAnd(filters...), nil
		}
	default:
		f, err := compileFilterNode(node, scope)
		if err != nil {
			return nil, mage.ObjectFilter{}, err
		}
		return nil, f, nil
	}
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
	case "AnyCard":
		if family == "_Cards" || family == "_CardsInGraveyards" || family == "_CardsInLibrary" || family == "_CardsInHand" {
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
	case "IsCardtype", "IsNonCardtype":
		name, err := node.stringArg()
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		kind, err := core.CardTypeString(name)
		if err != nil || kind.String() != name || name == "Battle" {
			return mage.ObjectFilter{}, node.errorAt(node.argsPath(), UnsupportedConstruct, "unsupported card type "+name)
		}
		filter := mage.IsCardType(kind)
		if node.Tag == "IsNonCardtype" {
			return mage.ObjectNot(filter), nil
		}
		return filter, nil
	case "IsSupertype", "IsNonSupertype":
		name, err := node.stringArg()
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		kind, ok := namedSupertypes[name]
		if !ok {
			return mage.ObjectFilter{}, node.errorAt(node.argsPath(), UnsupportedConstruct, "unsupported supertype "+name)
		}
		filter := mage.ObjectHasSuperType(kind)
		if node.Tag == "IsNonSupertype" {
			return mage.ObjectNot(filter), nil
		}
		return filter, nil
	case "IsLandType", "IsNonLandType", "IsCreatureType", "IsNonCreatureType", "IsEnchantmentType", "IsNonEnchantmentType":
		name, err := node.stringArg()
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		filter := mage.ObjectHasSubtype(oracleSubtype(name))
		if node.Tag == "IsLandType" || node.Tag == "IsNonLandType" {
			filter = mage.ObjectAnd(mage.IsCardType(core.TypeLand), filter)
		}
		if node.Tag == "IsEnchantmentType" || node.Tag == "IsNonEnchantmentType" {
			filter = mage.ObjectAnd(mage.IsCardType(core.TypeEnchantment), filter)
		}
		if node.Tag == "IsNonLandType" || node.Tag == "IsNonCreatureType" || node.Tag == "IsNonEnchantmentType" {
			return mage.ObjectNot(filter), nil
		}
		return filter, nil
	case "IsColor", "IsNonColor":
		color, err := compileColor(node.Args, node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		filter := mage.ObjectHasColor(color)
		if node.Tag == "IsNonColor" {
			return mage.ObjectNot(filter), nil
		}
		return filter, nil
	case "ControlledByAPlayer":
		if family != "_Permanents" && family != "_Spells" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		players, err := compileControllerFilterPlayers(node.Args, node.argsPath(), scope)
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectControlledBy(players), nil
	case "ControlledByPlayer":
		if family != "_Permanents" && family != "_Spells" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		player, err := compilePlayer(node.Args, node.argsPath(), scope)
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ObjectControlledBy(player), nil
	case "SinglePermanent", "Other":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		object, err := compilePermanent(node.Args, node.argsPath(), compileScope{
			spell:          scope.spell,
			aura:           scope.aura,
			targets:        scope.targets,
			selfEntry:      scope.selfEntry,
			selfCombat:     scope.selfCombat,
			eventCreature:  scope.eventCreature,
			eventPermanent: scope.eventPermanent,
		})
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		other := mage.OtherThan(object)
		if node.Tag == "SinglePermanent" {
			return mage.ObjectNot(other), nil
		}
		return other, nil
	case "HasAbility", "DoesntHaveAbility":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		attr, err := compileCheckHasable(node.Args, node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		filter := mage.ObjectHasKeyword(attr)
		if node.Tag == "DoesntHaveAbility" {
			return mage.ObjectNot(filter), nil
		}
		return filter, nil
	case "IsBlockingAttacker":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		attacker, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.IsBlockingAttacker(attacker), nil
	case "ManaValueIs":
		if family != "_Permanents" && family != "_Spells" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		comparison, err := decodeTaggedNode(node.Args, "_Comparison", node.argsPath())
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		if comparison.Tag != "EqualTo" {
			return mage.ObjectFilter{}, comparison.unsupported()
		}
		val, err := compileValueSource(comparison.Args, comparison.argsPath(), scope)
		if err != nil {
			return mage.ObjectFilter{}, err
		}
		return mage.ManaValueIs(mage.EqualTo(val)), nil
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
	case "IsToken", "IsNonToken":
		if family != "_Permanents" {
			return mage.ObjectFilter{}, node.unsupported()
		}
		if err := node.rejectArgs(); err != nil {
			return mage.ObjectFilter{}, err
		}
		if node.Tag == "IsToken" {
			return mage.IsToken, nil
		}
		return mage.ObjectNot(mage.IsToken), nil
	case "IsAttacking":
		if family == "_Permanents" {
			return mage.IsAttacking, node.rejectArgs()
		}
	case "IsAttackingAlone":
		if family == "_Permanents" {
			return mage.IsAttackingAlone, node.rejectArgs()
		}
	case "IsBlocking":
		if family == "_Permanents" {
			return mage.IsBlocking, node.rejectArgs()
		}
	case "IsBlocked":
		if family == "_Permanents" {
			return mage.IsBlocked, node.rejectArgs()
		}
	case "WasDealtDamageThisTurn":
		if family == "_Permanents" {
			return mage.WasDealtDamageThisTurn, node.rejectArgs()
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
	node, err := decodeTaggedNode(raw, "_Permanents", path)
	if err != nil {
		return nil, err
	}
	if node.Tag == "Ref_TargetPermanents" {
		idx, err := scope.targetIndex(node, "NumberTargetPermanents")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	}
	filter, err := compileFilterNode(node, scope)
	if err != nil {
		return nil, err
	}
	return mage.BattlefieldObjects(filter), nil
}

func compileControllerFilterPlayers(raw json.RawMessage, path string, scope compileScope) (mage.PlayerSelector, error) {
	node, err := decodeTaggedNode(raw, "_Players", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "SinglePlayer":
		return compilePlayer(node.Args, node.argsPath(), scope)
	case "Opponent":
		return mage.SelectEachOpponent(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}

func compileCheckHasable(raw json.RawMessage, path string) (core.Attr, error) {
	node, err := decodeTaggedNode(raw, "_CheckHasable", path)
	if err != nil {
		return 0, err
	}
	switch node.Tag {
	case "Landwalk":
		return compileLandwalk(node.Args, node.argsPath())
	case "Flanking":
		return core.Flanking, node.rejectArgs()
	}
	if attr, ok := keywords[node.Tag]; ok {
		return attr, node.rejectArgs()
	}
	return 0, node.unsupported()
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
	case "HostPermanent":
		if !scope.spell && scope.aura {
			return mage.AttachedObject(), node.rejectArgs()
		}
	case "ThatEnteringPermanent":
		if scope.selfEntry {
			// The trigger refers to its own source and can use its last known information.
			return mage.SourceObject(), node.rejectArgs()
		}
	case "Trigger_ThatCreature":
		if scope.selfCombat {
			return mage.SourceObject(), node.rejectArgs()
		}
		if scope.rememberedCreature {
			return mage.RememberedObject(0), node.rejectArgs()
		}
		if scope.eventCreature {
			return mage.EventSource(), node.rejectArgs()
		}
	case "Trigger_ThatPermanent":
		if scope.rememberedPermanent {
			return mage.RememberedObject(0), node.rejectArgs()
		}
		if scope.eventTargetPermanent {
			return mage.EventTarget(), node.rejectArgs()
		}
		if scope.eventPermanent {
			return mage.EventSource(), node.rejectArgs()
		}
	case "Trigger_ThatCreatureOrPlaneswalker":
		if scope.eventTargetPermanent {
			return mage.EventTarget(), node.rejectArgs()
		}
	case "Trigger_TheAttackingCreature":
		if scope.eventBlockedByPair || scope.eventBlockerPair {
			return mage.EventTarget(), node.rejectArgs()
		}
	case "Trigger_TheBlockingCreature":
		if scope.rememberedBlockingCreature {
			return mage.RememberedObject(0), node.rejectArgs()
		}
		if scope.eventBlockedByPair || scope.eventBlockerPair {
			return mage.EventSource(), node.rejectArgs()
		}
	case "Trigger_ThatOtherPermanent", "Trigger_ThatOtherCreature":
		if scope.rememberedOtherCreature {
			return mage.RememberedObject(0), node.rejectArgs()
		}
		if scope.eventBlockerPair {
			return mage.EventTarget(), node.rejectArgs()
		}
		if scope.eventBlockedByPair {
			return mage.EventSource(), node.rejectArgs()
		}
	case "Ref_TargetPermanent", "Ref_TargetPermanent1", "Ref_TargetPermanent2", "Ref_TargetPermanent3":
		if node.Tag == "Ref_TargetPermanent" && scope.rememberedTargetPermanent {
			return mage.RememberedObject(0), node.rejectArgs()
		}
		idx, err := scope.targetIndex(node, "TargetPermanent")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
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
	case "Ref_TargetPlayer", "Ref_TargetPlayer1", "Ref_TargetPlayer2":
		idx, err := scope.targetIndex(node, "TargetPlayer")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	case "Trigger_ThatPlayer", "Trigger_DefendingPlayer":
		if node.Tag == "Trigger_DefendingPlayer" && scope.eventDefendingPlayer {
			return mage.EventTarget(), node.rejectArgs()
		}
		if node.Tag == "Trigger_ThatPlayer" && scope.eventDamagePlayer {
			return mage.EventTarget(), node.rejectArgs()
		}
		if !scope.eventPlayer {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering player in this ability")
		}
		return mage.EventPlayer(), node.rejectArgs()
	case "ControllerOfPermanent":
		perm, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.ObjectController(perm), nil
	case "PlayerOrControllerOfPermanent":
		idx, err := scope.targetArgumentIndex(node, "_PlayerOrPermanent", "TargetPlayerOrPermanent")
		if err != nil {
			return nil, err
		}
		return mage.PlayerOrObjectController(mage.TargetGroup(idx)), nil
	case "ControllerOfTargetSpell":
		idx, err := scope.targetIndex(node, "TargetSpell")
		if err != nil {
			return nil, err
		}
		return mage.SpellController(mage.TargetGroup(idx)), nil
	case "ControllerOfSpell":
		spell, err := compileSpell(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.SpellController(spell), nil
	case "DealsDamage_ThatPlayer":
		if scope.damageTargetPlayer == nil {
			return nil, node.errorAt(node.path, InvalidInput, "no target player in this damage effect")
		}
		return scope.damageTargetPlayer, node.rejectArgs()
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
		idx, err := scope.targetIndex(node, "TargetSpell")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	case "Trigger_ThatSpell":
		if !scope.eventSpell {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering spell in this ability")
		}
		return mage.EventSpell(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}

func compileGraveyardCard(raw json.RawMessage, path string, scope compileScope) (mage.ObjectSelector, error) {
	node, err := decodeTaggedNode(raw, "_CardInGraveyards", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "Ref_TargetGraveyardCard":
		idx, err := scope.targetIndex(node, "TargetGraveyardCard")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	case "Trigger_ThatGraveyardCard":
		if !scope.eventGraveyardCard {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering graveyard card in this ability")
		}
		return mage.EventSource(), node.rejectArgs()
	case "ThisGraveyardCard":
		if !scope.fromGraveyard {
			return nil, node.unsupported()
		}
		return mage.SourceObject(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}
