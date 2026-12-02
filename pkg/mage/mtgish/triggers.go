package mtgish

import (
	"encoding/json"
	"strings"

	"github.com/benprew/mage-go/pkg/mage"
)

func compileTriggerRule(node taggedNode, aura bool) (mage.Ability, error) {
	count := 2
	if node.Tag == "TriggerI" {
		count = 3
	}
	args, err := node.tuple(count)
	if err != nil {
		return nil, err
	}
	spec, scope, err := compileTrigger(args[0], node.argPath(0), aura)
	if err != nil {
		return nil, err
	}
	var sourceFilter mage.ObjectFilter
	var hasSourceFilter bool
	var interveningCond mage.GameCondition
	if count == 3 {
		if f, ok, err := tryInterveningSourceFilter(args[1], node.argPath(1), scope); err != nil {
			return nil, err
		} else if ok {
			sourceFilter = f
			hasSourceFilter = true
		} else {
			interveningCond, err = compileCondition(args[1], node.argPath(1), scope)
			if err != nil {
				return nil, err
			}
		}
	}
	actionsNode, err := decodeTaggedNode(args[count-1], "_Actions", node.argPath(count-1))
	if err != nil {
		return nil, err
	}
	var trigger *mage.GenericTriggered
	if actionsNode.Tag == "Modal_ChooseOne" {
		modes, err := compileModalActions(actionsNode, scope)
		if err != nil {
			return nil, err
		}
		trigger = mage.NewTriggeredAbility(spec).WithModes(modes...)
	} else {
		targets, effects, err := compileActionsNode(actionsNode, scope)
		if err != nil {
			return nil, err
		}
		parts := []any{mage.WithEffects(effects...)}
		for _, target := range targets {
			parts = append(parts, mage.WithTarget(target))
		}
		trigger = mage.NewTriggeredAbility(spec, parts...)
	}
	if hasSourceFilter {
		trigger.WithInterveningSourceFilter(sourceFilter)
	} else if interveningCond != nil {
		trigger.WithInterveningCondition(interveningCond)
	}
	return trigger, nil
}

func tryInterveningSourceFilter(raw json.RawMessage, path string, scope compileScope) (mage.ObjectFilter, bool, error) {
	node, err := decodeTaggedNode(raw, "_Condition", path)
	if err != nil {
		return mage.ObjectFilter{}, false, err
	}
	if node.Tag != "PermanentPassesFilter" {
		return mage.ObjectFilter{}, false, nil
	}
	args, err := node.tuple(2)
	if err != nil {
		return mage.ObjectFilter{}, false, err
	}
	permNode, err := decodeTaggedNode(args[0], "_Permanent", node.argPath(0))
	if err != nil {
		return mage.ObjectFilter{}, false, err
	}
	if permNode.Tag != "ThisPermanent" {
		return mage.ObjectFilter{}, false, nil
	}
	if err := permNode.rejectArgs(); err != nil {
		return mage.ObjectFilter{}, false, err
	}
	filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
	if err != nil {
		return mage.ObjectFilter{}, false, err
	}
	return filter, true, nil
}

func compileTrigger(raw json.RawMessage, path string, aura bool) (mage.TriggerSpec, compileScope, error) {
	scope := compileScope{aura: aura}
	node, err := decodeTaggedNode(raw, "_Trigger", path)
	if err != nil {
		return nil, scope, err
	}
	switch node.Tag {
	case "WhenAPermanentEntersTheBattlefield", "WhenAPermanentDies", "WhenAPermanentLeavesTheBattlefield":
		subject, err := decodeTaggedNode(node.Args, "_Permanents", node.argsPath())
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileFilterNode(subject, compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventPermanent = true
		switch node.Tag {
		case "WhenAPermanentDies":
			return mage.WhenPermanentDies(filter), scope, nil
		case "WhenAPermanentLeavesTheBattlefield":
			return mage.WhenPermanentLeavesBattlefield(filter), scope, nil
		default:
			scope.selfEntry = isSingleThisPermanent(subject)
			return mage.WhenPermanentEntersBattlefield(filter), scope, nil
		}
	case "WhenAPermanentIsPutIntoAPlayersGraveyard":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		owners, err := compileTriggerPlayers(args[1], node.argPath(1))
		if err != nil {
			return nil, scope, err
		}
		scope.eventPermanent = true
		scope.eventGraveyardCard = true
		return mage.WhenPermanentPutIntoGraveyard(filter, owners), scope, nil
	case "WhenACreatureAttacks", "WhenACreatureBlocks":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventCreature = true
		if node.Tag == "WhenACreatureBlocks" {
			return mage.WhenCreatureBlocks(filter), scope, nil
		}
		scope.eventDefendingPlayer = true
		return mage.WhenCreatureAttacks(filter), scope, nil
	case "WhenAPlayerPlaysALand":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		players, err := compileTriggerPlayers(args[0], node.argPath(0))
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventPlayer = true
		scope.eventPermanent = true
		return mage.WhenLandPlayed(players, filter), scope, nil
	case "WhenACreatureBecomesBlocked", "WhenACreatureAttacksAndIsntBlocked":
		subject, err := decodeTaggedNode(node.Args, "_Permanents", node.argsPath())
		if err != nil {
			return nil, scope, err
		}
		if !isSingleThisPermanent(subject) {
			return nil, scope, subject.errorAt(subject.path, UnsupportedConstruct, "expected ThisPermanent for combat state trigger")
		}
		filter, err := compileFilterNode(subject, compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.selfCombat = true
		scope.eventPlayer = true
		if node.Tag == "WhenACreatureAttacksAndIsntBlocked" {
			return mage.WhenSourceAttacksAndIsntBlocked(filter), scope, nil
		}
		return mage.WhenSourceBecomesBlocked(filter), scope, nil
	case "WhenACreatureBecomesBlockedByACreature":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		attackerFilter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		blockerFilter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventBlockedByPair = true
		return mage.WhenCreatureBlocksPair(blockerFilter, attackerFilter), scope, nil
	case "WhenACreatureBlocksACreature":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		blockerFilter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		attackerFilter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventBlockerPair = true
		return mage.WhenCreatureBlocksPair(blockerFilter, attackerFilter), scope, nil
	case "WhenAPermanentBecomesTheTargetOfASpellOrAbility":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		if err := requireNullaryTag(args[1], "_SpellsAndAbilities", "AnySpellOrAbility", node.argPath(1)); err != nil {
			return nil, scope, err
		}
		scope.eventTargetPermanent = true
		return mage.WhenPermanentBecomesTarget(filter), scope, nil
	case "WhenAPermanentIsDealtDamage":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		scope.eventTargetPermanent = true
		scope.eventDamageAmount = true
		return mage.WhenPermanentIsDealtDamage(filter), scope, nil
	case "WhenAPermanentDealsDamageToAPlayer", "WhenAPermanentDealsCombatDamageToAPlayer":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileObjectFilter(args[0], "_Permanents", node.argPath(0), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		players, err := compileTriggerPlayers(args[1], node.argPath(1))
		if err != nil {
			return nil, scope, err
		}
		scope.eventDamagePlayer = true
		combatOnly := node.Tag == "WhenAPermanentDealsCombatDamageToAPlayer"
		return mage.WhenPermanentDealsDamageToPlayer(filter, players, combatOnly), scope, nil
	case "WhenAPlayerCastsASpell":
		args, err := node.tuple(2)
		if err != nil {
			return nil, scope, err
		}
		players, err := compileTriggerPlayers(args[0], node.argPath(0))
		if err != nil {
			return nil, scope, err
		}
		filter, err := compileObjectFilter(args[1], "_Spells", node.argPath(1), compileScope{aura: aura})
		if err != nil {
			return nil, scope, err
		}
		return mage.WhenPlayerCastsSpell(players, filter), compileScope{aura: aura, eventPlayer: true, eventSpell: true}, nil
	case "AtTheBeginningOfAPlayersUpkeep", "AtTheBeginningOfAPlayersDrawStep", "AtTheBeginningOfAPlayersEndStep":
		players, err := compileTriggerPlayers(node.Args, node.argsPath())
		if err != nil {
			return nil, scope, err
		}
		scope.eventPlayer = true
		switch node.Tag {
		case "AtTheBeginningOfAPlayersUpkeep":
			return mage.AtBeginningOfUpkeep(players), scope, nil
		case "AtTheBeginningOfAPlayersDrawStep":
			return mage.AtBeginningOfDrawStep(players), scope, nil
		default:
			return mage.AtBeginningOfEndStep(players), scope, nil
		}
	case "Or":
		children, err := node.nonemptyArgs("expected at least one trigger")
		if err != nil {
			return nil, scope, err
		}
		specs := make([]mage.TriggerSpec, len(children))
		scope = compileScope{
			aura:                 aura,
			selfEntry:            true,
			selfCombat:           true,
			eventPlayer:          true,
			eventDamagePlayer:    true,
			eventCreature:        true,
			eventPermanent:       true,
			eventTargetPermanent: true,
			eventBlockerPair:     true,
			eventBlockedByPair:   true,
			eventDamageAmount:    true,
			eventGraveyardCard:   true,
			eventSpell:           true,
		}
		for i, child := range children {
			spec, childScope, err := compileTrigger(child, node.argPath(i), aura)
			if err != nil {
				return nil, scope, err
			}
			specs[i] = spec
			scope.selfEntry = scope.selfEntry && childScope.selfEntry
			scope.selfCombat = scope.selfCombat && childScope.selfCombat
			scope.eventPlayer = scope.eventPlayer && childScope.eventPlayer
			scope.eventDamagePlayer = scope.eventDamagePlayer && childScope.eventDamagePlayer
			scope.eventCreature = scope.eventCreature && childScope.eventCreature
			scope.eventPermanent = scope.eventPermanent && childScope.eventPermanent
			scope.eventTargetPermanent = scope.eventTargetPermanent && childScope.eventTargetPermanent
			scope.eventBlockerPair = scope.eventBlockerPair && childScope.eventBlockerPair
			scope.eventBlockedByPair = scope.eventBlockedByPair && childScope.eventBlockedByPair
			scope.eventDamageAmount = scope.eventDamageAmount && childScope.eventDamageAmount
			scope.eventGraveyardCard = scope.eventGraveyardCard && childScope.eventGraveyardCard
			scope.eventSpell = scope.eventSpell && childScope.eventSpell
		}
		return mage.TriggerOr(specs...), scope, nil
	default:
		return nil, scope, node.unsupported()
	}
}

func isSingleThisPermanent(subject taggedNode) bool {
	return subject.Tag == "SinglePermanent" &&
		requireNullaryTag(subject.Args, "_Permanent", "ThisPermanent", subject.argsPath()) == nil
}

func compileTriggerPlayers(raw json.RawMessage, path string) (mage.PlayerSelector, error) {
	node, err := decodeTaggedNode(raw, "_Players", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "AnyPlayer":
		return mage.SelectEachPlayer(), node.rejectArgs()
	case "Opponent":
		return mage.SelectEachOpponent(), node.rejectArgs()
	case "SinglePlayer":
		return mage.SelectController(), requireNullaryTag(node.Args, "_Player", "You", node.argsPath())
	default:
		return nil, node.unsupported()
	}
}

func compilePaymentBranch(branch taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := branch.tuple(2)
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[0], "_Condition", "CostWasPaid", branch.argPath(0)); err != nil {
		return nil, err
	}
	actionsPath := branch.argPath(1)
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
