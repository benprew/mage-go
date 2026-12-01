package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileDamageSourceChoice(choice taggedNode) (core.Color, error) {
	filter, err := expectTag(choice.Args, "_DamageSources", "IsColor", choice.argsPath())
	if err != nil {
		return 0, err
	}
	return compileColor(filter.Args, filter.argsPath())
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

func compileCombatPrevention(node taggedNode) (mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[0], "_EventPreventDamage", "CombatDamageWouldBeDealt", node.argPath(0)); err != nil {
		return nil, err
	}
	if err := requirePreventThatDamage(node, args[1], node.argPath(1)); err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[2], "_Expiration", "UntilEndOfTurn", node.argPath(2)); err != nil {
		return nil, err
	}
	return mage.PreventAllCombatDamage(), nil
}

func requirePreventThatDamage(prevention taggedNode, raw json.RawMessage, path string) error {
	action, err := prevention.singleListItem(raw, path, "expected one prevention action")
	if err != nil {
		return err
	}
	return requireNullaryTag(action, "_ActionPreventDamage", "PreventThatDamage", indexPath(path, 0))
}
