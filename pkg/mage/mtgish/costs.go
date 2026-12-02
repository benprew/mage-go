package mtgish

import (
	"encoding/json"
	"fmt"

	"github.com/benprew/mage-go/pkg/mage"
)

func compileCosts(raw json.RawMessage, path string, scope compileScope) ([]mage.Cost, error) {
	node, err := decodeTaggedNode(raw, "_Cost", path)
	if err != nil {
		return nil, err
	}
	var cost mage.Cost
	switch node.Tag {
	case "And":
		parts, err := node.nonemptyArgs("expected at least one cost")
		if err != nil {
			return nil, err
		}
		costs := make([]mage.Cost, 0, len(parts))
		for i, part := range parts {
			child, err := compileCosts(part, node.argPath(i), scope)
			if err != nil {
				return nil, err
			}
			costs = append(costs, child...)
		}
		return costs, nil
	case "PayMana":
		cost, err = compileManaPayment(node)
	case "PayLife":
		amount, err := compileInteger(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "life payment must be positive")
		}
		cost = mage.LifePayCost(amount)
	case "RemoveCounters":
		cost, err = compileRemoveCountersCost(node)
	case "DiscardACard":
		cost, err = mage.DiscardCost(1), node.rejectArgs()
	case "DiscardACardAtRandom":
		cost, err = mage.DiscardRandomCost(1), node.rejectArgs()
	case "DiscardACardOfType":
		filter, err := compileObjectFilter(node.Args, "_Cards", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		cost = mage.DiscardMatchingCost(1, filter, "Discard a "+filter.Text()+" card")
	case "DiscardNumberCards":
		amount, err := compileInteger(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "discard cost must be positive")
		}
		cost = mage.DiscardCost(amount)
	case "TapPermanent", "SacrificePermanent":
		if err := requireNullaryTag(node.Args, "_Permanent", "ThisPermanent", node.argsPath()); err != nil {
			return nil, err
		}
		if scope.spell {
			return nil, node.unsupported()
		}
		if node.Tag == "TapPermanent" {
			cost = mage.Tap()
		} else {
			cost = mage.SacrificeSourceCost()
		}
	case "SacrificeAPermanent":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		cost = mage.SacrificeMatchingIncludingSourceCost(filter, "Sacrifice a "+filter.Text())
	case "SacrificeNumberPermanents":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		amount, err := compileInteger(args[0], node.argPath(0))
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argPath(0), InvalidInput, "sacrifice count must be positive")
		}
		filter, err := compileObjectFilter(args[1], "_Permanents", node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		cost = mage.SacrificeNMatchingIncludingSourceCost(amount, filter, fmt.Sprintf("Sacrifice %d %s", amount, filter.Text()))
	case "PutAPermanentIntoItsOwnersHand":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		cost = mage.ReturnMatchingToHandCost(filter, "Return a "+filter.Text()+" you control to its owner's hand")
	case "TapAPermanent":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		cost = mage.TapMatchingIncludingSourceCost(filter, "Tap an untapped "+filter.Text()+" you control")
	case "Exile":
		cost, err = compileExileCost(node, scope)
	default:
		return nil, node.unsupported()
	}
	if err != nil {
		return nil, err
	}
	return []mage.Cost{cost}, nil
}

func compileExileCost(node taggedNode, scope compileScope) (mage.Cost, error) {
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
	rawItem, err := node.singleListItem(args[0], itemsPath, "expected one exile cost target")
	if err != nil {
		return nil, withNode(err, node)
	}
	item, err := decodeTaggedNode(rawItem, "_ExilableCost", indexPath(itemsPath, 0))
	if err != nil {
		return nil, err
	}
	switch item.Tag {
	case "Permanent":
		if scope.spell {
			return nil, item.unsupported()
		}
		if err := requireNullaryTag(item.Args, "_Permanent", "ThisPermanent", item.argsPath()); err != nil {
			return nil, err
		}
		return mage.ExileSourceCost(), nil
	case "ACardInGraveyards":
		filter, err := compileOwnGraveyardFilterNode(item.Args, item.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		if filter.IsZero() {
			return mage.ExileFromGraveyardCost(1), nil
		}
		return mage.ExileMatchingCardFromGraveyardCost(filter, "Exile a "+filter.Text()+" card from your graveyard"), nil
	default:
		return nil, item.unsupported()
	}
}

func compileManaPayment(node taggedNode) (*mage.ManaCostPayment, error) {
	raw, err := node.nonemptyArgs("expected at least one mana symbol")
	if err != nil {
		return nil, err
	}
	symbols := make([]MtgishManaSymbol, len(raw))
	for i, part := range raw {
		path := node.argPath(i)
		symbol, err := decodeManaSymbol(part, path)
		if err != nil {
			return nil, err
		}
		if symbol.Kind == "ManaCostX" {
			return nil, diagnostic(path, UnsupportedConstruct, "_ManaSymbol", symbol.Kind, "expected a fixed mana payment")
		}
		symbols[i] = symbol
	}
	cost, err := mtgishBaseManaCost(symbols, node.argsPath())
	if err != nil {
		return nil, err
	}
	return &mage.ManaCostPayment{MC: cost}, nil
}
