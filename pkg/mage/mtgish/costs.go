package mtgish

import (
	"encoding/json"

	"github.com/benprew/mage-go/pkg/mage"
)

func compileCosts(raw json.RawMessage, path string) ([]mage.Cost, error) {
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
			child, err := compileCosts(part, node.argPath(i))
			if err != nil {
				return nil, err
			}
			costs = append(costs, child...)
		}
		return costs, nil
	case "PayMana":
		cost, err = compileManaPayment(node)
	case "RemoveCounters":
		cost, err = compileRemoveCountersCost(node)
	case "DiscardACard":
		cost, err = mage.DiscardCost(1), node.rejectArgs()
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
		if node.Tag == "TapPermanent" {
			cost = mage.Tap()
		} else {
			cost = mage.SacrificeSourceCost()
		}
	default:
		return nil, node.unsupported()
	}
	if err != nil {
		return nil, err
	}
	return []mage.Cost{cost}, nil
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
