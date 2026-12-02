package mtgish

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

func compileCreateTokens(action taggedNode, scope compileScope) (mage.Effect, error) {
	args, err := action.tuple(2)
	if err != nil {
		return nil, err
	}
	tokensPath := action.argPath(0)
	raw, err := action.singleListItem(args[0], tokensPath, "expected one token description")
	if err != nil {
		return nil, withNode(err, action)
	}
	modifiersPath := action.argPath(1)
	var modifiers []json.RawMessage
	if err := decodeValue(args[1], modifiersPath, &modifiers); err != nil {
		return nil, withNode(err, action)
	}
	if len(modifiers) != 0 {
		flag, err := decodeTaggedNode(modifiers[0], "_TokenFlag", indexPath(modifiersPath, 0))
		if err != nil {
			return nil, err
		}
		return nil, flag.unsupported()
	}
	const family = "_CreatableToken"
	token, err := decodeTaggedNode(raw, family, indexPath(tokensPath, 0))
	if err != nil {
		return nil, err
	}
	count := 1
	var countSource mage.ValueSource
	if token.Tag == "NumberTokens" {
		args, err := token.tuple(2)
		if err != nil {
			return nil, err
		}
		countPath := token.argPath(0)
		countNode, err := decodeTaggedNode(args[0], "_GameNumber", countPath)
		if err != nil {
			return nil, err
		}
		if countNode.Tag == "Integer" {
			count, err = countNode.integerArg()
			if err != nil {
				return nil, err
			}
			if count <= 0 {
				return nil, token.errorAt(countPath, InvalidInput, "token count must be positive")
			}
		} else {
			countSource, err = compileValueSource(args[0], countPath, scope)
			if err != nil {
				return nil, err
			}
		}
		token, err = decodeTaggedNode(args[1], family, token.argPath(1))
		if err != nil {
			return nil, err
		}
	}
	switch token.Tag {
	case "TreasureToken", "FoodToken":
		if countSource != nil {
			return nil, token.errorAt(token.path, UnsupportedConstruct, "dynamic token count is only supported for creature tokens")
		}
		if err := token.rejectArgs(); err != nil {
			return nil, err
		}
		if token.Tag == "TreasureToken" {
			return mage.CreateTreasureTokens(count), nil
		}
		return mage.CreateFoodTokens(count), nil
	case "TokenWithPT":
		return compileCreatureToken(token, count, countSource, false)
	case "NamedTokenWithPT":
		return compileCreatureToken(token, count, countSource, true)
	default:
		return nil, token.unsupported()
	}
}

func compileCreatureToken(token taggedNode, count int, countSource mage.ValueSource, named bool) (mage.Effect, error) {
	var offset int
	if named {
		offset = 1
	}
	args, err := token.tuple(offset + 6)
	if err != nil {
		return nil, err
	}
	var name string
	if named {
		path := token.argPath(0)
		if err := decodeValue(args[0], path, &name); err != nil {
			return nil, withNode(err, token)
		}
		if name == "" {
			return nil, token.errorAt(path, InvalidInput, "expected a nonempty token name")
		}
	}
	pt, err := expectTag(args[offset], "_PT", "PT", token.argPath(offset))
	if err != nil {
		return nil, err
	}
	power, toughness, err := compilePTValues(pt)
	if err != nil {
		return nil, err
	}
	colors, err := compileTokenColors(args[offset+1], token.argPath(offset+1))
	if err != nil {
		return nil, err
	}
	supertypesPath := token.argPath(offset + 2)
	var supertypes []string
	if err := decodeValue(args[offset+2], supertypesPath, &supertypes); err != nil {
		return nil, withNode(err, token)
	}
	if len(supertypes) != 0 {
		return nil, token.errorAt(indexPath(supertypesPath, 0), UnsupportedConstruct, "unsupported token supertype")
	}
	typesPath := token.argPath(offset + 3)
	var typeNames []string
	if err := decodeValue(args[offset+3], typesPath, &typeNames); err != nil {
		return nil, withNode(err, token)
	}
	types := make([]core.CardType, len(typeNames))
	for i, typeName := range typeNames {
		cardType, err := core.CardTypeString(typeName)
		if err != nil || cardType.String() != typeName || !slices.Contains([]core.CardType{core.TypeArtifact, core.TypeCreature, core.TypeEnchantment}, cardType) {
			return nil, token.errorAt(indexPath(typesPath, i), UnsupportedConstruct, "unsupported token card type "+typeName)
		}
		types[i] = cardType
	}
	if !slices.Contains(types, core.TypeCreature) {
		return nil, token.errorAt(typesPath, UnsupportedConstruct, "expected a creature token")
	}
	subtypesNode, err := expectTag(args[offset+4], "_TokenSubtypes", "SubtypesList", token.argPath(offset+4))
	if err != nil {
		return nil, err
	}
	var subtypes []string
	if err := subtypesNode.decodeArgs(&subtypes); err != nil {
		return nil, err
	}
	for i, subtype := range subtypes {
		if subtype == "" {
			return nil, subtypesNode.errorAt(subtypesNode.argPath(i), InvalidInput, "expected a nonempty subtype")
		}
		subtypes[i] = oracleSubtype(subtype)
	}
	if name == "" {
		name = "Token"
		if len(subtypes) > 0 {
			name = strings.Join(subtypes, " ") + " Token"
		}
	}
	abilitiesPath := token.argPath(offset + 5)
	var rules []json.RawMessage
	if err := decodeValue(args[offset+5], abilitiesPath, &rules); err != nil {
		return nil, withNode(err, token)
	}
	abilities, err := compileKeywordList(rules, abilitiesPath)
	if err != nil {
		return nil, err
	}
	if countSource != nil {
		return mage.CreateColoredTokensCount(countSource, name, power, toughness, colors, types, subtypes, abilities...), nil
	}
	return mage.CreateColoredTokens(count, name, power, toughness, colors, types, subtypes, abilities...), nil
}

func compileTokenColors(raw json.RawMessage, path string) ([]core.Color, error) {
	node, err := decodeTaggedNode(raw, "_TokenColorList", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "Colorless":
		return nil, node.rejectArgs()
	case "Colors":
		var names []string
		if err := node.decodeArgs(&names); err != nil {
			return nil, err
		}
		if len(names) == 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "expected at least one color")
		}
		colors := make([]core.Color, len(names))
		for i, name := range names {
			color, ok := namedColors[name]
			if !ok {
				return nil, node.errorAt(node.argPath(i), UnsupportedConstruct, "unsupported token color "+name)
			}
			colors[i] = color
		}
		return colors, nil
	default:
		return nil, node.unsupported()
	}
}
