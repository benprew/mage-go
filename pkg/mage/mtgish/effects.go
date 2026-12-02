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
		return compileCreateTokens(node)
	case "CreatePreventDamageUntil":
		return compileCombatPrevention(node)
	case "SpellDealsDamage":
		return compileDamage(node, scope, true)
	case "PermanentDealsDamage":
		return compileDamage(node, scope, false)
	case "RegeneratePermanent":
		return compileSourceEffect(node, scope, mage.RegenerateSource)
	case "SacrificePermanent":
		return compileSourceEffect(node, scope, mage.SacrificeSource)
	case "PutPermanentIntoItsOwnersHand":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.MoveObjects(objects, core.ZoneHand), nil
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
	case "PutGraveyardCardIntoHand":
		if err := scope.requireTargetArgument(node, "_CardInGraveyards", "TargetGraveyardCard"); err != nil {
			return nil, err
		}
		return mage.ReturnFromGraveyardToHandTarget(), nil
	case "DrawACard", "DrawNumberCards", "GainLife", "LoseLife", "DiscardACard", "DiscardACardAtRandom", "DiscardNumberCards":
		return compilePlayerEffect(node, mage.SelectController())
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
		return compilePlayerEffect(action, player)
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

func compileSourceEffect(node taggedNode, scope compileScope, build func() mage.Effect) (mage.Effect, error) {
	if scope.spell {
		return nil, node.unsupported()
	}
	if err := requireNullaryTag(node.Args, "_Permanent", "ThisPermanent", node.argsPath()); err != nil {
		return nil, err
	}
	return build(), nil
}

func compileDestroy(node taggedNode, scope compileScope, selectObjects func(json.RawMessage, string, compileScope) (mage.ObjectSelector, error), options ...mage.DestroyOpt) (mage.Effect, error) {
	objects, err := selectObjects(node.Args, node.argsPath(), scope)
	if err != nil {
		return nil, err
	}
	return mage.Destroy(objects, options...), nil
}

func compilePlayerEffect(node taggedNode, player mage.PlayerSelector) (mage.Effect, error) {
	switch node.Tag {
	case "DrawACard":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.DrawForPlayers(player, mage.Fixed(1)), nil
	case "DrawNumberCards":
		return compilePlayerAmount(node, player, mage.DrawForPlayers)
	case "GainLife":
		return compilePlayerAmount(node, player, mage.GainLifeForPlayers)
	case "LoseLife":
		return compilePlayerAmount(node, player, mage.LoseLifeForPlayers)
	case "DiscardACard", "DiscardACardAtRandom":
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		if node.Tag == "DiscardACardAtRandom" {
			return mage.Discard(player, mage.Fixed(1), mage.AtRandom()), nil
		}
		return mage.Discard(player, mage.Fixed(1)), nil
	case "DiscardNumberCards":
		return compilePlayerAmount(node, player, func(player mage.PlayerSelector, amount mage.ValueSource) mage.Effect {
			return mage.Discard(player, amount)
		})
	default:
		return nil, node.unsupported()
	}
}

func compilePlayerAmount[E mage.Effect](node taggedNode, player mage.PlayerSelector, build func(mage.PlayerSelector, mage.ValueSource) E) (mage.Effect, error) {
	amount, err := compileInteger(node.Args, node.argsPath())
	if err != nil {
		return nil, err
	}
	if amount < 0 {
		return nil, node.errorAt(node.argsPath(), InvalidInput, "amount must be nonnegative")
	}
	return build(player, mage.Fixed(amount)), nil
}

func compileDamage(node taggedNode, scope compileScope, fromSpell bool) (mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	sourcePath := node.argPath(0)
	var source mage.ObjectSelector
	if fromSpell {
		if err := requireNullaryTag(args[0], "_Spell", "ThisSpell", sourcePath); err != nil {
			return nil, err
		}
		if !scope.spell {
			return nil, diagnostic(sourcePath, InvalidInput, "_Spell", "ThisSpell", "source reference does not match the enclosing ability")
		}
		source = mage.SourceObject()
	} else {
		source, err = compilePermanent(args[0], sourcePath, scope)
		if err != nil {
			return nil, err
		}
	}
	amountPath := node.argPath(1)
	amount, err := compileInteger(args[1], amountPath)
	if err != nil {
		return nil, err
	}
	if amount < 0 {
		return nil, node.errorAt(amountPath, InvalidInput, "damage must be nonnegative")
	}
	path := node.argPath(2)
	ref, err := decodeTaggedNode(args[2], "_DamageRecipient", path)
	if err != nil {
		return nil, err
	}
	var recipient mage.DamageRecipientSelector
	switch ref.Tag {
	case "Ref_AnyTarget":
		err = scope.requireTarget(ref, "AnyTarget")
		recipient = mage.TargetGroup(0)
	case "Permanent":
		recipient, err = compilePermanent(ref.Args, ref.argsPath(), scope)
	case "Player":
		recipient, err = compilePlayer(ref.Args, ref.argsPath(), scope)
	default:
		return nil, ref.unsupported()
	}
	if err != nil {
		return nil, err
	}
	return mage.DealDamageFrom(source, recipient, mage.Fixed(amount)), nil
}
