package mage

import (
	"fmt"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// spellPaymentTransaction is the locked CR 601.2f total cost for one spell.
// prepareSpellPaymentTransaction resolves branching costs, combines every mana
// component, and proves the complete payment on a game clone before Commit
// mutates live state.
type spellPaymentTransaction struct {
	game        *Game
	card        *Card
	controller  uuid.UUID
	zone        Zone
	payment     *costPaymentTransaction
	buybackPaid bool
}

type spellPaymentSpec struct {
	Card       *Card
	Controller uuid.UUID
	Zone       Zone
	Mana       ManaCost
	Costs      []Cost
	Targets    []uuid.UUID
	XValue     int
	AnyColor   bool
}

func (g *Game) spellGenericCostAdjustment(controller uuid.UUID, card *Card, targets []uuid.UUID, includePossibleReductions bool) int {
	rules := g.effects.Rules
	increase, reduction := 0, 0
	if len(rules.SpellCostIncreases) > 0 || len(rules.SpellCostReductions) > 0 {
		for _, color := range card.Colors() {
			increase += max(0, rules.SpellCostIncrease(color))
			reduction += max(0, rules.SpellCostReduction(color))
		}
	}
	if len(rules.SpellTypeCostReductions) > 0 {
		for _, kind := range card.Types() {
			reduction += max(0, rules.SpellTypeCostReduction(kind))
		}
	}
	increase += applyExternalCostIncreases(g, controller, card)
	reduction += applySelfCostReductions(g, controller, card, targets, includePossibleReductions)
	reduction += applyExternalCostReductions(g, controller, card)
	return increase - reduction
}

func (g *Game) spellAdditionalCosts(spec spellPaymentSpec) []Cost {
	costs := slices.Clone(spec.Costs)
	costs = append(costs, spec.Card.AdditionalCosts()...)
	for _, ability := range spec.Card.abilities {
		if spell, ok := ability.(*SpellAbility); ok && spell.Kind() == ActionSpell {
			costs = append(costs, spell.Costs()...)
		}
	}
	return g.prepareActionCosts(costs, spec.Targets, spec.XValue)
}

func (g *Game) spellManaPayment(spec spellPaymentSpec, additionalMana ManaCost, availableLife int) (mana ManaCost, lifeLoss int) {
	mana = resolvedSpellManaCost(spec.Mana, spec.XValue)
	baseGeneric := mana.Generic
	addActionManaCost(&mana, additionalMana)
	adjustment := g.spellGenericCostAdjustment(spec.Controller, spec.Card, spec.Targets, false)
	mana.Generic = max(0, mana.Generic+adjustment)

	if g.effects.Rules.IsChannelActive(spec.Controller) {
		// Keep the base Channel payment. Use mana for extra costs that life cannot cover.
		baseLife := max(0, baseGeneric+adjustment)
		lifeLoss = min(mana.Generic, max(baseLife, availableLife-1))
		mana.Generic -= lifeLoss
	}
	if spec.AnyColor {
		mana = flattenManaCost(mana)
	}
	return mana, lifeLoss
}

func (g *Game) canAffordSpellAnnouncement(player Player, card *Card, x int, targets []uuid.UUID) bool {
	spec := spellPaymentSpec{
		Card: card, Controller: player.PlayerID(), Mana: card.ManaCost(), XValue: x, Targets: targets,
	}
	additionalMana, nonMana := splitSpellManaCosts(g.spellAdditionalCosts(spec), x)
	additionalLife := spellLifeCosts(nonMana)
	mana, lifeLoss := g.spellManaPayment(spec, additionalMana, player.Life()-additionalLife)
	life := additionalLife + lifeLoss
	if life > 0 && player.Life() <= life {
		return false
	}
	return g.CanAfford(spec.Controller, mana, SpellContextForCard(card))
}

func (g *Game) prepareSpellPaymentTransaction(spec spellPaymentSpec) (*spellPaymentTransaction, error) {
	if spec.Card == nil {
		return nil, ErrSourceNotFound
	}
	player := g.GetPlayer(spec.Controller)
	if player == nil {
		return nil, ErrPlayerNotFound
	}
	additionalMana, nonMana := splitSpellManaCosts(g.spellAdditionalCosts(spec), spec.XValue)
	var validation *Game
	var outcomes map[uuid.UUID]bool
	var buybackPaid bool
	if len(nonMana) > 0 {
		validation = g.Clone()
		validation.resolution.SetX(spec.XValue)
		if validation.removeCardFromZone(spec.Controller, spec.Card.ID(), spec.Zone) == nil {
			return nil, fmt.Errorf("could not move %s from %s while validating its total cost", spec.Card.Name(), spec.Zone)
		}

		canAffordBuyback := func(bb *buybackCost) bool {
			bbMana, bbNonMana := splitSpellManaCosts(bb.costs, spec.XValue)
			for _, sub := range bbNonMana {
				if !sub.CanPay(spec.Card.ID(), spec.Controller, validation) {
					return false
				}
			}
			combinedAdditional := additionalMana
			addActionManaCost(&combinedAdditional, bbMana)
			bbLife := spellLifeCosts(nonMana) + spellLifeCosts(bbNonMana)
			neededMana, lifeLoss := validation.spellManaPayment(spec, combinedAdditional, player.Life()-bbLife)
			if totalLife := bbLife + lifeLoss; totalLife > 0 && player.Life() <= totalLife {
				return false
			}
			return validation.CanAfford(spec.Controller, neededMana, SpellContextForCard(spec.Card))
		}

		lockedCosts, optionalOutcomes, paidBuyback, err := lockPaymentCosts(nonMana, spec.Card.ID(), spec.Controller, spec.Targets, spec.XValue, validation, player, canAffordBuyback)
		if err != nil {
			return nil, err
		}
		lockedMana, lockedNonMana := splitSpellManaCosts(lockedCosts, spec.XValue)
		addActionManaCost(&additionalMana, lockedMana)
		nonMana = lockedNonMana
		outcomes = optionalOutcomes
		buybackPaid = paidBuyback
	}

	totalMana, lifeLoss := g.spellManaPayment(spec, additionalMana, player.Life()-spellLifeCosts(nonMana))
	payment, err := g.prepareCostPaymentTransaction(costPaymentSpec{
		Controller:             spec.Controller,
		SourceID:               spec.Card.ID(),
		Mana:                   totalMana,
		LifeLoss:               lifeLoss,
		Costs:                  nonMana,
		OptionalOutcomes:       outcomes,
		Hint:                   AutoTapHint{CastingCard: spec.Card.ID()},
		SpellContext:           SpellContextForCard(spec.Card),
		ResetDrainedBeforeMana: true,
	}, validation)
	if err != nil {
		return nil, fmt.Errorf("cannot pay total mana cost %s for %s: %w", totalMana, spec.Card.Name(), err)
	}

	return &spellPaymentTransaction{
		game:        g,
		card:        spec.Card,
		controller:  spec.Controller,
		zone:        spec.Zone,
		payment:     payment,
		buybackPaid: buybackPaid,
	}, nil
}

func splitSpellManaCosts(costs []Cost, xValue int) (ManaCost, []Cost) {
	return splitAndResolveManaCosts(costs, xValue, uuid.Nil(), nil, false)
}

func splitAndResolveManaCosts(costs []Cost, xValue int, sourceID uuid.UUID, g *Game, applyActivationReduction bool) (ManaCost, []Cost) {
	var total ManaCost
	var nonMana []Cost
	for _, cost := range costs {
		switch payment := cost.(type) {
		case *ManaCostPayment:
			component := payment.MC
			if applyActivationReduction && g != nil {
				component = payment.reducedCost(sourceID, g)
			}
			addActionManaCost(&total, resolvedSpellManaCost(component, xValue))
		case *xManaCost:
			total.Generic += xValue
		default:
			nonMana = append(nonMana, cost)
		}
	}
	return total, nonMana
}

func spellLifeCosts(costs []Cost) int {
	total := 0
	for _, cost := range costs {
		total += LifePaymentAmount(cost)
	}
	return total
}

func resolvedSpellManaCost(cost ManaCost, xValue int) ManaCost {
	if cost.HasX {
		cost.Generic += xValue * max(1, cost.XCount)
		cost.HasX = false
		cost.XCount = 0
	}
	return cost
}

func flattenManaCost(cost ManaCost) ManaCost {
	return ManaCost{Generic: cost.CMC() - cost.Colorless, Colorless: cost.Colorless}
}

func lockPaymentCosts(costs []Cost, sourceID, controller uuid.UUID, targets []uuid.UUID, xValue int, validation *Game, chooser Player, canAffordBuyback func(*buybackCost) bool) (locked []Cost, outcomes map[uuid.UUID]bool, buybackPaid bool, err error) {
	outcomes = make(map[uuid.UUID]bool)
	lockedDiscards := make(map[uuid.UUID]bool)
	var lock func(Cost) error
	lock = func(cost Cost) error {
		switch choice := cost.(type) {
		case *eitherCost:
			var payable []Cost
			var labels []string
			for _, option := range choice.options {
				if option.CanPay(sourceID, controller, validation) {
					payable = append(payable, option)
					labels = append(labels, option.Text())
				}
			}
			if len(payable) == 0 {
				return fmt.Errorf("cannot pay additional cost: %s", choice.Text())
			}
			selected := 0
			if len(payable) > 1 {
				selected = chooser.ChooseMode(labels, choice.Text())
				if selected < 0 || selected >= len(payable) {
					selected = 0
				}
			}
			return lock(payable[selected])
		case *optionalCost:
			outcomes[sourceID] = false
			if choice.inner.CanPay(sourceID, controller, validation) && chooser.ChooseMayAbility(choice.prompt) {
				outcomes[sourceID] = true
				return lock(choice.inner)
			}
			return nil
		case *buybackCost:
			if canAffordBuyback != nil && canAffordBuyback(choice) && chooser.ChooseMayAbility(choice.prompt) {
				for _, sub := range choice.costs {
					if err := lock(sub); err != nil {
						return err
					}
				}
				buybackPaid = true
			}
			return nil
		case *discardCost:
			selection, err := choice.lock(chooser, validation, lockedDiscards)
			if err != nil {
				return err
			}
			for _, id := range selection.cards {
				lockedDiscards[id] = true
			}
			locked = append(locked, selection)
			return nil
		default:
			locked = append(locked, cost)
			return nil
		}
	}
	for _, cost := range costs {
		if contextual, ok := cost.(contextualActionCost); ok {
			cost = contextual.resolveActionCost(actionCostContext{Targets: targets, XValue: xValue})
		}
		if err := lock(cost); err != nil {
			return nil, nil, false, err
		}
	}
	return locked, outcomes, buybackPaid, nil
}

// Commit moves the proposed card out of its source zone, activates the exact
// prevalidated mana plan, and pays the locked total cost once.
func (tx *spellPaymentTransaction) Commit() error {
	if tx.game.removeCardFromZone(tx.controller, tx.card.ID(), tx.zone) == nil {
		return fmt.Errorf("could not remove %s from %s", tx.card.Name(), tx.zone)
	}
	tx.game.resolution.SetLastCostReveal(nil)
	return tx.payment.Commit()
}
