package mtgish

import (
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileEffect(node taggedNode, scope compileScope) (mage.Effect, error) {
	switch node.Tag {
	case "SpellDealsDamage", "PermanentDealsDamage":
		return compileDamage(node, scope)
	case "RegeneratePermanent", "SacrificePermanent":
		if scope.spell {
			return nil, node.unsupported()
		}
		if err := requireNullaryTag(node.Args, "_Permanent", "ThisPermanent", node.argsPath()); err != nil {
			return nil, err
		}
		if node.Tag == "RegeneratePermanent" {
			return mage.RegenerateSource(), nil
		}
		return mage.SacrificeSource(), nil
	case "PutPermanentIntoItsOwnersHand", "DestroyPermanent", "DestroyPermanentNoRegen":
		objects, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		switch node.Tag {
		case "PutPermanentIntoItsOwnersHand":
			return mage.MoveObjects(objects, core.ZoneHand), nil
		case "DestroyPermanentNoRegen":
			return mage.Destroy(objects, mage.WithoutRegeneration()), nil
		default:
			return mage.Destroy(objects), nil
		}
	case "DestroyEachPermanent", "DestroyEachPermanentNoRegen":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		objects := mage.BattlefieldObjectsMatching(filter)
		if node.Tag == "DestroyEachPermanentNoRegen" {
			return mage.Destroy(objects, mage.WithoutRegeneration()), nil
		}
		return mage.Destroy(objects), nil
	case "CounterSpell":
		ref, err := expectTag(node.Args, "_Spell", "Ref_TargetSpell", node.argsPath())
		if err != nil {
			return nil, err
		}
		if err := scope.requireTarget(ref, "TargetSpell"); err != nil {
			return nil, err
		}
		return mage.CounterSpell(), nil
	case "PutGraveyardCardIntoHand":
		ref, err := expectTag(node.Args, "_CardInGraveyards", "Ref_TargetGraveyardCard", node.argsPath())
		if err != nil {
			return nil, err
		}
		if err := scope.requireTarget(ref, "TargetGraveyardCard"); err != nil {
			return nil, err
		}
		return mage.ReturnFromGraveyardToHandTarget(), nil
	case "DrawACard", "DrawNumberCards", "GainLife", "LoseLife":
		return compilePlayerEffect(node, mage.SelectController())
	case "PlayerAction":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		player, err := compilePlayer(args[0], indexPath(node.argsPath(), 0), scope)
		if err != nil {
			return nil, err
		}
		action, err := decodeTaggedNode(args[1], "_Action", indexPath(node.argsPath(), 1))
		if err != nil {
			return nil, err
		}
		return compilePlayerEffect(action, player)
	case "AddManaRepeated":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_ManaProduce", "AnyManaColor", indexPath(node.argsPath(), 0)); err != nil {
			return nil, err
		}
		amount, err := compileInteger(args[1], indexPath(node.argsPath(), 1))
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(indexPath(node.argsPath(), 1), InvalidInput, "mana amount must be positive")
		}
		return mage.AddAnyMana(amount, core.AnyColor), nil
	default:
		return nil, node.unsupported()
	}
}

func compilePlayerEffect(node taggedNode, player mage.PlayerSelector) (mage.Effect, error) {
	if node.Tag == "DrawACard" {
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.DrawForPlayers(player, mage.Fixed(1)), nil
	}
	switch node.Tag {
	case "DrawNumberCards", "GainLife", "LoseLife":
		amount, err := compileInteger(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		if amount < 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "amount must be nonnegative")
		}
		value := mage.Fixed(amount)
		switch node.Tag {
		case "DrawNumberCards":
			return mage.DrawForPlayers(player, value), nil
		case "GainLife":
			return mage.GainLifeForPlayers(player, value), nil
		default:
			return mage.LoseLifeForPlayers(player, value), nil
		}
	}
	return nil, node.unsupported()
}

func compileDamage(node taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	sourcePath := indexPath(node.argsPath(), 0)
	var source mage.ObjectSelector
	switch node.Tag {
	case "SpellDealsDamage":
		if err := requireNullaryTag(args[0], "_Spell", "ThisSpell", sourcePath); err != nil {
			return nil, err
		}
		if !scope.spell {
			return nil, diagnostic(sourcePath, InvalidInput, "_Spell", "ThisSpell", "source reference does not match the enclosing ability")
		}
		source = mage.SourceObject()
	case "PermanentDealsDamage":
		source, err = compilePermanent(args[0], sourcePath, scope)
		if err != nil {
			return nil, err
		}
	}
	amountPath := indexPath(node.argsPath(), 1)
	amount, err := compileInteger(args[1], amountPath)
	if err != nil {
		return nil, err
	}
	if amount < 0 {
		return nil, node.errorAt(amountPath, InvalidInput, "damage must be nonnegative")
	}
	path := indexPath(node.argsPath(), 2)
	ref, err := decodeTaggedNode(args[2], "_DamageRecipient", path)
	if err != nil {
		return nil, err
	}
	var recipient mage.DamageRecipientSelector
	switch ref.Tag {
	case "Ref_AnyTarget":
		if err := scope.requireTarget(ref, "AnyTarget"); err != nil {
			return nil, err
		}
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
