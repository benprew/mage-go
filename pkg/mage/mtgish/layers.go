package mtgish

import (
	"encoding/json"
	"slices"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func isAura(spec *mage.CardDefinitionSpec) bool {
	return slices.Contains(spec.TypeLine.CardTypes, core.TypeEnchantment) && slices.Contains(spec.TypeLine.SubTypes, "Aura")
}

func compileEnchant(node taggedNode, spec *mage.CardDefinitionSpec) error {
	if !isAura(spec) || len(spec.CastTargets) != 0 {
		return node.errorAt(node.path, InvalidInput, "expected a single enchant restriction on an Aura")
	}
	filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), compileScope{spell: true})
	if err != nil {
		return err
	}
	spec.CastTargets = []mage.Target{mage.TargetPermanent(filter)}
	return nil
}

func compileStaticLayers(node taggedNode, spec *mage.CardDefinitionSpec) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	host := node.Tag == "PermanentLayerEffect"
	subjectPath := indexPath(node.argsPath(), 0)
	var filter mage.ObjectFilter
	if host {
		if !isAura(spec) {
			return nil, node.errorAt(subjectPath, UnsupportedConstruct, "host effects require an Aura")
		}
		if err := requireNullaryTag(args[0], "_Permanent", "HostPermanent", subjectPath); err != nil {
			return nil, err
		}
	} else {
		filter, err = compileObjectFilter(args[0], "_Permanents", subjectPath, compileScope{})
		if err != nil {
			return nil, err
		}
	}
	path := indexPath(node.argsPath(), 1)
	var layers []json.RawMessage
	if err := decodeValue(args[1], path, &layers); err != nil {
		return nil, err
	}
	if len(layers) == 0 {
		return nil, node.errorAt(path, InvalidInput, "expected at least one static layer effect")
	}
	effects := make([]mage.ContinuousEffect, 0, len(layers))
	for i, raw := range layers {
		layer, err := decodeTaggedNode(raw, "_StaticLayerEffect", indexPath(path, i))
		if err != nil {
			return nil, err
		}
		switch layer.Tag {
		case "AdjustPT":
			power, toughness, err := compileAdjustment(layer)
			if err != nil {
				return nil, err
			}
			if host {
				effects = append(effects, mage.BoostAttached(power, toughness, core.AttachAura))
				if spec.AuraAIProfile == nil {
					spec.AuraAIProfile = &mage.AuraAIProfile{}
				}
				spec.AuraAIProfile.PowerBoost += power
				spec.AuraAIProfile.ToughnessBoost += toughness
			} else {
				effects = append(effects, mage.BoostMatchingPermanents(power, toughness, filter))
			}
		case "AddAbility":
			attrs, err := compileKeywordGrants(layer)
			if err != nil {
				return nil, err
			}
			for _, attr := range attrs {
				if host {
					effects = append(effects, mage.GrantAbilityToAttached(attr, core.AttachAura))
				} else {
					effects = append(effects, mage.GrantKeywordToMatchingPermanents(attr, filter))
				}
			}
		default:
			return nil, layer.unsupported()
		}
	}
	return mage.StaticAbility(effects...), nil
}

func compileTemporaryLayers(node taggedNode, scope compileScope) ([]mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	target, err := compilePermanent(args[0], indexPath(node.argsPath(), 0), scope)
	if err != nil {
		return nil, err
	}
	path := indexPath(node.argsPath(), 1)
	var layers []json.RawMessage
	if err := decodeValue(args[1], path, &layers); err != nil {
		return nil, err
	}
	if len(layers) == 0 {
		return nil, node.errorAt(path, InvalidInput, "expected at least one temporary layer effect")
	}
	if err := requireNullaryTag(args[2], "_Expiration", "UntilEndOfTurn", indexPath(node.argsPath(), 2)); err != nil {
		return nil, err
	}
	effects := make([]mage.Effect, 0, len(layers))
	for i, raw := range layers {
		layer, err := decodeTaggedNode(raw, "_LayerEffect", indexPath(path, i))
		if err != nil {
			return nil, err
		}
		switch layer.Tag {
		case "AdjustPT":
			power, toughness, err := compileAdjustment(layer)
			if err != nil {
				return nil, err
			}
			effects = append(effects, mage.Boost(mage.Fixed(power), mage.Fixed(toughness)).Targeting(target).Until(core.EndOfTurn))
		case "AddAbility":
			attrs, err := compileKeywordGrants(layer)
			if err != nil {
				return nil, err
			}
			for _, attr := range attrs {
				effects = append(effects, mage.GrantKeyword(attr).Targeting(target).Until(core.EndOfTurn))
			}
		default:
			return nil, layer.unsupported()
		}
	}
	return effects, nil
}

func compileAdjustment(node taggedNode) (power, toughness int, err error) {
	args, err := node.tuple(2)
	if err != nil {
		return 0, 0, err
	}
	var rawPower, rawToughness int32
	if err := decodeValue(args[0], indexPath(node.argsPath(), 0), &rawPower); err != nil {
		return 0, 0, withNode(err, node)
	}
	if err := decodeValue(args[1], indexPath(node.argsPath(), 1), &rawToughness); err != nil {
		return 0, 0, withNode(err, node)
	}
	return int(rawPower), int(rawToughness), nil
}

func compileKeywordGrants(node taggedNode) ([]core.Attr, error) {
	var args []json.RawMessage
	if err := node.decodeArgs(&args); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, node.errorAt(node.argsPath(), InvalidInput, "expected at least one granted ability")
	}
	attrs := make([]core.Attr, 0, len(args))
	for i, raw := range args {
		rule, err := decodeTaggedNode(raw, "_Rule", indexPath(node.argsPath(), i))
		if err != nil {
			return nil, err
		}
		if rule.Tag == "Landwalk" {
			attr, err := compileLandwalk(rule.Args, rule.argsPath())
			if err != nil {
				return nil, err
			}
			attrs = append(attrs, attr)
			continue
		}
		attr, ok := keywords[rule.Tag]
		if !ok {
			return nil, rule.unsupported()
		}
		if err := rule.rejectArgs(); err != nil {
			return nil, err
		}
		attrs = append(attrs, attr)
	}
	return attrs, nil
}
