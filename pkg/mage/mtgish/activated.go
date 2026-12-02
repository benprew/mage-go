package mtgish

import (
	"encoding/json"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileActivatedRule(node taggedNode, aura bool) (mage.Ability, error) {
	return compileActivatedRuleWithZone(node, aura, false)
}

func compileActivatedRuleWithZone(node taggedNode, aura, fromGraveyard bool) (mage.Ability, error) {
	count := 2
	if node.Tag == "ActivatedWithModifiers" {
		count = 3
	}
	args, err := node.tuple(count)
	if err != nil {
		return nil, err
	}
	scope := compileScope{aura: aura, fromGraveyard: fromGraveyard, allowXCost: true}
	costs, err := compileCostsWithScope(args[0], node.argPath(0), &scope)
	if err != nil {
		return nil, err
	}
	var modifiers []mage.ActionOption
	if fromGraveyard {
		modifiers = append(modifiers, mage.WithActivationZone(core.ZoneGraveyard))
	}
	if count == 3 {
		mods, err := compileActivationModifiers(args[2], node.argPath(2), fromGraveyard)
		if err != nil {
			return nil, err
		}
		modifiers = append(modifiers, mods...)
	}
	return compileActionDefinition(args[1], node.argPath(1), mage.ActionActivated, costs, scope, modifiers...)
}

func compileActivationModifiers(raw json.RawMessage, path string, fromGraveyard bool) ([]mage.ActionOption, error) {
	node, err := decodeTaggedNode(raw, "_ActivateModifier", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "And":
		parts, err := node.nonemptyArgs("expected at least one activation modifier")
		if err != nil {
			return nil, err
		}
		var opts []mage.ActionOption
		for i, part := range parts {
			child, err := compileActivationModifiers(part, node.argPath(i), fromGraveyard)
			if err != nil {
				return nil, err
			}
			opts = append(opts, child...)
		}
		return opts, nil
	case "ActivateOnlyAsASorcery":
		return []mage.ActionOption{mage.WithSorcerySpeed()}, node.rejectArgs()
	case "ActivateOnlyOnceEachTurn":
		return []mage.ActionOption{mage.WithOncePerTurn()}, node.rejectArgs()
	case "ActivateOnlyDuringTheirTurn":
		return []mage.ActionOption{mage.WithYourTurnOnly()}, node.rejectArgs()
	case "ActivateNoMoreThanNumberTimesEachTurn":
		limit, err := compileInteger(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		if limit <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "activation limit must be positive")
		}
		return []mage.ActionOption{mage.WithMaxActivationsPerTurn(limit)}, nil
	case "OtherPlayersMayActivate":
		return []mage.ActionOption{mage.WithAnyPlayerMay()}, requireNullaryTag(node.Args, "_Players", "AnyPlayer", node.argsPath())
	case "ActivateOnlyIf":
		opt, err := compileActivationCondition(node.Args, node.argsPath(), fromGraveyard)
		if err != nil {
			return nil, err
		}
		return []mage.ActionOption{opt}, nil
	default:
		return nil, node.unsupported()
	}
}

func compileActivationCondition(raw json.RawMessage, path string, fromGraveyard bool) (mage.ActionOption, error) {
	node, err := decodeTaggedNode(raw, "_Condition", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "IsDuringUpkeep":
		return mage.WithUpkeepOnly(), node.rejectArgs()
	case "IsDuringDrawStep":
		return mage.WithStepOnly(core.Draw), node.rejectArgs()
	case "IsDuringEndOfCombatStep":
		return mage.WithStepOnly(core.EndCombat), node.rejectArgs()
	case "CardIsInPlayersGraveyard":
		if !fromGraveyard {
			return nil, node.unsupported()
		}
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_CardInGraveyards", "ThisGraveyardCard", node.argPath(0)); err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[1], "_Player", "You", node.argPath(1)); err != nil {
			return nil, err
		}
		return mage.WithActivationZone(core.ZoneGraveyard), nil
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
		filter, err := compileThisPermanentFilter(node, compileScope{})
		if err != nil {
			return nil, err
		}
		return mage.WithActivationCondition(func(g *mage.Game, source *mage.Permanent, player uuid.UUID) bool {
			if source == nil {
				return false
			}
			return filter.Match(source, g, mage.AbilityContext{SourceID: source.ID(), Controller: player})
		}), nil
	default:
		cond, err := compileCondition(raw, path, compileScope{fromGraveyard: fromGraveyard})
		if err != nil {
			return nil, err
		}
		return mage.WithActivationCondition(func(g *mage.Game, source *mage.Permanent, player uuid.UUID) bool {
			var srcID uuid.UUID
			if source != nil {
				srcID = source.ID()
			}
			return cond.Check(mage.NewEffectContext(g, srcID, player, nil))
		}), nil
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
