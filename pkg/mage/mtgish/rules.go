package mtgish

import (
	"encoding/json"
	"strings"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type compileScope struct {
	spell                bool
	aura                 bool
	fromGraveyard        bool
	hasX                 bool
	allowXCost           bool
	sacrificedCost       bool
	target               string
	selfEntry            bool
	selfCombat           bool
	rememberedCreature   bool
	rememberedPermanent  bool
	eventPlayer          bool
	eventDefendingPlayer bool
	eventDamagePlayer    bool
	eventCreature        bool
	eventPermanent       bool
	eventTargetPermanent bool
	eventBlockerPair     bool
	eventBlockedByPair   bool
	eventDamageAmount    bool
	eventGraveyardCard   bool
	eventSpell           bool
	damageTargetPlayer   mage.PlayerSelector
}

func (s compileScope) requireTarget(node taggedNode, kind string) error {
	if err := node.rejectArgs(); err != nil {
		return err
	}
	if s.target != kind {
		return node.errorAt(node.path, InvalidInput, "no "+kind+" group in this ability")
	}
	return nil
}

func (s compileScope) requireTargetArgument(node taggedNode, family, kind string) error {
	ref, err := expectTag(node.Args, family, "Ref_"+kind, node.argsPath())
	if err != nil {
		return err
	}
	return s.requireTarget(ref, kind)
}

func compileActionDefinition(raw json.RawMessage, path string, kind mage.ActionKind, costs []mage.Cost, scope compileScope, modifiers ...mage.ActionOption) (*mage.ActionDefinition, error) {
	scope.spell = kind == mage.ActionSpell
	node, err := decodeTaggedNode(raw, "_Actions", path)
	if err != nil {
		return nil, err
	}
	var options []mage.ActionOption
	if node.Tag == "Modal_ChooseOne" {
		modes, err := compileModalActions(node, scope)
		if err != nil {
			return nil, err
		}
		options = append(options, mage.WithActionModes(modes...))
	} else {
		target, effects, err := compileActionsNode(node, scope)
		if err != nil {
			return nil, err
		}
		options = append(options, mage.WithEffects(effects...))
		if target != nil {
			options = append(options, mage.WithTarget(target))
		}
	}
	for _, cost := range costs {
		options = append(options, mage.WithCost(cost))
	}
	options = append(options, modifiers...)
	return mage.NewAction(kind, options...), nil
}

func compileModalActions(node taggedNode, scope compileScope) ([]mage.Mode, error) {
	rawModes, err := node.nonemptyArgs("expected modal choices")
	if err != nil {
		return nil, err
	}
	if len(rawModes) < 2 {
		return nil, node.errorAt(node.argsPath(), InvalidInput, "modal choice requires at least two modes")
	}
	modes := make([]mage.Mode, len(rawModes))
	for i, rawMode := range rawModes {
		target, effects, err := compileActions(rawMode, node.argPath(i), scope)
		if err != nil {
			return nil, err
		}
		var targets []mage.Target
		if target != nil {
			targets = []mage.Target{target}
		}
		labels := make([]string, len(effects))
		for j, eff := range effects {
			labels[j] = eff.Text()
		}
		modes[i] = mage.Mode{
			Label:   strings.Join(labels, "; "),
			Targets: targets,
			Effects: effects,
		}
	}
	return modes, nil
}

func compileActions(raw json.RawMessage, path string, scope compileScope) (mage.Target, []mage.Effect, error) {
	node, err := decodeTaggedNode(raw, "_Actions", path)
	if err != nil {
		return nil, nil, err
	}
	return compileActionsNode(node, scope)
}

func compileActionsNode(node taggedNode, scope compileScope) (mage.Target, []mage.Effect, error) {
	path := node.path
	switch node.Tag {
	case "ActionList":
		effects, err := compileActionList(node.Args, node.argsPath(), scope)
		return nil, effects, err
	case "Targeted":
		if scope.target != "" {
			return nil, nil, node.errorAt(path, UnsupportedConstruct, "nested targeting")
		}
		args, err := node.tuple(2)
		if err != nil {
			return nil, nil, err
		}
		targetPath := node.argPath(0)
		var targets []json.RawMessage
		if err := decodeValue(args[0], targetPath, &targets); err != nil {
			return nil, nil, withNode(err, node)
		}
		if len(targets) == 0 {
			return nil, nil, node.errorAt(targetPath, InvalidInput, "expected at least one target")
		}
		if len(targets) > 1 {
			return nil, nil, node.errorAt(targetPath, UnsupportedConstruct, "only one target group is supported")
		}
		declaration, err := decodeTaggedNode(targets[0], "_Target", indexPath(targetPath, 0))
		if err != nil {
			return nil, nil, err
		}
		target, err := compileTarget(declaration, scope)
		if err != nil {
			return nil, nil, err
		}
		scope.target = declaration.Tag
		_, effects, err := compileActions(args[1], node.argPath(1), scope)
		if err != nil {
			return nil, nil, err
		}
		return target, effects, nil
	default:
		return nil, nil, node.unsupported()
	}
}

type pendingPayment struct {
	node      taggedNode
	payer     mage.PlayerSelector
	cost      mage.Cost
	ifPaid    mage.Effect
	ifNotPaid mage.Effect
}

type pendingDamageSource struct {
	node  taggedNode
	color core.Color
}

type actionListCompiler struct {
	effects      []mage.Effect
	payment      *pendingPayment
	damageSource *pendingDamageSource
}

func (c *actionListCompiler) flushPending() error {
	if c.payment != nil {
		effect, err := c.payment.effect()
		if err != nil {
			return err
		}
		c.effects = append(c.effects, effect)
		c.payment = nil
	}
	if c.damageSource != nil {
		return c.damageSource.node.errorAt(c.damageSource.node.path, UnsupportedConstruct, "expected a prevention effect after the source choice")
	}
	return nil
}

func (p *pendingPayment) effect() (mage.Effect, error) {
	if p.ifPaid == nil && p.ifNotPaid == nil {
		return nil, p.node.errorAt(p.node.path, UnsupportedConstruct, "expected a branch after the optional payment")
	}
	return mage.IfPlayerPays(p.payer, p.cost, "", p.ifPaid, p.ifNotPaid), nil
}

func compileActionList(raw json.RawMessage, path string, scope compileScope) ([]mage.Effect, error) {
	var actions []json.RawMessage
	if err := decodeValue(raw, path, &actions); err != nil {
		return nil, err
	}
	var compiler actionListCompiler
	for i, rawAction := range actions {
		node, err := decodeTaggedNode(rawAction, "_Action", indexPath(path, i))
		if err != nil {
			return nil, err
		}
		if node.Tag != "If" && node.Tag != "Unless" && node.Tag != "CreateFuturePreventDamage" {
			if err := compiler.flushPending(); err != nil {
				return nil, err
			}
		}
		switch node.Tag {
		case "MayCost", "PlayerMayCost":
			payment, err := compileOptionalPayment(node, scope)
			if err != nil {
				return nil, err
			}
			compiler.payment = payment
		case "If", "Unless":
			if compiler.payment == nil {
				return nil, node.unsupported()
			}
			effect, err := compilePaymentBranch(node, scope)
			if err != nil {
				return nil, err
			}
			branch := &compiler.payment.ifPaid
			if node.Tag == "Unless" {
				branch = &compiler.payment.ifNotPaid
			}
			if *branch != nil {
				return nil, node.unsupported()
			}
			*branch = effect
		case "ChooseADamageSource":
			color, err := compileDamageSourceChoice(node)
			if err != nil {
				return nil, err
			}
			compiler.damageSource = &pendingDamageSource{node: node, color: color}
		case "CreateFuturePreventDamage":
			if compiler.damageSource != nil {
				if err := validateSourcePrevention(node); err != nil {
					return nil, err
				}
				compiler.effects = append(compiler.effects, mage.PreventNextDamageFromChosenSourceOfColor(compiler.damageSource.color))
				compiler.damageSource = nil
			} else {
				effect, err := compileAmountPrevention(node, scope)
				if err != nil {
					return nil, err
				}
				compiler.effects = append(compiler.effects, effect)
			}
		case "AddMana":
			production, err := compileAddMana(node.Args, node.argsPath())
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, production...)
		case "CreatePermanentLayerEffect":
			layers, err := compileIndefiniteLayers(node, scope)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, layers...)
		case "CreatePermanentLayerEffectUntil":
			layers, err := compileTemporaryLayers(node, scope, false)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, layers...)
		case "CreateEachPermanentLayerEffectUntil":
			layers, err := compileTemporaryLayers(node, scope, true)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, layers...)
		case "CreatePermanentRuleEffectUntil":
			rules, err := compileTemporaryRules(node, scope, false)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, rules...)
		case "CreateEachPermanentRuleEffectUntil":
			rules, err := compileTemporaryRules(node, scope, true)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, rules...)
		case "PlayerActions":
			actions, err := compilePlayerActions(node, scope)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, actions...)
		case "PermanentDealsMultipleDamage":
			damages, err := compileMultipleDamage(node, scope)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, damages...)
		default:
			effect, err := compileEffect(node, scope)
			if err != nil {
				return nil, err
			}
			compiler.effects = append(compiler.effects, effect)
		}
	}
	if err := compiler.flushPending(); err != nil {
		return nil, err
	}
	return compiler.effects, nil
}

func compileOptionalPayment(node taggedNode, scope compileScope) (*pendingPayment, error) {
	payer := mage.SelectController()
	raw, path := node.Args, node.argsPath()
	if node.Tag == "PlayerMayCost" {
		args, err := node.tuple(2)
		if err != nil {
			return nil, err
		}
		payer, err = compilePlayer(args[0], node.argPath(0), scope)
		if err != nil {
			return nil, err
		}
		raw, path = args[1], node.argPath(1)
	}
	costs, err := compileCosts(raw, path, scope)
	if err != nil {
		return nil, err
	}
	if len(costs) != 1 {
		return nil, node.errorAt(path, UnsupportedConstruct, "optional payment supports a single cost")
	}
	return &pendingPayment{node: node, payer: payer, cost: costs[0]}, nil
}

func compileEntryReplacement(node taggedNode, hasCastX bool) (mage.Ability, error) {
	args, err := node.tuple(2)
	if err != nil {
		return nil, err
	}
	if err := requireNullaryTag(args[0], "_Permanent", "ThisPermanent", node.argPath(0)); err != nil {
		return nil, err
	}
	path := node.argPath(1)
	raw, err := node.singleListItem(args[1], path, "expected one entry replacement")
	if err != nil {
		return nil, err
	}
	replacement, err := decodeTaggedNode(raw, "_ReplacementActionWouldEnter", indexPath(path, 0))
	if err != nil {
		return nil, err
	}
	switch replacement.Tag {
	case "EntersTapped":
		return mage.NewAttributeAbility(core.AttrEntersTapped), replacement.rejectArgs()
	case "EntersWithACounter":
		counter, err := compileCounterType(replacement.Args, replacement.argsPath())
		if err != nil {
			return nil, err
		}
		return mage.EntersWithNCounters(counter, 1), nil
	case "EntersWithNumberCounters":
		return compileNumberedEntryCounters(replacement, hasCastX)
	default:
		return nil, replacement.unsupported()
	}
}

func compileInteger(raw json.RawMessage, path string) (int, error) {
	node, err := expectTag(raw, "_GameNumber", "Integer", path)
	if err != nil {
		return 0, err
	}
	return node.integerArg()
}

func compileValueSource(raw json.RawMessage, path string, scope compileScope) (mage.ValueSource, error) {
	node, err := decodeTaggedNode(raw, "_GameNumber", path)
	if err != nil {
		return nil, err
	}
	switch node.Tag {
	case "Integer":
		amount, err := node.integerArg()
		if err != nil {
			return nil, err
		}
		if amount < 0 {
			return nil, node.errorAt(node.argsPath(), InvalidInput, "amount must be nonnegative")
		}
		return mage.Fixed(amount), nil
	case "ValueX":
		if !scope.hasX {
			return nil, node.errorAt(node.path, UnsupportedConstruct, "X value requires X in the cost")
		}
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.XValue(), nil
	case "Trigger_AmountOfDamageDealt":
		if !scope.eventDamageAmount {
			return nil, node.errorAt(node.path, InvalidInput, "no triggering damage amount in this ability")
		}
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.EventAmount(), nil
	case "TheNumberOfPermanentsOnTheBattlefield":
		filter, err := compileObjectFilter(node.Args, "_Permanents", node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.CountBattlefield(nil, filter), nil
	case "PowerOfPermanent":
		perm, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.ObjectPower(perm), nil
	case "ToughnessOfPermanent":
		perm, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.ObjectToughness(perm), nil
	case "ManaValueOfPermanent":
		perm, err := compilePermanent(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.ObjectManaValue(perm), nil
	case "TheNumberOfCardsInPlayersHand":
		player, err := compilePlayer(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.PlayerHandSize(player), nil
	case "ToughnessOfDeadPermanent":
		if !scope.eventCreature && !scope.eventPermanent {
			return nil, node.errorAt(node.path, InvalidInput, "no dead permanent in this ability")
		}
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.ObjectToughness(mage.EventSource()), nil
	case "PowerOfTheSacrificedCreature":
		if !scope.sacrificedCost {
			return nil, node.errorAt(node.path, InvalidInput, "no sacrificed creature cost in this ability")
		}
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return mage.SacrificedPower(), nil
	case "HalfRoundedDown":
		inner, err := compileValueSource(node.Args, node.argsPath(), scope)
		if err != nil {
			return nil, err
		}
		return mage.HalfRoundDown(inner), nil
	default:
		return nil, node.unsupported()
	}
}

func compileAddMana(raw json.RawMessage, path string) ([]mage.Effect, error) {
	node, err := decodeTaggedNode(raw, "_ManaProduce", path)
	if err != nil {
		return nil, err
	}
	if node.Tag == "AnyManaColor" {
		if err := node.rejectArgs(); err != nil {
			return nil, err
		}
		return []mage.Effect{mage.AddAnyMana(1, core.AnyColor)}, nil
	}
	if node.Tag == "Or" {
		parts, err := node.nonemptyArgs("expected at least one mana option")
		if err != nil {
			return nil, err
		}
		options := make([][]mage.ManaProduction, len(parts))
		for i, part := range parts {
			optionNode, err := decodeTaggedNode(part, "_ManaProduce", node.argPath(i))
			if err != nil {
				return nil, err
			}
			prods, err := compileFixedMana(optionNode, nil)
			if err != nil {
				return nil, err
			}
			options[i] = prods
		}
		return []mage.Effect{mage.AddManaChoice(options...)}, nil
	}
	productions, err := compileFixedMana(node, nil)
	if err != nil {
		return nil, err
	}
	effects := make([]mage.Effect, 0, len(productions))
	for _, production := range productions {
		effects = append(effects, mage.AddMana(production.Color, production.Amount))
	}
	return effects, nil
}

var fixedManaColors = map[string]core.Color{
	"ManaProduceW": core.White, "ManaProduceU": core.Blue, "ManaProduceB": core.Black,
	"ManaProduceR": core.Red, "ManaProduceG": core.Green, "ManaProduceC": core.Colorless,
}

func compileFixedMana(node taggedNode, productions []mage.ManaProduction) ([]mage.ManaProduction, error) {
	if node.Tag == "And" {
		var symbols []json.RawMessage
		if err := node.decodeArgs(&symbols); err != nil {
			return nil, err
		}
		for i, symbol := range symbols {
			part, err := decodeTaggedNode(symbol, "_ManaProduce", node.argPath(i))
			if err != nil {
				return nil, err
			}
			productions, err = compileFixedMana(part, productions)
			if err != nil {
				return nil, err
			}
		}
		return productions, nil
	}
	color, ok := fixedManaColors[node.Tag]
	if !ok {
		return nil, node.unsupported()
	}
	if err := node.rejectArgs(); err != nil {
		return nil, err
	}
	if last := len(productions) - 1; last >= 0 && productions[last].Color == color {
		productions[last].Amount++
		return productions, nil
	}
	return append(productions, mage.ManaProduction{Color: color, Amount: 1}), nil
}
