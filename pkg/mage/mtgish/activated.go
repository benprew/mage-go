package mtgish

import (
	"encoding/json"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileActivatedRule(node taggedNode) (mage.Ability, error) {
	count := 2
	if node.Tag == "ActivatedWithModifiers" {
		count = 3
	}
	args, err := node.tuple(count)
	if err != nil {
		return nil, err
	}
	costs, err := compileCosts(args[0], node.argPath(0))
	if err != nil {
		return nil, err
	}
	var modifiers []mage.ActionOption
	if count == 3 {
		modifier, err := compileActivationModifier(args[2], node.argPath(2))
		if err != nil {
			return nil, err
		}
		modifiers = append(modifiers, modifier)
	}
	return compileActionDefinition(args[1], node.argPath(1), mage.ActionActivated, costs, modifiers...)
}

func compileActivationModifier(raw json.RawMessage, path string) (mage.ActionOption, error) {
	node, err := decodeTaggedNode(raw, "_ActivateModifier", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "ActivateOnlyAsASorcery":
		return mage.WithSorcerySpeed(), node.rejectArgs()
	case "ActivateOnlyOnceEachTurn":
		return mage.WithOncePerTurn(), node.rejectArgs()
	case "ActivateNoMoreThanNumberTimesEachTurn":
		limit, err := compileInteger(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		if limit <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "activation limit must be positive")
		}
		return mage.WithMaxActivationsPerTurn(limit), nil
	case "OtherPlayersMayActivate":
		return mage.WithAnyPlayerMay(), requireNullaryTag(node.Args, "_Players", "AnyPlayer", node.argsPath())
	case "ActivateOnlyIf":
		return compileActivationCondition(node.Args, node.argsPath())
	default:
		return nil, node.unsupported()
	}
}

func compileActivationCondition(raw json.RawMessage, path string) (mage.ActionOption, error) {
	node, err := decodeTaggedNode(raw, "_Condition", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "IsDuringUpkeep":
		return mage.WithUpkeepOnly(), node.rejectArgs()
	case "IsDuringEndOfCombatStep":
		return mage.WithStepOnly(core.EndCombat), node.rejectArgs()
	case "PlayerPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_Player", "You", node.argPath(0)); err != nil {
			return nil, err
		}
		return compileActivationPlayerFilter(args[1], node.argPath(1))
	case "PermanentPassesFilter":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_Permanent", "ThisPermanent", node.argPath(0)); err != nil {
			return nil, err
		}
		filter, err := expectTag(args[1], "_Permanents", "PowerIs", node.argPath(1))
		if err != nil {
			return nil, err
		}
		minimum, err := compileActivationNumber(filter, "GreaterThanOrEqualTo")
		if err != nil {
			return nil, err
		}
		return mage.WithActivationCondition(func(g *mage.Game, source *mage.Permanent, _ uuid.UUID) bool {
			return source != nil && source.CurrentPower(g) >= minimum
		}), nil
	default:
		return nil, node.unsupported()
	}
}

func compileActivationPlayerFilter(raw json.RawMessage, path string) (mage.ActionOption, error) {
	node, err := decodeTaggedNode(raw, "_Players", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "IsTheirTurn":
		return mage.WithYourTurnOnly(), node.rejectArgs()
	case "IsTheirUpkeep":
		return mage.WithActivationCondition(func(g *mage.Game, _ *mage.Permanent, player uuid.UUID) bool {
			active := g.ActivePlayer()
			return g.GetStep() == core.Upkeep && active != nil && active.PlayerID() == player
		}), node.rejectArgs()
	case "NumCardsInHandIs":
		count, err := compileActivationNumber(node, "EqualTo")
		if err != nil {
			return nil, err
		}
		if count < 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "hand size must be nonnegative")
		}
		return mage.WithActivationCondition(func(g *mage.Game, _ *mage.Permanent, player uuid.UUID) bool {
			controller := g.GetPlayer(player)
			return controller != nil && len(controller.Hand()) == count
		}), nil
	default:
		return nil, node.unsupported()
	}
}

func compileActivationNumber(node taggedNode, comparison string) (int, error) {
	value, err := expectTag(node.Args, "_Comparison", comparison, node.argsPath())
	if err != nil {
		return 0, err
	}
	return compileInteger(value.Args, value.argsPath())
}
