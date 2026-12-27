package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileEffect(node taggedNode, scope compileScope) (mage.Effect, error) {
	switch node.Tag {
	case "PutCounters":
		return compileCounterPlacement(node, scope)
	case "CreateTokens":
		return compileCreateTokens(node, scope)
	case "CreatePreventDamageUntil":
		return compileCombatPrevention(node, scope)
	case "SpellDealsDamage":
		return compileDamage(node, scope, true)
	case "SpellDealsDistributedDamage":
		if !scope.spell || scope.distributedTotal == nil {
			return nil, node.unsupported()
		}
		if err := requireNullaryTag(node.Args, "_Spell", "ThisSpell", node.argsPath()); err != nil {
			return nil, err
		}
		return mage.DealDividedDamage(scope.distributedTotal), nil
	case "PermanentDealsDamage":
		return compileDamage(node, scope, false)
	case "RegeneratePermanent":
		if !scope.spell && requireNullaryTag(node.Args, "_Permanent", "ThisPermanent", node.argsPath()) == nil {
			return mage.RegenerateSource(), nil
		}
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.RegenerateObjects(objects), nil
	case "SacrificePermanent":
		if scope.spell {
			return nil, node.unsupported()
		}
		perm, err := decodeTaggedNode(node.Args, "_Permanent", node.argsPath())
		if err != nil {
			return nil, err
		}
		switch perm.Tag {
		case "ThisPermanent":
			return mage.SacrificeSource(), perm.rejectArgs()
		case "ThatEnteringPermanent":
			if scope.selfEntry {
				return mage.SacrificeSource(), perm.rejectArgs()
			}
		default:
			objects, err := compilePermanent(node.Args, node.argsPath(), scope)
			if err != nil {
				return nil, err
			}
			return mage.MoveObjects(objects, core.ZoneGraveyard, mage.AsSacrificeBy(mage.ObjectController(objects))), nil
		}
		return nil, perm.unsupported()
	case "PutPermanentIntoItsOwnersHand":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.MoveObjects(objects, core.ZoneHand), nil
	case "PutEachPermanentIntoItsOwnersHand":
		objects, err := compileBattlefieldObjects(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.MoveObjects(objects, core.ZoneHand), nil
	case "PutPermanentOnTopOfOwnersLibrary":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.MoveObjects(objects, core.ZoneLibrary), nil
	case "PutGraveyardCardOntoBattlefield":
		return compilePutGraveyardCardOntoBattlefield(node, scope)
	case "PutGraveyardCardOnTopOfLibrary":
		card, err := compileGraveyardCard(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PutGraveyardCardOnTopOfLibrary(card), nil
	case "ReturnGraveyardCardToHand":
		if !scope.fromGraveyard {
			return nil, node.unsupported()
		}
		if err := requireNullaryTag(node.Args, "_CardInGraveyards", "ThisGraveyardCard", node.argsPath()); err != nil {
			return nil, err
		}
		return mage.ReturnSourceToHand(), nil
	case "Exile":
		return compileExileAction(node, scope)
	case "DestroyPermanent":
		return compileDestroy(node, scope, compilePermanent)
	case "DestroyPermanentNoRegen":
		return compileDestroy(node, scope, compilePermanent, mage.WithoutRegeneration())
	case "DestroyEachPermanent":
		return compileDestroy(node, scope, compileBattlefieldObjects)
	case "DestroyEachPermanentNoRegen":
		return compileDestroy(node, scope, compileBattlefieldObjects, mage.WithoutRegeneration())
	case "CounterSpell":
		spell, err := compileSpell(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.CounterSelectedSpell(spell), nil
	case "TapPermanent", "UntapPermanent":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		if node.Tag == "UntapPermanent" {
			return mage.UntapObjects(objects), nil
		}
		return mage.TapObjects(objects), nil
	case "TapEachPermanent", "UntapEachPermanent":
		objects, err := compileBattlefieldObjects(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		if node.Tag == "UntapEachPermanent" {
			return mage.UntapObjects(objects), nil
		}
		return mage.TapObjects(objects), nil
	case "TapOrUntapPermanent":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.TapOrUntapObjects(objects), nil
	case "PhaseOutPermanent":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PhaseOutObjects(objects), nil
	case "PermanentDoesntUntapDuringControllersNextUntap":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.SkipNextUntapTarget().Targeting(objects), nil
	case "PutGraveyardCardIntoHand":
		if err := scope.requireTargetArgument(node, "_CardInGraveyards", "TargetGraveyardCard"); err != nil {
			return nil, err
		}
		return mage.ReturnFromGraveyardToHandTarget(), nil
	case "DrawACard", "DrawNumberCards", "GainLife", "GainLifeForEach", "LoseLife", "DiscardACard", "DiscardACardAtRandom", "DiscardNumberCards", "DiscardNumberCardsAtRandom", "MillNumberCards", "SacrificeAPermanent", "SacrificeNumberPermanents", "PutAPermanentIntoItsOwnersHand", "GainControlOfPermanent", "GainControlOfPermanentUntil", "TakeAnExtraTurn":
		return compilePlayerEffect(node, mage.SelectController(), scope)
	case "PlayerAction":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		player, err := compilePlayer(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		action, err := decodeTaggedNode(args[1], "_Action", node.argPath(1))
		if err != nil {
			return nil, err
		}
		return compilePlayerEffect(action, player, scope)
	case "EachPlayerAction":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		players, err := compileTriggerPlayers(args[0], node.argPath(0))
		if err != nil {
			return nil, err
		}
		action, err := decodeTaggedNode(args[1], "_Action", node.argPath(1))
		if err != nil {
			return nil, err
		}
		return compilePlayerEffect(action, players, scope)
	case "MayAction":
		inner, err := decodeTaggedNode(node.Args, "_Action", node.argsPath())
		if err != nil {
			return nil, err
		}
		effect, err := compileEffect(inner, scope)
		if err != nil {
			return nil, err
		}
		return mage.MayEffect(effect), nil
	case "CreateFutureTrigger":
		return compileFutureTrigger(node, scope)
	case "SearchLibrary":
		return compileSearchLibrary(node, scope)
	case "AddManaRepeated":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_ManaProduce", "AnyManaColor", node.argPath(0)); err != nil {
			return nil, err
		}
		amount, err := compileInteger(args[1], node.argPath(1))
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argPath(1), InvalidInput, "mana amount must be positive")
		}
		return mage.AddAnyMana(amount, core.AnyColor), nil
	default:
		return nil, node.unsupported()
	}
}

func compileDestroy(node taggedNode, scope compileScope, selectObjects func(json.RawMessage, string, compileScope) (mage.ObjectSelector, error), options ...mage.DestroyOpt) (mage.Effect, error) {
	objects, err := selectObjects(node.Args, node.argsPath(), scope)
	if err != nil {
		return nil, err
	}
	return mage.Destroy(objects, options...), nil
}

func compileExileAction(node taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	flagsPath := node.argPath(1)
	var flags []json.RawMessage
	if err := decodeValue(args[1], flagsPath, &flags); err != nil {
		return nil, withNode(err, node)
	}
	if len(flags) != 0 {
		flag, err := decodeTaggedNode(flags[0], "_ExileFlag", indexPath(flagsPath, 0))
		if err != nil {
			return nil, err
		}
		return nil, flag.unsupported()
	}
	itemsPath := node.argPath(0)
	rawItem, err := node.singleListItem(args[0], itemsPath, "expected one exile target")
	if err != nil {
		return nil, withNode(err, node)
	}
	item, err := decodeTaggedNode(rawItem, "_Exilable", indexPath(itemsPath, 0))
	if err != nil {
		return nil, err
	}
	var objects mage.ObjectSelector
	switch item.Tag {
	case "Permanent":
		objects, err = compilePermanent(item.Args, item.argsPath(), scope)
	case "EachPermanent":
		objects, err = compileBattlefieldObjects(item.Args, item.argsPath(), scope)
	case "CardInGraveyards":
		if !scope.fromGraveyard {
			return nil, item.unsupported()
		}
		if err := requireNullaryTag(item.Args, "_CardInGraveyards", "ThisGraveyardCard", item.argsPath()); err != nil {
			return nil, err
		}
		return mage.ExileSourceFromGraveyard(), nil
	default:
		return nil, item.unsupported()
	}
	if err != nil {
		return nil, err
	}
	return mage.MoveObjects(objects, core.ZoneExile), nil
}

func compilePlayerEffect(node taggedNode, player mage.PlayerSelector, scope compileScope) (mage.Effect, error) {
	switch node.Tag {
	case "DrawACard":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.DrawForPlayers(player, mage.Fixed(1)), nil
	case "DrawNumberCards":
		return compilePlayerAmount(node, player, scope, mage.DrawForPlayers)
	case "GainLife":
		return compilePlayerAmount(node, player, scope, mage.GainLifeForPlayers)
	case "GainLifeForEach":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		perUnit, err := compileValueSource(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		count, err := compileValueSource(args[1], node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.GainLifeForPlayers(player, mage.Mul(perUnit, count)), nil
	case "LoseLife":
		return compilePlayerAmount(node, player, scope, mage.LoseLifeForPlayers)
	case "MillNumberCards":
		return compilePlayerAmount(node, player, scope, func(player mage.PlayerSelector, amount mage.ValueSource) mage.Effect {
			return mage.MillTargetPlayer(amount).Targeting(player)
		})
	case "DiscardACard", "DiscardACardAtRandom":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		if node.Tag == "DiscardACardAtRandom" {
			return mage.Discard(player, mage.Fixed(1), mage.AtRandom()), nil
		}
		return mage.Discard(player, mage.Fixed(1)), nil
	case "DiscardNumberCards":
		return compilePlayerAmount(node, player, scope, func(player mage.PlayerSelector, amount mage.ValueSource) mage.Effect {
			return mage.Discard(player, amount)
		})
	case "DiscardNumberCardsAtRandom":
		return compilePlayerAmount(node, player, scope, func(player mage.PlayerSelector, amount mage.ValueSource) mage.Effect {
			return mage.Discard(player, amount, mage.AtRandom())
		})
	case "SacrificeAPermanent":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.SacrificeMatchingEffect(player, filter, 1), nil
	case "SacrificeNumberPermanents":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		count, err := compileInteger(args[0], node.argPath(0))
		if err != nil {
			return nil, err
		}
		if count <= 0 {
			return nil, node.errorAt(node.argPath(0), InvalidInput, "sacrifice count must be positive")
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.SacrificeMatchingEffect(player, filter, count), nil
	case "PutAPermanentIntoItsOwnersHand":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.ReturnMatchingToHandEffect(player, filter), nil
	case "GainControlOfPermanent":
		perm, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.GainControl().Targeting(perm).ForPlayer(player), nil
	case "GainControlOfPermanentUntil":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		perm, err := compilePermanent(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[1], "_Expiration", "UntilEndOfTurn", node.argPath(1)); err != nil {
			return nil, err
		}
		return mage.GainControl().Targeting(perm).ForPlayer(player).Until(core.EndOfTurn), nil
	case "TakeAnExtraTurn":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.ExtraTurnForPlayer(player), nil
	default:
		return nil, node.unsupported()
	}
}

func compilePlayerActions(node taggedNode, scope compileScope) ([]mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	player, err := compilePlayer(args[0], node.argPath(0), scope)
	if err != nil {
		return nil, err
	}
	listPath := node.argPath(1)
	var rawActions []json.RawMessage
	if err := decodeValue(args[1], listPath, &rawActions); err != nil {
		return nil, withNode(err, node)
	}
	if len(rawActions) == 0 {
		return nil, node.errorAt(listPath, InvalidInput, "expected at least one player action")
	}
	effects := make([]mage.Effect, 0, len(rawActions))
	for i, raw := range rawActions {
		act, err := decodeTaggedNode(raw, "_Action", indexPath(listPath, i))
		if err != nil {
			return nil, err
		}
		eff, err := compilePlayerEffect(act, player, scope)
		if err != nil {
			return nil, err
		}
		effects = append(effects, eff)
	}
	return effects, nil
}

func compilePutGraveyardCardOntoBattlefield(node taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	card, err := compileGraveyardCard(args[0], node.argPath(0), scope)
	if err != nil {
		return nil, err
	}
	flagsPath := node.argPath(1)
	var rawFlags []json.RawMessage
	if err := decodeValue(args[1], flagsPath, &rawFlags); err != nil {
		return nil, withNode(err, node)
	}
	entersTapped := false
	for i, rawFlag := range rawFlags {
		flag, err := decodeTaggedNode(rawFlag, "_EnterFlag", indexPath(flagsPath, i))
		if err != nil {
			return nil, err
		}
		switch flag.Tag {
		case "EntersNormally":
			if err := flag.rejectArgs(); err != nil {
				return nil, err
			}
		case "EntersTapped":
			if err := flag.rejectArgs(); err != nil {
				return nil, err
			}
			entersTapped = true
		default:
			return nil, flag.unsupported()
		}
	}
	return mage.PutGraveyardCardToBattlefield(card, entersTapped), nil
}

func compilePlayerAmount[E mage.Effect](node taggedNode, player mage.PlayerSelector, scope compileScope, build func(mage.PlayerSelector, mage.ValueSource) E) (mage.Effect, error) {
	amount, err := compileValueSource(node.Args, node.argsPath(), scope)
	if err != nil {
		return nil, err
	}
	return build(player, amount), nil
}

func compileDamageSource(raw json.RawMessage, path string, scope compileScope, fromSpell bool) (mage.ObjectSelector, error) {
	if fromSpell {
		if err := requireNullaryTag(raw, "_Spell", "ThisSpell", path); err != nil {
			return nil, err
		}
		if !scope.spell {
			return nil, diagnostic(path, InvalidInput, "_Spell", "ThisSpell", "source reference does not match the enclosing ability")
		}
		return mage.SourceObject(), nil
	}
	return compilePermanent(raw, path, scope)
}

func compileDamage(node taggedNode, scope compileScope, fromSpell bool) (mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	source, err := compileDamageSource(args[0], node.argPath(0), scope, fromSpell)
	if err != nil {
		return nil, err
	}
	recipient, err := compileDamageRecipient(args[2], node.argPath(2), scope)
	if err != nil {
		return nil, err
	}
	amountScope := scope
	if ref, decErr := decodeTaggedNode(args[2], "_DamageRecipient", node.argPath(2)); decErr == nil && ref.Tag == "Player" {
		if ps, ok := recipient.(mage.PlayerSelector); ok {
			amountScope.damageTargetPlayer = ps
		}
	}
	amount, err := compileValueSource(args[1], node.argPath(1), amountScope)
	if err != nil {
		return nil, err
	}
	return mage.DealDamageFrom(source, recipient, amount), nil
}

func compileMultipleDamage(node taggedNode, scope compileScope, fromSpell bool) ([]mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	source, err := compileDamageSource(args[0], node.argPath(0), scope, fromSpell)
	if err != nil {
		return nil, err
	}
	listPath := node.argPath(1)
	var items []json.RawMessage
	if err := decodeValue(args[1], listPath, &items); err != nil {
		return nil, withNode(err, node)
	}
	if len(items) == 0 {
		return nil, node.errorAt(listPath, InvalidInput, "expected at least one damage recipient")
	}
	effects := make([]mage.Effect, 0, len(items))
	for i, raw := range items {
		item, err := expectTag(raw, "_DamageToRecipients", "DamageToRecipients", indexPath(listPath, i))
		if err != nil {
			return nil, err
		}
		dArgs, err := item.tuple(2)
		if err != nil {
			return nil, err
		}
		recipient, err := compileDamageRecipient(dArgs[1], item.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		amountScope := scope
		if ref, decErr := decodeTaggedNode(dArgs[1], "_DamageRecipient", item.argPath(1)); decErr == nil && ref.Tag == "Player" {
			if ps, ok := recipient.(mage.PlayerSelector); ok {
				amountScope.damageTargetPlayer = ps
			}
		}
		amount, err := compileValueSource(dArgs[0], item.argPath(0), amountScope)
		if err != nil {
			return nil, err
		}
		effects = append(effects, mage.DealDamageFrom(source, recipient, amount))
	}
	return effects, nil
}

func compileDamageRecipient(raw json.RawMessage, path string, scope compileScope) (mage.DamageRecipientSelector, error) {
	ref, err := decodeTaggedNode(raw, "_DamageRecipient", path)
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
	case "EachPermanent":
		return compileBattlefieldObjects(ref.Args, ref.argsPath(), scope)
	case "Player":
		return compilePlayer(ref.Args, ref.argsPath(), scope)
	case "EachPlayer":
		return compileTriggerPlayers(ref.Args, ref.argsPath())
	case "MultipleRecipients":
		parts, err := ref.nonemptyArgs("expected at least one damage recipient")
		if err != nil {
			return nil, err
		}
		selectors := make([]mage.ObjectSelector, len(parts))
		for i, part := range parts {
			sel, err := compileDamageRecipient(part, ref.argPath(i), scope)
			if err != nil {
				return nil, err
			}
			selectors[i] = sel
		}
		return mage.CombineObjectSelectors(selectors...), nil
	default:
		return nil, ref.unsupported()
	}
}

func compileFutureTrigger(node taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	when, err := decodeTaggedNode(args[0], "_FutureTrigger", node.argPath(0))
	if err != nil {
		return nil, err
	}
	var eventType core.EventType
	var matchController bool
	switch when.Tag {
	case "AtTheBeginningOfTheNextTurnsUpkeep":
		if err := when.rejectArgs(); err != nil {
			return nil, err
		}
		eventType = core.EvtUpkeep
	case "AtTheBeginningOfPlayersNextUpkeep":
		if err := requireNullaryTag(when.Args, "_Player", "You", when.argsPath()); err != nil {
			return nil, err
		}
		eventType = core.EvtUpkeep
		matchController = true
	case "AtTheBeginningOfTheNextEndStep":
		if err := when.rejectArgs(); err != nil {
			return nil, err
		}
		eventType = core.EvtEndStep
	case "AtTheNextEndOfCombat":
		if err := when.rejectArgs(); err != nil {
			return nil, err
		}
		eventType = core.EvtEndOfCombat
	default:
		return nil, when.unsupported()
	}
	delayedScope := compileScope{
		aura:       scope.aura,
		selfCombat: scope.selfCombat,
	}
	var remember mage.ObjectSelector
	if len(scope.targets) == 1 && scope.targets[0] == "TargetPermanent" {
		remember = mage.TargetGroup(0)
		delayedScope.rememberedTargetPermanent = true
	} else if scope.eventBlockerPair {
		remember = mage.EventTarget()
		delayedScope.rememberedOtherCreature = true
	} else if scope.eventBlockedByPair {
		remember = mage.EventSource()
		delayedScope.rememberedBlockingCreature = true
	} else if !scope.selfCombat && scope.eventCreature {
		remember = mage.EventSource()
		delayedScope.rememberedCreature = true
	} else if scope.eventPermanent {
		remember = mage.EventSource()
		delayedScope.rememberedPermanent = true
	}
	targets, effects, err := compileActions(args[1], node.argPath(1), delayedScope)
	if err != nil {
		return nil, err
	}
	if len(targets) > 0 {
		return nil, node.errorAt(node.argPath(1), UnsupportedConstruct, "targeted delayed triggers are not supported")
	}
	if remember != nil {
		return mage.CreateDelayedTriggerForObject(eventType, effects, matchController, remember), nil
	}
	return mage.CreateDelayedTrigger(eventType, effects, matchController), nil
}

func compileSearchLibrary(node taggedNode, scope compileScope) (mage.Effect, error) {
	steps, err := node.nonemptyArgs("expected search library actions")
	if err != nil {
		return nil, err
	}
	findNode, err := decodeTaggedNode(steps[0], "_SearchLibraryAction", node.argPath(0))
	if err != nil {
		return nil, err
	}
	opts := mage.SearchLibraryOptions{Count: 1}
	switch findNode.Tag {
	case "FindAGenericCard":
		if err := findNode.rejectArgs(); err != nil {
			return nil, err
		}
	case "FindACardOfType":
		filter, err := compileObjectFilter(findNode.Args, "_CardsInLibrary", findNode.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		opts.Filter = filter
	case "FindNumberCardsOfType":
		fArgs, err := findNode.tuple(2)
		if err != nil {
			return nil, err
		}
		count, err := compileInteger(fArgs[0], findNode.argPath(0))
		if err != nil {
			return nil, err
		}
		if count <= 0 {
			return nil, findNode.errorAt(findNode.argPath(0), InvalidInput, "search count must be positive")
		}
		filter, err := compileObjectFilter(fArgs[1], "_CardsInLibrary", findNode.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		opts.Count = count
		opts.Filter = filter
	default:
		return nil, findNode.unsupported()
	}

	idx := 1
	if idx < len(steps) {
		peek, err := decodeTaggedNode(steps[idx], "_SearchLibraryAction", node.argPath(idx))
		if err != nil {
			return nil, err
		}
		if peek.Tag == "RevealFoundCards" {
			if err := peek.rejectArgs(); err != nil {
				return nil, err
			}
			idx++
		}
	}
	if idx >= len(steps) {
		return nil, node.errorAt(node.argsPath(), UnsupportedConstruct, "incomplete search library action")
	}
	destNode, err := decodeTaggedNode(steps[idx], "_SearchLibraryAction", node.argPath(idx))
	if err != nil {
		return nil, err
	}
	idx++
	switch destNode.Tag {
	case "PutFoundCardsIntoHand":
		if err := destNode.rejectArgs(); err != nil {
			return nil, err
		}
		opts.Destination = core.ZoneHand
	case "PutFoundCardsIntoGraveyard":
		if err := destNode.rejectArgs(); err != nil {
			return nil, err
		}
		opts.Destination = core.ZoneGraveyard
	case "PutFoundCardsOntoBattlefield":
		flags, err := destNode.nonemptyArgs("expected battlefield entry flag")
		if err != nil {
			return nil, err
		}
		if len(flags) != 1 {
			return nil, destNode.errorAt(destNode.argsPath(), UnsupportedConstruct, "expected one entry flag")
		}
		flag, err := decodeTaggedNode(flags[0], "_EnterFlag", destNode.argPath(0))
		if err != nil {
			return nil, err
		}
		if err := flag.rejectArgs(); err != nil {
			return nil, err
		}
		switch flag.Tag {
		case "EntersNormally":
		case "EntersTapped":
			opts.EntersTapped = true
		default:
			return nil, flag.unsupported()
		}
		opts.Destination = core.ZoneBattlefield
	case "SetAsideFoundCards":
		if err := destNode.rejectArgs(); err != nil {
			return nil, err
		}
		if idx+2 != len(steps) {
			return nil, node.errorAt(node.argsPath(), UnsupportedConstruct, "expected shuffle and put on top of library")
		}
		if err := requireNullaryTag(steps[idx], "_SearchLibraryAction", "Shuffle", node.argPath(idx)); err != nil {
			return nil, err
		}
		if err := requireNullaryTag(steps[idx+1], "_SearchLibraryAction", "PutSetAsideCardsOnTopOfLibrary", node.argPath(idx+1)); err != nil {
			return nil, err
		}
		opts.Destination = core.ZoneLibrary
		opts.ShuffleBeforePut = true
		return mage.SearchLibrary(opts), nil
	default:
		return nil, destNode.unsupported()
	}

	if idx != len(steps)-1 {
		return nil, node.errorAt(node.argsPath(), UnsupportedConstruct, "expected trailing shuffle after search")
	}
	if err := requireNullaryTag(steps[idx], "_SearchLibraryAction", "Shuffle", node.argPath(idx)); err != nil {
		return nil, err
	}
	return mage.SearchLibrary(opts), nil
}
