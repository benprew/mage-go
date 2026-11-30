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
	switch node.Tag {
	case "And":
		var parts []json.RawMessage
		if err := node.decodeArgs(&parts); err != nil {
			return nil, err
		}
		if len(parts) == 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "expected at least one cost")
		}
		costs := make([]mage.Cost, 0, len(parts))
		for i, part := range parts {
			child, err := compileCosts(part, indexPath(node.argsPath(), i))
			if err != nil {
				return nil, err
			}
			costs = append(costs, child...)
		}
		return costs, nil
	case "PayMana":
		cost, err := compileManaPayment(node)
		if err != nil {
			return nil, err
		}
		return []mage.Cost{cost}, nil
	case "TapPermanent", "SacrificePermanent":
		if err := requireNullaryTag(node.Args, "_Permanent", "ThisPermanent", node.argsPath()); err != nil {
			return nil, err
		}
		if node.Tag == "TapPermanent" {
			return []mage.Cost{mage.Tap()}, nil
		}
		return []mage.Cost{mage.SacrificeSourceCost()}, nil
	default:
		return nil, node.unsupported()
	}
}

func compileManaPayment(node taggedNode) (*mage.ManaCostPayment, error) {
	var raw []json.RawMessage
	if err := node.decodeArgs(&raw); err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return nil, node.errorAt(node.argsPath(), InvalidInput, "expected at least one mana symbol")
	}
	symbols := make([]MtgishManaSymbol, len(raw))
	for i, part := range raw {
		path := indexPath(node.argsPath(), i)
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
