package mtgish

import (
	"encoding/json"
	"strings"

	"github.com/benprew/mage-go/pkg/mage"
)

func compileTriggerRule(node taggedNode) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	spec, selfEntry, err := compileTrigger(args[0], indexPath(node.argsPath(), 0))
	if err != nil {
		return nil, err
	}
	target, effects, err := compileActions(args[1], indexPath(node.argsPath(), 1), compileScope{selfEntry: selfEntry})
	if err != nil {
		return nil, err
	}
	parts := []any{mage.WithEffects(effects...)}
	if target != nil {
		parts = append(parts, mage.WithTarget(target))
	}
	return mage.NewTriggeredAbility(spec, parts...), nil
}

func compileTrigger(raw json.RawMessage, path string) (mage.TriggerSpec, bool, error) {
	node, err := decodeTaggedNode(raw, "_Trigger", path)
	if err != nil {
		return nil, false, err
	}
	switch node.Tag {
	case "WhenAPermanentEntersTheBattlefield":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), compileScope{})
		if err != nil {
			return nil, false, err
		}
		return mage.WhenPermanentEntersBattlefield(filter), isSelfPermanentFilter(node.Args), nil
	case "WhenAPermanentDies":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), compileScope{})
		if err != nil {
			return nil, false, err
		}
		return mage.WhenPermanentDies(filter), false, nil
	case "WhenAPlayerCastsASpell":
		args, err := node.tuple(2)
		if err != nil {
			return nil, false, err
		}
		who, err := decodeTaggedNode(args[0], "_Players", indexPath(node.argsPath(), 0))
		if err != nil {
			return nil, false, err
		}
		var players mage.PlayerSelector
		switch who.Tag {
		case "AnyPlayer":
			if err := who.rejectArgs(); err != nil {
				return nil, false, err
			}
			players = mage.SelectEachPlayer()
		case "SinglePlayer":
			if err := requireNullaryTag(who.Args, "_Player", "You", who.argsPath()); err != nil {
				return nil, false, err
			}
			players = mage.SelectController()
		default:
			return nil, false, who.unsupported()
		}
		filter, err := compileObjectFilter(args[1], "_Spells", indexPath(node.argsPath(), 1), compileScope{})
		if err != nil {
			return nil, false, err
		}
		return mage.WhenPlayerCastsSpell(players, filter), false, nil
	case "AtTheBeginningOfAPlayersUpkeep":
		if err := requireControllerPlayers(node.Args, node.argsPath()); err != nil {
			return nil, false, err
		}
		return mage.AtBeginningOfUpkeep(mage.SelectController()), false, nil
	case "Or":
		var children []json.RawMessage
		if err := node.decodeArgs(&children); err != nil {
			return nil, false, err
		}
		if len(children) == 0 {
			return nil, false, node.errorAt(node.argsPath(), InvalidInput, "expected at least one trigger")
		}
		specs := make([]mage.TriggerSpec, len(children))
		selfEntry := true
		for i, child := range children {
			spec, entry, err := compileTrigger(child, indexPath(node.argsPath(), i))
			if err != nil {
				return nil, false, err
			}
			specs[i] = spec
			selfEntry = selfEntry && entry
		}
		return mage.TriggerOr(specs...), selfEntry, nil
	default:
		return nil, false, node.unsupported()
	}
}

func isSelfPermanentFilter(raw json.RawMessage) bool {
	subject, err := expectTag(raw, "_Permanents", "SinglePermanent", "")
	if err != nil {
		return false
	}
	return requireNullaryTag(subject.Args, "_Permanent", "ThisPermanent", "") == nil
}

func compileOptionalPaymentCost(payment taggedNode) (*mage.ManaCostPayment, error) {
	costNode, err := expectTag(payment.Args, "_Cost", "PayMana", payment.argsPath())
	if err != nil {
		return nil, err
	}
	return compileManaPayment(costNode)
}

func compilePaymentBranch(branch taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := branch.tuple(2)
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[0], "_Condition", "CostWasPaid", indexPath(branch.argsPath(), 0)); err != nil {
		return nil, err
	}
	actionsPath := indexPath(branch.argsPath(), 1)
	effects, err := compileActionList(args[1], actionsPath, scope)
	if err != nil {
		return nil, err
	}
	if len(effects) == 0 {
		return nil, branch.errorAt(actionsPath, InvalidInput, "expected at least one action")
	}
	if len(effects) == 1 {
		return effects[0], nil
	}
	names := make([]string, len(effects))
	for i, action := range effects {
		names[i] = action.Text()
	}
	return mage.CompositeEffects(strings.Join(names, ", then "), effects...), nil
}
