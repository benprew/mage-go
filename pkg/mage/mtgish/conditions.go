package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileCondition(raw json.RawMessage, path string, scope compileScope) (mage.GameCondition, error) {
	node, err := decodeTaggedNode(raw, "_Condition", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "And":
		parts, err := node.nonemptyArgs("expected at least one condition")
		if err != nil {
			return nil, err
		}
		conds := make([]mage.GameCondition, len(parts))
		for i, part := range parts {
			cond, err := compileCondition(part, node.argPath(i), scope)
			if err != nil {
				return nil, err
			}
			conds[i] = cond
		}
		return mage.CondAll(conds...), nil
	case "PermanentPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		perm, err := compilePermanent(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.CondObjectMatches(perm, filter), nil
	case "SpellPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		spell, err := compileSpell(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		filter, err := compileObjectFilter(args[1], "_Spells", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.CondSpellMatches(spell, filter), nil
	case "PlayerPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		player, err := compilePlayer(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		pred, err := compilePlayerCondition(args[1], node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.CondPlayerMatches(player, pred), nil
	case "APlayerPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		players, err := compileTriggerPlayers(args[0], node.argPath(0))
		if err != nil {
			return nil, err
		}
		pred, err := compilePlayerCondition(args[1], node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.CondPlayerMatches(players, pred), nil
	case "IsDuringUpkeep":
		return mage.CondStepIs(core.Upkeep), node.rejectArgs()
	case "IsDuringDrawStep":
		return mage.CondStepIs(core.Draw), node.rejectArgs()
	case "IsDuringDeclareAttackersStep":
		return mage.CondStepIs(core.DeclareAttackers), node.rejectArgs()
	case "IsDuringDeclareBlockersStep":
		return mage.CondStepIs(core.DeclareBlockers), node.rejectArgs()
	case "IsDuringEndOfCombatStep":
		return mage.CondStepIs(core.EndCombat), node.rejectArgs()
	case "IsDuringCombat":
		return mage.CondDuringCombat(), node.rejectArgs()
	case "IsBeforeAttackersDeclared":
		return mage.CondBeforeAttackersDeclared(), node.rejectArgs()
	case "IsBeforeCombatDamageStep":
		return mage.CondBeforeCombatDamage(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}

func compilePlayerCondition(raw json.RawMessage, path string, scope compileScope) (mage.PlayerCondition, error) {
	node, err := decodeTaggedNode(raw, "_Players", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "LifeTotalIs":
		op, val, err := compileComparison(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PlayerLifeCompare(op, val), nil
	case "NumCardsInHandIs":
		op, val, err := compileComparison(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PlayerHandSizeCompare(op, val), nil
	case "ControlsA":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PlayerControlsA(filter), nil
	case "ControlsMorePermanentThanPlayer":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		other, err := compilePlayer(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.PlayerControlsMoreThan(other, filter), nil
	case "IsTheirTurn":
		return mage.PlayerIsActiveTurn(), node.rejectArgs()
	case "IsTheirUpkeep":
		return mage.PlayerIsUpkeep(), node.rejectArgs()
	case "IsAttacked":
		return mage.PlayerIsAttacked(), node.rejectArgs()
	case "IsAttacking":
		return mage.PlayerIsAttacking(), node.rejectArgs()
	case "IsDefending":
		return mage.PlayerIsDefending(), node.rejectArgs()
	default:
		return nil, node.unsupported()
	}
}

func compileComparison(raw json.RawMessage, path string, scope compileScope) (string, mage.ValueSource, error) {
	node, err := decodeTaggedNode(raw, "_Comparison", path)
	if err != nil {
		return "", nil, err
	}
	switch node.Tag {
	case "EqualTo", "LessThan", "LessThanOrEqualTo", "GreaterThan", "GreaterThanOrEqualTo":
		val, err := compileValueSource(node.Args, node.argsPath(), scope)
		if err != nil {
			return "", nil, err
		}
		return node.Tag, val, nil
	default:
		return "", nil, node.unsupported()
	}
}
