package mtgish

import (
	"encoding/json"
	"math"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

var namedCounters = map[string]core.CounterType{
	"AgeCounter":     core.Age,
	"ChargeCounter":  core.Charge,
	"JavelinCounter": core.Javelin,
	"SporeCounter":   core.Spore,
}

var powerToughnessCounters = map[[2]int]core.CounterType{
	{1, 0}: core.P1P0, {1, 1}: core.P1P1, {1, 2}: core.P1P2,
	{0, 1}: core.P0P1, {0, 2}: core.P0P2, {2, 0}: core.P2P0, {2, 2}: core.P2P2,
	{-1, -1}: core.M1M1, {-2, -2}: core.M2M2, {0, -1}: core.M0M1, {0, -2}: core.M0M2,
}

func compileCounterType(raw json.RawMessage, path string) (core.CounterType, error) {
	node, err := decodeTaggedNode(raw, "_CounterType", path)
	if err != nil {
		return 0, err
	}
	if counter, ok := namedCounters[node.Tag]; ok {
		return counter, node.rejectArgs()
	}
	if node.Tag != "PTCounter" {
		return 0, node.unsupported()
	}
	power, toughness, err := compilePTValues(node)
	if err != nil {
		return 0, err
	}
	counter, ok := powerToughnessCounters[[2]int{power, toughness}]
	if !ok {
		return 0, node.errorAt(node.argsPath(), EngineGap, "unsupported power and toughness counter")
	}
	return counter, nil
}

func decodeFixedCounterCount(node taggedNode) (int, error) {
	count, err := node.integerArg()
	if err != nil {
		return 0, err
	}
	switch {
	case count < 0:
		return 0, node.errorAt(node.path, InvalidInput, "counter count must be nonnegative")
	case count > math.MaxUint8:
		return 0, node.errorAt(node.path, EngineGap, "counter count exceeds engine capacity")
	}
	return count, nil
}

type counterInstruction struct {
	count   int
	counter core.CounterType
	object  json.RawMessage
	path    string
}

func decodeCounterInstruction(node taggedNode, numbered bool) (counterInstruction, error) {
	var offset int
	if numbered {
		offset = 1
	}
	args, err := node.tuple(offset + 2)
	if err != nil {
		return counterInstruction{}, err
	}
	count := 1
	if numbered {
		number, err := expectTag(args[0], "_GameNumber", "Integer", node.argPath(0))
		if err != nil {
			return counterInstruction{}, err
		}
		count, err = decodeFixedCounterCount(number)
		if err != nil {
			return counterInstruction{}, err
		}
	}
	counter, err := compileCounterType(args[offset], node.argPath(offset))
	if err != nil {
		return counterInstruction{}, err
	}
	return counterInstruction{count, counter, args[offset+1], node.argPath(offset + 1)}, nil
}

func compileCounterPlacement(action taggedNode, scope compileScope) (mage.Effect, error) {
	node, err := action.singleChild("_PutCountersAction")
	if err != nil {
		return nil, err
	}
	var numbered, each bool
	switch node.Tag {
	case "ACounterOfTypeOnPermanent":
	case "NumberCountersOfTypeOnPermanent":
		numbered = true
	case "ACounterOfTypeOnEachPermanent":
		each = true
	case "NumberCountersOfTypeOnEachPermanent":
		numbered, each = true, true
	case "ACounterOfTypeOnPlayer":
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		if err := requireNullaryTag(args[0], "_CounterType", "PoisonCounter", node.argPath(0)); err != nil {
			return nil, err
		}
		player, err := compilePlayer(args[1], node.argPath(1), scope)
		if err != nil {
			return nil, err
		}
		return mage.PoisonTargetPlayer(1).Targeting(player), nil
	default:
		return nil, node.unsupported()
	}
	spec, err := decodeCounterInstruction(node, numbered)
	if err != nil {
		return nil, err
	}
	var objects mage.ObjectSelector
	if each {
		objects, err = compileBattlefieldObjects(spec.object, spec.path, scope)
	} else {
		objects, err = compilePermanent(spec.object, spec.path, scope)
	}
	if err != nil {
		return nil, err
	}
	return mage.AddCountersTo(objects, spec.counter, mage.Fixed(spec.count)), nil
}

func compileRemoveCountersCost(cost taggedNode) (mage.Cost, error) {
	node, err := cost.singleChild("_RemoveCountersCost")
	if err != nil {
		return nil, err
	}
	var numbered bool
	switch node.Tag {
	case "ACounterOfTypeFromPermanent":
	case "NumberCountersOfTypeFromPermanent":
		numbered = true
	default:
		return nil, node.unsupported()
	}
	spec, err := decodeCounterInstruction(node, numbered)
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(spec.object, "_Permanent", "ThisPermanent", spec.path); err != nil {
		return nil, err
	}
	return mage.RemoveCountersCost(spec.counter, spec.count), nil
}

func compileNumberedEntryCounters(node taggedNode, hasCastX bool) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	value, err := decodeTaggedNode(args[0], "_GameNumber", node.argPath(0))
	if err != nil {
		return nil, err
	}
	var count int
	var usesX bool
	switch value.Tag {
	case "Integer":
		count, err = decodeFixedCounterCount(value)
		if err != nil {
			return nil, err
		}
	case "ValueX":
		if !hasCastX {
			return nil, value.errorAt(value.path, UnsupportedConstruct, "entry counters require X in the mana cost")
		}
		if err := value.rejectArgs(); err != nil {
			return nil, err
		}
		usesX = true
	default:
		return nil, value.unsupported()
	}
	counter, err := compileCounterType(args[1], node.argPath(1))
	if err != nil {
		return nil, err
	}
	if usesX {
		return mage.EntersWithXCounters(counter), nil
	}
	return mage.EntersWithNCounters(counter, count), nil
}
