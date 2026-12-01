// Package mtgish compiles mtgish JSON rules into engine card definitions.
package mtgish

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// Compile validates all card rules before it returns a shared definition.
// Unsupported rules and fields cause an error with the card name and source path.
func Compile(card MtgishCard) (*mage.CardDefinition, error) {
	spec, err := card.ToCardDefinitionSpec()
	if err != nil {
		return nil, err
	}
	hasSpellActions := false
	for i, raw := range card.Rules {
		ability, err := compileRule(raw, indexPath("/Rules", i), hasSpellActions, &spec)
		if err != nil {
			return nil, withCard(err, card.Name)
		}
		if ability != nil {
			spec.Abilities = append(spec.Abilities, ability)
			hasSpellActions = hasSpellActions || ability.Type() == core.AbilitySpell
		}
	}
	if isAura(&spec) && len(spec.CastTargets) == 0 {
		return nil, withCard(diagnostic("/Rules", InvalidInput, "_Rule", "EnchantPermanent", "an Aura requires an enchant restriction"), card.Name)
	}
	if slices.Contains(spec.TypeLine.CardTypes, core.TypeLand) {
		seen := make(map[core.Color]bool)
		for _, subtype := range spec.TypeLine.SubTypes {
			color, ok := basicLandColors[subtype]
			if ok && !seen[color] {
				spec.Abilities = append(spec.Abilities, mage.NewManaAbility(color))
				seen[color] = true
			}
		}
	}
	definition, err := mage.NewCardDefinition(spec)
	if err != nil {
		return nil, withCard(err, card.Name)
	}
	return definition, nil
}

type taggedNode struct {
	Family string
	Tag    string
	Args   json.RawMessage
	path   string
}

func decodeTaggedNode(raw json.RawMessage, family, path string) (taggedNode, error) {
	fields, err := objectFields(raw, path)
	if err != nil {
		return taggedNode{}, err
	}
	node := taggedNode{Family: family, Args: fields["args"], path: path}
	tagErr := decodeValue(fields[family], pointerPath(path, family), &node.Tag)
	if err := checkFields(fields, path, family, "args"); err != nil {
		return taggedNode{}, withNode(err, node)
	}
	if tagErr != nil {
		return taggedNode{}, withNode(tagErr, node)
	}
	if node.Tag == "" {
		return taggedNode{}, diagnostic(pointerPath(path, family), InvalidInput, family, "", "expected a nonempty tag")
	}
	return node, nil
}

func withNode(err error, node taggedNode) error {
	if source, ok := errors.AsType[*CompileError](err); ok {
		result := *source
		result.Family, result.Tag = node.Family, node.Tag
		return &result
	}
	return err
}

func (n taggedNode) argsPath() string {
	return pointerPath(n.path, "args")
}

func (n taggedNode) argPath(index int) string {
	return indexPath(n.argsPath(), index)
}

func (n taggedNode) errorAt(path string, code DiagnosticCode, message string) error {
	return diagnostic(path, code, n.Family, n.Tag, message)
}

func (n taggedNode) unsupported() error {
	return n.errorAt(n.path, UnsupportedConstruct, fmt.Sprintf("unsupported %s tag %q", n.Family, n.Tag))
}

func (n taggedNode) requireArgs() error {
	if len(n.Args) == 0 || isNull(n.Args) {
		return n.errorAt(n.argsPath(), InvalidInput, "required value is missing or null")
	}
	return nil
}

func (n taggedNode) rejectArgs() error {
	if len(n.Args) != 0 {
		return n.errorAt(n.argsPath(), InvalidInput, "tag does not accept args")
	}
	return nil
}

func (n taggedNode) decodeArgs(value any) error {
	if err := decodeValue(n.Args, n.argsPath(), value); err != nil {
		return withNode(err, n)
	}
	return nil
}

func (n taggedNode) stringArg() (string, error) {
	var value string
	if err := n.decodeArgs(&value); err != nil {
		return "", err
	}
	if value == "" {
		return "", n.errorAt(n.argsPath(), InvalidInput, "expected a nonempty string")
	}
	return value, nil
}

func (n taggedNode) integerArg() (int, error) {
	var value int32
	err := n.decodeArgs(&value)
	return int(value), err
}

func (n taggedNode) nonemptyArgs(message string) ([]json.RawMessage, error) {
	var args []json.RawMessage
	if err := n.decodeArgs(&args); err != nil {
		return nil, err
	}
	if len(args) == 0 {
		return nil, n.errorAt(n.argsPath(), InvalidInput, message)
	}
	return args, nil
}

func (n taggedNode) tuple(size int) ([]json.RawMessage, error) {
	var args []json.RawMessage
	if err := n.decodeArgs(&args); err != nil {
		return nil, err
	}
	if len(args) != size {
		return nil, n.errorAt(n.argsPath(), InvalidInput, fmt.Sprintf("expected %d arguments, got %d", size, len(args)))
	}
	return args, nil
}

func (n taggedNode) singleChild(family string) (taggedNode, error) {
	args, err := n.tuple(1)
	if err != nil {
		return taggedNode{}, err
	}
	return decodeTaggedNode(args[0], family, n.argPath(0))
}

func (n taggedNode) singleListItem(raw json.RawMessage, path, message string) (json.RawMessage, error) {
	var items []json.RawMessage
	if err := decodeValue(raw, path, &items); err != nil {
		return nil, err
	}
	if len(items) != 1 {
		return nil, n.errorAt(path, UnsupportedConstruct, message)
	}
	return items[0], nil
}

func expectTag(raw json.RawMessage, family, tag, path string) (taggedNode, error) {
	node, err := decodeTaggedNode(raw, family, path)
	if err != nil {
		return taggedNode{}, err
	}
	if node.Tag != tag {
		return taggedNode{}, node.unsupported()
	}
	return node, nil
}

func requireNullaryTag(raw json.RawMessage, family, tag, path string) error {
	node, err := expectTag(raw, family, tag, path)
	if err != nil {
		return err
	}
	return node.rejectArgs()
}

func compileRule(raw json.RawMessage, path string, hasSpellActions bool, spec *mage.CardDefinitionSpec) (mage.Ability, error) {
	if err := validateJSONDepth(raw, path, 2); err != nil {
		return nil, err
	}
	node, err := decodeTaggedNode(raw, "_Rule", path)
	if err != nil {
		return nil, err
	}
	if keyword, ok := keywords[node.Tag]; ok {
		if len(node.Args) != 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "keyword does not accept args")
		}
		return mage.NewAttributeAbility(keyword), nil
	}

	switch node.Tag {
	case "Landwalk":
		attr, err := compileLandwalk(node.Args, node.argsPath())
		if err != nil {
			return nil, err
		}
		return mage.NewAttributeAbility(attr), nil
	case "Protection":
		return compileProtection(node.Args, node.argsPath())
	case "Rampage":
		amount, err := node.integerArg()
		if err != nil {
			return nil, err
		}
		if amount <= 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "rampage requires a positive amount")
		}
		return mage.RampageTrigger(amount), nil
	case "EachPermanentRuleEffect":
		return compileLandwalkWaiver(node)
	case "TriggerA":
		return compileTriggerRule(node)
	case "EnchantPermanent":
		return nil, compileEnchant(node, spec)
	case "PermanentLayerEffect":
		return compileStaticLayers(node, spec, true)
	case "EachPermanentLayerEffect":
		return compileStaticLayers(node, spec, false)
	case "SpellActions":
		if hasSpellActions {
			return nil, node.errorAt(path, UnsupportedConstruct, "multiple SpellActions sections")
		}
		if err := node.requireArgs(); err != nil {
			return nil, err
		}
		return compileActionDefinition(node.Args, node.argsPath(), mage.ActionSpell, nil)
	case "Activated":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		costs, err := compileCosts(args[0], node.argPath(0))
		if err != nil {
			return nil, err
		}
		return compileActionDefinition(args[1], node.argPath(1), mage.ActionActivated, costs)
	case "AsPermanentEnters":
		return compileEntryReplacement(node, spec.ManaCost.HasX)
	default:
		return nil, node.errorAt(path, UnsupportedConstruct, fmt.Sprintf("unsupported rule %q", node.Tag))
	}
}

var keywords = map[string]core.Attr{
	"Flying": core.Flying, "FirstStrike": core.FirstStrike, "DoubleStrike": core.DoubleStrike,
	"Deathtouch": core.Deathtouch, "Defender": core.Defender, "Flash": core.Flash,
	"Haste": core.Haste, "Hexproof": core.Hexproof, "Indestructible": core.Indestructible,
	"Lifelink": core.Lifelink, "Menace": core.Menace, "Reach": core.Reach,
	"Shroud": core.Shroud, "Trample": core.Trample, "Vigilance": core.Vigilance,
	"Banding": core.Banding, "Fear": core.Fear,
}

var basicLandColors = map[string]core.Color{
	"Plains": core.White, "Island": core.Blue, "Swamp": core.Black, "Mountain": core.Red, "Forest": core.Green,
}
