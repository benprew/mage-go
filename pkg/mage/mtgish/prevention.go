package mtgish

import (
	"encoding/json"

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
	future, err := expectTag(args[0], "_FutureEventPreventDamage", "NextTimeDamageWouldBeDealtThisTurnBySourceToRecipient", indexPath(prevention.argsPath(), 0))
	if err != nil {
		return err
	}
	match, err := future.tuple(2)
	if err != nil {
		return err
	}
	if err := requireNullaryTag(match[0], "_SingleDamageSource", "TheChosenDamageSource", indexPath(future.argsPath(), 0)); err != nil {
		return err
	}
	recipient, err := expectTag(match[1], "_SingleDamageRecipient", "Player", indexPath(future.argsPath(), 1))
	if err != nil {
		return err
	}
	if err := requireNullaryTag(recipient.Args, "_Player", "You", recipient.argsPath()); err != nil {
		return err
	}
	actionsPath := indexPath(prevention.argsPath(), 1)
	var actions []json.RawMessage
	if err := decodeValue(args[1], actionsPath, &actions); err != nil {
		return err
	}
	if len(actions) != 1 {
		return prevention.errorAt(actionsPath, UnsupportedConstruct, "expected one prevention action")
	}
	return requireNullaryTag(actions[0], "_ActionPreventDamage", "PreventThatDamage", indexPath(actionsPath, 0))
}
