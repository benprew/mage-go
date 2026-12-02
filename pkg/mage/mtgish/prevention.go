package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileDamageSourceChoice(choice taggedNode) (core.Color, error) {
	filter, err := decodeTaggedNode(choice.Args, "_DamageSources", choice.argsPath())
	if err != nil {
		return 0, err
	}
	switch filter.Tag {
	case "AnyDamageSource":
		return core.AnyColor, filter.rejectArgs()
	case "IsColor":
		return compileColor(filter.Args, filter.argsPath())
	default:
		return 0, filter.unsupported()
	}
}

func validateSourcePrevention(prevention taggedNode) error {
	args, err := prevention.tuple(2)
	if err != nil {
		return err
	}
	future, err := expectTag(args[0], "_FutureEventPreventDamage", "NextTimeDamageWouldBeDealtThisTurnBySourceToRecipient", prevention.argPath(0))
	if err != nil {
		return err
	}
	match, err := future.tuple(2)
	if err != nil {
		return err
	}
	if err := requireNullaryTag(match[0], "_SingleDamageSource", "TheChosenDamageSource", future.argPath(0)); err != nil {
		return err
	}
	recipient, err := expectTag(match[1], "_SingleDamageRecipient", "Player", future.argPath(1))
	if err != nil {
		return err
	}
	if err := requireNullaryTag(recipient.Args, "_Player", "You", recipient.argsPath()); err != nil {
		return err
	}
	return requirePreventThatDamage(prevention, args[1], prevention.argPath(1))
}

func compileAmountPrevention(prevention taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := prevention.tuple(2)
	if err != nil {
		return nil, err
	}
	future, err := expectTag(args[0], "_FutureEventPreventDamage", "NextAmountOfDamageThatWouldBeDealtThisTurnToRecipient", prevention.argPath(0))
	if err != nil {
		return nil, err
	}
	match, err := future.tuple(2)
	if err != nil {
		return nil, err
	}
	amount, err := compileValueSource(match[0], future.argPath(0), scope)
	if err != nil {
		return nil, err
	}
	recipient, err := compileSingleDamageRecipient(match[1], future.argPath(1), scope)
	if err != nil {
		return nil, err
	}
	if err := requirePreventThatDamage(prevention, args[1], prevention.argPath(1)); err != nil {
		return nil, err
	}
	return mage.PreventDamageToRecipient(recipient, amount), nil
}

func compileSingleDamageRecipient(raw json.RawMessage, path string, scope compileScope) (mage.DamageRecipientSelector, error) {
	ref, err := decodeTaggedNode(raw, "_SingleDamageRecipient", path)
	if err != nil {
		return nil, err
	}
	switch ref.Tag {
	case "Ref_AnyTarget":
		idx, err := scope.targetIndex(ref, "AnyTarget")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	case "Ref_TargetPlayerOrPermanent":
		idx, err := scope.targetIndex(ref, "TargetPlayerOrPermanent")
		if err != nil {
			return nil, err
		}
		return mage.TargetGroup(idx), nil
	case "Permanent":
		return compilePermanent(ref.Args, ref.argsPath(), scope)
	case "Player":
		return compilePlayer(ref.Args, ref.argsPath(), scope)
	default:
		return nil, ref.unsupported()
	}
}

func compileCombatPrevention(node taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	event, err := decodeTaggedNode(args[0], "_EventPreventDamage", node.argPath(0))
	if err != nil {
		return nil, err
	}
	if err := requirePreventThatDamage(node, args[1], node.argPath(1)); err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[2], "_Expiration", "UntilEndOfTurn", node.argPath(2)); err != nil {
		return nil, err
	}
	switch event.Tag {
	case "CombatDamageWouldBeDealt":
		return mage.PreventAllCombatDamage(), event.rejectArgs()
	case "CombatDamageWouldBeDealtByCreature":
		perm, err := compilePermanent(event.Args, event.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PreventCombatDamageByObjects(perm), nil
	default:
		return nil, event.unsupported()
	}
}

func requirePreventThatDamage(prevention taggedNode, raw json.RawMessage, path string) error {
	action, err := prevention.singleListItem(raw, path, "expected one prevention action")
	if err != nil {
		return err
	}
	return requireNullaryTag(action, "_ActionPreventDamage", "PreventThatDamage", indexPath(path, 0))
}
