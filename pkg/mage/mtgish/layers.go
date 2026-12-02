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

func compileStaticLayers(node taggedNode, spec *mage.CardDefinitionSpec, permanent bool) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	subjectPath := node.argPath(0)
	var filter mage.ObjectFilter
	var host, self bool
	if permanent {
		subject, err := decodeTaggedNode(args[0], "_Permanent", subjectPath)
		if err != nil {
			return nil, err
		}
		switch subject.Tag {
		case "HostPermanent":
			if !isAura(spec) {
				return nil, node.errorAt(subjectPath, UnsupportedConstruct, "host effects require an Aura")
			}
			if err := subject.rejectArgs(); err != nil {
				return nil, err
			}
			host = true
		case "ThisPermanent":
			if err := subject.rejectArgs(); err != nil {
				return nil, err
			}
			self = true
		default:
			return nil, subject.unsupported()
		}
	} else {
		filter, err = compileObjectFilter(args[0], "_Permanents", subjectPath, compileScope{})
		if err != nil {
			return nil, err
		}
	}
	path := node.argPath(1)
	var layers []json.RawMessage
	if err := decodeValue(args[1], path, &layers); err != nil {
		return nil, err
	}
	if len(layers) == 0 {
		return nil, node.errorAt(path, InvalidInput, "expected at least one static layer effect")
	}
	effects := make([]mage.ContinuousEffect, 0, len(layers))
	scope := compileScope{aura: isAura(spec)}
	for i, raw := range layers {
		change, err := decodeLayerChange(raw, "_StaticLayerEffect", indexPath(path, i), scope)
		if err != nil {
			return nil, err
		}
		if change.setControl {
			if !host {
				return nil, node.errorAt(indexPath(path, i), UnsupportedConstruct, "SetController is only supported on Auras")
			}
			effects = append(effects, mage.ControlAttached())
			continue
		}
		if change.keywords != nil || change.abilities != nil {
			for _, attr := range change.keywords {
				switch {
				case host:
					effects = append(effects, mage.GrantAbilityToAttached(attr, core.AttachAura))
				case self:
					effects = append(effects, mage.SourceGrantAttr(attr))
				default:
					effects = append(effects, mage.GrantKeywordToMatchingPermanents(attr, filter))
				}
			}
			for _, ability := range change.abilities {
				switch {
				case host:
					effects = append(effects, mage.GrantGrantedAbilityToAttached(ability, core.AttachAura))
				case self:
					effects = append(effects, mage.GrantGrantedAbilityToSource(ability))
				default:
					effects = append(effects, mage.GrantGrantedAbilityToMatchingPermanents(ability, filter))
				}
			}
			continue
		}
		switch {
		case host:
			if change.scale != nil {
				return nil, node.errorAt(indexPath(path, i), UnsupportedConstruct, "dynamic host P/T boost is not supported")
			}
			effects = append(effects, mage.BoostAttached(change.power, change.toughness, core.AttachAura))
			if spec.AuraAIProfile == nil {
				spec.AuraAIProfile = &mage.AuraAIProfile{}
			}
			spec.AuraAIProfile.PowerBoost += change.power
			spec.AuraAIProfile.ToughnessBoost += change.toughness
		case self:
			if change.scale != nil {
				effects = append(effects, mage.BoostSelfDynamic(
					mage.Mul(mage.Fixed(change.power), change.scale),
					mage.Mul(mage.Fixed(change.toughness), change.scale),
				))
			} else {
				effects = append(effects, mage.BoostSelfDynamic(mage.Fixed(change.power), mage.Fixed(change.toughness)))
			}
		default:
			if change.scale != nil {
				return nil, node.errorAt(indexPath(path, i), UnsupportedConstruct, "dynamic global P/T boost is not supported")
			}
			effects = append(effects, mage.BoostMatchingPermanents(change.power, change.toughness, filter))
		}
	}
	return mage.StaticAbility(effects...), nil
}

func compileIndefiniteLayers(node taggedNode, scope compileScope) ([]mage.Effect, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	target, err := compilePermanent(args[0], node.argPath(0), scope)
	if err != nil {
		return nil, err
	}
	return compileLayerEffectList(node, target, args[1], node.argPath(1), core.Indefinite, scope)
}

func compileTemporaryLayers(node taggedNode, scope compileScope, each bool) ([]mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	var target mage.ObjectSelector
	if each {
		target, err = compileBattlefieldObjects(args[0], node.argPath(0), scope)
	} else {
		target, err = compilePermanent(args[0], node.argPath(0), scope)
	}
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[2], "_Expiration", "UntilEndOfTurn", node.argPath(2)); err != nil {
		return nil, err
	}
	return compileLayerEffectList(node, target, args[1], node.argPath(1), core.EndOfTurn, scope)
}

func compileLayerEffectList(node taggedNode, target mage.ObjectSelector, rawLayers json.RawMessage, path string, duration core.Duration, scope compileScope) ([]mage.Effect, error) {
	var layers []json.RawMessage
	if err := decodeValue(rawLayers, path, &layers); err != nil {
		return nil, err
	}
	if len(layers) == 0 {
		return nil, node.errorAt(path, InvalidInput, "expected at least one layer effect")
	}
	var typeEffects, subtypeEffects, colorEffects, abilityEffects, ptEffects []mage.Effect
	for i, raw := range layers {
		change, err := decodeLayerChange(raw, "_LayerEffect", indexPath(path, i), scope)
		if err != nil {
			return nil, err
		}
		if change.setControl {
			return nil, node.errorAt(indexPath(path, i), UnsupportedConstruct, "temporary SetController is not supported")
		}
		if len(change.addCardTypes) > 0 {
			typeEffects = append(typeEffects, mage.AddCardTypesUntil(change.addCardTypes, target, duration))
		}
		if change.setCreatureType != "" {
			subtypeEffects = append(subtypeEffects, mage.SetCreatureTypeUntil(change.setCreatureType, target, duration))
		}
		if change.addCreatureType != "" {
			subtypeEffects = append(subtypeEffects, mage.AddCreatureTypeUntil(change.addCreatureType, target, duration))
		}
		if len(change.setColors) > 0 {
			colorEffects = append(colorEffects, mage.SetColorsUntil(change.setColors, target, duration))
		}
		if change.setPT {
			ptEffects = append(ptEffects, mage.SetBasePTUntil(change.power, change.toughness, target, duration))
		} else if change.adjustPT {
			pVal := mage.Fixed(change.power)
			tVal := mage.Fixed(change.toughness)
			if change.scale != nil {
				pVal = mage.Mul(pVal, change.scale)
				tVal = mage.Mul(tVal, change.scale)
			}
			ptEffects = append(ptEffects, mage.Boost(pVal, tVal).Targeting(target).Until(duration))
		}
		for _, attr := range change.keywords {
			abilityEffects = append(abilityEffects, mage.GrantKeyword(attr).Targeting(target).Until(duration))
		}
		for _, attr := range change.revokedKeywords {
			abilityEffects = append(abilityEffects, mage.RevokeAttrUntil(attr, target, duration))
		}
		for _, ability := range change.abilities {
			abilityEffects = append(abilityEffects, mage.GrantAbilityUntil(ability, target, duration))
		}
	}
	// Apply card-type additions before subtype changes so supportsSubtypeFamily sees new Creature types.
	effects := make([]mage.Effect, 0, len(layers))
	effects = append(effects, typeEffects...)
	effects = append(effects, subtypeEffects...)
	effects = append(effects, colorEffects...)
	effects = append(effects, abilityEffects...)
	effects = append(effects, ptEffects...)
	return effects, nil
}

func compileTemporaryRules(node taggedNode, scope compileScope, each bool) ([]mage.Effect, error) {
	args, err := node.tuple(3)
	if err != nil {
		return nil, err
	}
	var target mage.ObjectSelector
	if each {
		target, err = compileBattlefieldObjects(args[0], node.argPath(0), scope)
	} else {
		target, err = compilePermanent(args[0], node.argPath(0), scope)
	}
	if err != nil {
		return nil, err
	}
	path := node.argPath(1)
	var rawRules []json.RawMessage
	if err := decodeValue(args[1], path, &rawRules); err != nil {
		return nil, err
	}
	if len(rawRules) == 0 {
		return nil, node.errorAt(path, InvalidInput, "expected at least one temporary permanent rule")
	}
	if err := requireNullaryTag(args[2], "_Expiration", "UntilEndOfTurn", node.argPath(2)); err != nil {
		return nil, err
	}
	effects := make([]mage.Effect, 0, len(rawRules))
	for i, raw := range rawRules {
		rule, err := decodeTaggedNode(raw, "_PermanentRule", indexPath(path, i))
		if err != nil {
			return nil, err
		}
		if attr, ok := grantedPermanentRuleAttrs[rule.Tag]; ok {
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.GrantKeyword(attr).Targeting(target).Until(core.EndOfTurn))
			continue
		}
		switch rule.Tag {
		case "CantBlock":
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.RevokeAttrUntil(core.AttrCanBlock, target, core.EndOfTurn))
		case "CantAttack":
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.RevokeAttrUntil(core.AttrCanAttack, target, core.EndOfTurn))
		case "CantBeRegenerated":
			if err := rule.rejectArgs(); err != nil {
				return nil, err
			}
			effects = append(effects, mage.GrantKeyword(core.CantRegenerate).Targeting(target).Until(core.EndOfTurn))
		case "CantBeBlockedExceptByDefenders":
			filter, err := compileObjectFilter(rule.Args, "_Permanents", rule.argsPath(), scope)
			if err != nil {
				return nil, err
			}
			effects = append(effects, mage.CantBeBlockedExceptByUntil(filter, target, core.EndOfTurn))
		case "MustBlockAttacker":
			if !each {
				return nil, rule.unsupported()
			}
			if subj, err := decodeTaggedNode(args[0], "_Permanents", node.argPath(0)); err != nil || subj.Tag != "IsCardtype" {
				return nil, rule.unsupported()
			} else if kind, err := subj.stringArg(); err != nil || kind != "Creature" {
				return nil, rule.unsupported()
			}
			attacker, err := compilePermanent(rule.Args, rule.argsPath(), scope)
			if err != nil {
				return nil, err
			}
			effects = append(effects, mage.GrantKeyword(core.AttrMustBeBlocked).Targeting(attacker).Until(core.EndOfTurn))
		default:
			return nil, rule.unsupported()
		}
	}
	return effects, nil
}

type layerChange struct {
	adjustPT         bool
	setPT            bool
	power, toughness int
	scale            mage.ValueSource
	addCardTypes     []core.CardType
	setCreatureType  string
	addCreatureType  string
	setColors        []core.Color
	keywords         []core.Attr
	revokedKeywords  []core.Attr
	abilities        []mage.Ability
	setControl       bool
}

func decodeLayerChange(raw json.RawMessage, family, path string, scope compileScope) (layerChange, error) {
	layer, err := decodeTaggedNode(raw, family, path)
	if err != nil {
		return layerChange{}, err
	}
	switch layer.Tag {
	case "AdjustPT":
		power, toughness, err := compilePTValues(layer)
		return layerChange{adjustPT: true, power: power, toughness: toughness}, err
	case "AdjustPTForEach":
		args, err := layer.tuple(3)
		if err != nil {
			return layerChange{}, err
		}
		var rawPower, rawToughness int32
		if err := decodeValue(args[0], layer.argPath(0), &rawPower); err != nil {
			return layerChange{}, withNode(err, layer)
		}
		if err := decodeValue(args[1], layer.argPath(1), &rawToughness); err != nil {
			return layerChange{}, withNode(err, layer)
		}
		scale, err := compileValueSource(args[2], layer.argPath(2), scope)
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{adjustPT: true, power: int(rawPower), toughness: int(rawToughness), scale: scale}, nil
	case "AdjustPTX":
		args, err := layer.tuple(3)
		if err != nil {
			return layerChange{}, err
		}
		pSign, err := compileModX(args[0], layer.argPath(0))
		if err != nil {
			return layerChange{}, err
		}
		tSign, err := compileModX(args[1], layer.argPath(1))
		if err != nil {
			return layerChange{}, err
		}
		scale, err := compileValueSource(args[2], layer.argPath(2), scope)
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{adjustPT: true, power: pSign, toughness: tSign, scale: scale}, nil
	case "SetPT":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		ptNode, err := expectTag(layer.Args, "_PT", "PT", layer.argsPath())
		if err != nil {
			return layerChange{}, err
		}
		power, toughness, err := compilePTValues(ptNode)
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{setPT: true, power: power, toughness: toughness}, nil
	case "AddCardtype":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		name, err := layer.stringArg()
		if err != nil {
			return layerChange{}, err
		}
		ct, err := compileLayerCardType(name, layer, layer.argsPath())
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{addCardTypes: []core.CardType{ct}}, nil
	case "AddCardtypes":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		var names []string
		if err := layer.decodeArgs(&names); err != nil {
			return layerChange{}, err
		}
		if len(names) == 0 {
			return layerChange{}, layer.errorAt(layer.argsPath(), InvalidInput, "expected at least one card type")
		}
		types := make([]core.CardType, len(names))
		for i, name := range names {
			ct, err := compileLayerCardType(name, layer, layer.argPath(i))
			if err != nil {
				return layerChange{}, err
			}
			types[i] = ct
		}
		return layerChange{addCardTypes: types}, nil
	case "SetCreatureType":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		name, err := layer.stringArg()
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{setCreatureType: oracleSubtype(name)}, nil
	case "AddCreatureType":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		name, err := layer.stringArg()
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{addCreatureType: oracleSubtype(name)}, nil
	case "SetColor":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		colNode, err := expectTag(layer.Args, "_SettableColor", "SimpleColorList", layer.argsPath())
		if err != nil {
			return layerChange{}, err
		}
		var names []string
		if err := colNode.decodeArgs(&names); err != nil {
			return layerChange{}, err
		}
		if len(names) == 0 {
			return layerChange{}, colNode.errorAt(colNode.argsPath(), InvalidInput, "expected at least one color")
		}
		colors := make([]core.Color, len(names))
		for i, name := range names {
			c, ok := namedColors[name]
			if !ok {
				return layerChange{}, colNode.errorAt(colNode.argPath(i), UnsupportedConstruct, "unsupported color "+name)
			}
			colors[i] = c
		}
		return layerChange{setColors: colors}, nil
	case "AddAbility":
		keywords, abilities, err := compileGrantedAbilities(layer)
		return layerChange{keywords: keywords, abilities: abilities}, err
	case "LosesAbility":
		if family != "_LayerEffect" {
			return layerChange{}, layer.unsupported()
		}
		attr, err := compileCheckHasable(layer.Args, layer.argsPath())
		if err != nil {
			return layerChange{}, err
		}
		return layerChange{revokedKeywords: []core.Attr{attr}}, nil
	case "SetController":
		if err := requireNullaryTag(layer.Args, "_Player", "You", layer.argsPath()); err != nil {
			return layerChange{}, err
		}
		return layerChange{setControl: true}, nil
	default:
		return layerChange{}, layer.unsupported()
	}
}

func compileModX(raw json.RawMessage, path string) (int, error) {
	node, err := decodeTaggedNode(raw, "_ModX", path)
	if err != nil {
		return 0, err
	}
	if err := node.rejectArgs(); err != nil {
		return 0, err
	}
	switch node.Tag {
	case "PlusX":
		return 1, nil
	case "MinusX":
		return -1, nil
	case "Zero":
		return 0, nil
	default:
		return 0, node.unsupported()
	}
}

func compileLayerCardType(name string, node taggedNode, path string) (core.CardType, error) {
	ct, err := core.CardTypeString(name)
	if err != nil || ct.String() != name || !slices.Contains([]core.CardType{core.TypeArtifact, core.TypeCreature, core.TypeEnchantment, core.TypeLand}, ct) {
		return 0, node.errorAt(path, UnsupportedConstruct, "unsupported layer card type "+name)
	}
	return ct, nil
}

func compilePTValues(node taggedNode) (power, toughness int, err error) {
	args, err := node.tuple(2)
	if err != nil {
		return 0, 0, err
	}
	var rawPower, rawToughness int32
	if err := decodeValue(args[0], node.argPath(0), &rawPower); err != nil {
		return 0, 0, withNode(err, node)
	}
	if err := decodeValue(args[1], node.argPath(1), &rawToughness); err != nil {
		return 0, 0, withNode(err, node)
	}
	return int(rawPower), int(rawToughness), nil
}

func compileGrantedAbilities(node taggedNode) ([]core.Attr, []mage.Ability, error) {
	args, err := node.nonemptyArgs("expected at least one granted ability")
	if err != nil {
		return nil, nil, err
	}
	var attrs []core.Attr
	var abilities []mage.Ability
	for i, raw := range args {
		rule, err := decodeTaggedNode(raw, "_Rule", indexPath(node.argsPath(), i))
		if err != nil {
			return nil, nil, err
		}
		switch rule.Tag {
		case "Landwalk":
			attr, err := compileLandwalk(rule.Args, rule.argsPath())
			if err != nil {
				return nil, nil, err
			}
			attrs = append(attrs, attr)
		case "Flanking":
			if err := rule.rejectArgs(); err != nil {
				return nil, nil, err
			}
			abilities = append(abilities, mage.FlankingTrigger())
		case "Protection":
			prot, err := compileProtection(rule.Args, rule.argsPath())
			if err != nil {
				return nil, nil, err
			}
			abilities = append(abilities, prot)
		case "Activated", "ActivatedWithModifiers":
			act, err := compileActivatedRule(rule, false)
			if err != nil {
				return nil, nil, err
			}
			abilities = append(abilities, act)
		default:
			attr, ok := keywords[rule.Tag]
			if !ok {
				return nil, nil, rule.unsupported()
			}
			if err := rule.rejectArgs(); err != nil {
				return nil, nil, err
			}
			attrs = append(attrs, attr)
		}
	}
	return attrs, abilities, nil
}

func compileKeywordList(args []json.RawMessage, path string) ([]core.Attr, error) {
	attrs := make([]core.Attr, 0, len(args))
	for i, raw := range args {
		rule, err := decodeTaggedNode(raw, "_Rule", indexPath(path, i))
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
