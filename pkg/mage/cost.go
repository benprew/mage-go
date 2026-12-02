package mage

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Cost represents a cost to pay for a spell or ability.
type Cost interface {
	CanPay(sourceID uuid.UUID, controller uuid.UUID, g *Game) bool
	Pay(sourceID uuid.UUID, controller uuid.UUID, g *Game) error
	Text() string
}

// ManaCostPayment wraps a ManaCost as a Cost.
type ManaCostPayment struct {
	MC ManaCost
}

// ManaCostOf creates a cost that requires paying the given mana cost string (e.g. "{1}{R}").
func ManaCostOf(s string) Cost {
	return &ManaCostPayment{MC: ParseManaCost(s)}
}

// GenericCost creates a cost that requires paying n generic mana.
func GenericCost(n int) Cost {
	return &ManaCostPayment{MC: ManaCost{Generic: n}}
}

type actionCostContext struct {
	Targets []uuid.UUID
	XValue  int
}

type contextualActionCost interface {
	Cost
	resolveActionCost(actionCostContext) Cost
}

type manaCostPerTarget struct {
	perTarget ManaCost
}

// ManaCostPerTarget creates a contextual mana cost multiplied by the number
// of targets chosen for the spell or ability. Target identities are acquired
// before this cost is evaluated and paid.
func ManaCostPerTarget(cost string) Cost {
	return &manaCostPerTarget{perTarget: ParseManaCost(cost)}
}

func (c *manaCostPerTarget) CanPay(uuid.UUID, uuid.UUID, *Game) bool { return true }
func (c *manaCostPerTarget) Pay(uuid.UUID, uuid.UUID, *Game) error {
	return fmt.Errorf("per-target mana cost requires action context")
}
func (c *manaCostPerTarget) Text() string { return c.perTarget.String() + " for each target" }
func (c *manaCostPerTarget) resolveActionCost(ctx actionCostContext) Cost {
	return &ManaCostPayment{MC: multiplyManaCost(c.perTarget, len(ctx.Targets))}
}

type manaCostPerTargetBeyondFirst struct {
	perTarget ManaCost
}

// ManaCostPerTargetBeyondFirst creates a contextual mana cost multiplied by
// the number of targets beyond the first (max(0, len(targets) - 1)).
func ManaCostPerTargetBeyondFirst(cost string) Cost {
	return &manaCostPerTargetBeyondFirst{perTarget: ParseManaCost(cost)}
}

func (c *manaCostPerTargetBeyondFirst) CanPay(uuid.UUID, uuid.UUID, *Game) bool { return true }
func (c *manaCostPerTargetBeyondFirst) Pay(uuid.UUID, uuid.UUID, *Game) error {
	return fmt.Errorf("per-target mana cost requires action context")
}
func (c *manaCostPerTargetBeyondFirst) Text() string {
	return c.perTarget.String() + " for each target beyond the first"
}
func (c *manaCostPerTargetBeyondFirst) resolveActionCost(ctx actionCostContext) Cost {
	if len(ctx.Targets) <= 1 {
		return &ManaCostPayment{}
	}
	return &ManaCostPayment{MC: multiplyManaCost(c.perTarget, len(ctx.Targets)-1)}
}

func multiplyManaCost(mc ManaCost, n int) ManaCost {
	if n <= 0 {
		return ManaCost{}
	}
	out := ManaCost{
		Generic:   mc.Generic * n,
		Colorless: mc.Colorless * n,
		White:     mc.White * n,
		Blue:      mc.Blue * n,
		Black:     mc.Black * n,
		Red:       mc.Red * n,
		Green:     mc.Green * n,
		HasX:      mc.HasX,
		XCount:    mc.XCount * n,
	}
	for range n {
		out.Hybrid = append(out.Hybrid, mc.Hybrid...)
	}
	return out
}

func (c *ManaCostPayment) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	mc := c.reducedCost(sourceID, g)
	// Spell casting extracts this cost into the locked total-mana transaction;
	// this standalone path is used by activated and other non-spell actions.
	return g.CanAfford(controller, mc, nil)
}

func (c *ManaCostPayment) Pay(sourceID, controller uuid.UUID, g *Game) error {
	tx, err := g.prepareActionPaymentTransaction(actionPaymentSpec{
		Controller:               controller,
		SourceID:                 sourceID,
		Costs:                    []Cost{c},
		ApplyActivationReduction: true,
	})
	if err != nil {
		return err
	}
	return tx.Commit()
}

// reducedCost applies activation cost reductions (e.g. Power Artifact) to the mana cost.
// The reduction lowers the generic component but can't reduce total mana below 1.
func (c *ManaCostPayment) reducedCost(sourceID uuid.UUID, g *Game) ManaCost {
	reduction := g.effects.Rules.ActivationCostReductions[sourceID]
	if reduction <= 0 {
		return c.MC
	}
	mc := c.MC
	// If the ability costs mana, the cost must be at least one mana.
	minGeneric := 0
	if total := mc.CMC(); total > 0 {
		minGeneric = max(0, 1-(total-mc.Generic))
	}
	mc.Generic = max(minGeneric, mc.Generic-reduction)
	return mc
}

func (c *ManaCostPayment) Text() string {
	return c.MC.String()
}

// tap implements both Cost and Effect. As a cost it taps the source
// permanent ({T}). As an effect it taps ctx.Targets[0]. Single DSL constructor
// (Tap) — the call site (cost slot vs effect slot) selects the path.
type tap struct{}

// Tap creates a tap operation usable as a Cost (taps source) or Effect (taps
// target). The call site (cost slot vs effect slot) selects the path.
func Tap() *tap { return &tap{} }

// --- Cost interface ---

func (c *tap) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.FindPermanent(sourceID)
	return p != nil && !p.Tapped && p.CanTapForEffect(g)
}

func (c *tap) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.FindPermanent(sourceID)
	if p == nil {
		return ErrSourceNotFound
	}
	if p.Tapped {
		return ErrSourceTapped
	}
	g.TapPermanent(p)
	return nil
}

// --- Effect / Cost shared ---

// Text returns the cost-style symbol "{T}". This is what the eval heuristic
// (AbilityQuality) and rules-text rendering expect for tap costs. When used
// as an effect, the rendered string is the same — slightly less descriptive
// than "tap target permanent" but consistent.
func (c *tap) Text() string { return "{T}" }

// --- Effect interface ---

func (c *tap) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment, Taps: true}
}

// removeCountersCost requires removing counters from the source.
type removeCountersCost struct {
	ct     CounterType
	amount int
}

// RemoveCountersCost creates a cost that requires removing n counters of the given type from the source.
func RemoveCountersCost(ct CounterType, n int) Cost {
	return &removeCountersCost{ct: ct, amount: n}
}

func (c *removeCountersCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.FindPermanent(sourceID)
	return p != nil && int(p.Counters[c.ct]) >= c.amount
}

func (c *removeCountersCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.MutablePermanent(sourceID)
	if p == nil {
		return ErrSourceNotFound
	}
	if !p.RemoveCounter(c.ct, c.amount) {
		return fmt.Errorf("not enough %s counters", c.ct)
	}
	return nil
}

func (c *removeCountersCost) Text() string {
	return fmt.Sprintf("Remove %d %s counter(s)", c.amount, c.ct)
}

// removeXCountersCost requires removing X counters of the given type from
// the source, where X is the current activation X (g.currentX). Used by
// abilities like Chamber Sentry: "{X}, {T}, Remove X +1/+1 counters from
// this creature: …".
type removeXCountersCost struct {
	ct CounterType
}

// RemoveXCountersFromSourceCost creates a cost that removes X counters of
// the given type from the source permanent, where X is the activation's
// X value (set via ActivateAbilityWithX). When X = 0, no counters are
// removed and the cost is trivially payable.
func RemoveXCountersFromSourceCost(ct CounterType) Cost {
	return &removeXCountersCost{ct: ct}
}

func (c *removeXCountersCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	x := g.resolution.X()
	if x <= 0 {
		return true
	}
	p := g.FindPermanent(sourceID)
	return p != nil && int(p.Counters[c.ct]) >= x
}

func (c *removeXCountersCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	x := g.resolution.X()
	if x <= 0 {
		return nil
	}
	p := g.MutablePermanent(sourceID)
	if p == nil {
		return ErrSourceNotFound
	}
	if !p.RemoveCounter(c.ct, x) {
		return fmt.Errorf("not enough %s counters to remove %d", c.ct, x)
	}
	return nil
}

func (c *removeXCountersCost) Text() string {
	return fmt.Sprintf("Remove X %s counter(s)", c.ct)
}

// requireCountersCost is a gate cost that checks for N+ counters but does not remove them.
type requireCountersCost struct {
	ct     CounterType
	amount int
}

// RequireCountersCost creates a cost that requires the source to have at least n counters
// of the given type. The counters are NOT removed when the cost is paid.
func RequireCountersCost(ct CounterType, n int) Cost {
	return &requireCountersCost{ct: ct, amount: n}
}

func (c *requireCountersCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.FindPermanent(sourceID)
	return p != nil && int(p.Counters[c.ct]) >= c.amount
}

func (c *requireCountersCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	// Gate cost only — counters are not removed
	return nil
}

func (c *requireCountersCost) Text() string {
	return fmt.Sprintf("Requires %d+ %s counter(s)", c.amount, c.ct)
}

// lifePayCost requires paying life.
type lifePayCost struct {
	amount int
}

// LifePayCost creates a cost that requires the controller to pay life.
func LifePayCost(amount int) Cost {
	return &lifePayCost{amount: amount}
}

// LifePaymentAmount reports the life required by a life-payment cost, or zero
// for costs that do not pay life.
func LifePaymentAmount(cost Cost) int {
	if lifeCost, ok := cost.(*lifePayCost); ok {
		return lifeCost.amount
	}
	return 0
}

func (c *lifePayCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	return p != nil && p.Life() > c.amount // must have more life than cost
}

func (c *lifePayCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	g.PlayerLoseLife(p, c.amount)
	return nil
}

func (c *lifePayCost) Text() string {
	return fmt.Sprintf("Pay %d life", c.amount)
}

// tapMatchingCost requires tapping an untapped permanent you control matching a filter.
type tapMatchingCost struct {
	filter           ObjectFilter
	text             string
	includeSource    bool
	ignoreSummonSick bool
}

// TapMatchingCost creates a cost that requires tapping an untapped permanent you control
// (other than the source) that matches the given filter.
func TapMatchingCost(filter ObjectFilter, text string) Cost {
	return &tapMatchingCost{filter: filter, text: text}
}

// TapMatchingIncludingSourceCost creates a cost that taps an untapped permanent
// that the controller controls, including the source and summoning-sick creatures.
func TapMatchingIncludingSourceCost(filter ObjectFilter, text string) Cost {
	return &tapMatchingCost{filter: filter, text: text, includeSource: true, ignoreSummonSick: true}
}

// TapCreatureCost creates a cost that requires tapping an untapped creature you control
// (other than the source). Used by convoke-like abilities and tap-creature costs.
func TapCreatureCost() Cost {
	return TapMatchingCost(IsCreature, "Tap an untapped creature you control")
}

func (c *tapMatchingCost) matches(p *Permanent, sourceID, controller uuid.UUID, g *Game, ability AbilityContext) bool {
	if p.ControllerID() != controller || p.Tapped {
		return false
	}
	if !c.includeSource && p.ID() == sourceID {
		return false
	}
	if !c.ignoreSummonSick && !p.CanTapForEffect(g) {
		return false
	}
	return c.filter.Match(p, g, ability)
}

func (c *tapMatchingCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	ability := AbilityContext{SourceID: sourceID, Controller: controller}
	for _, p := range g.zones.battlefield {
		if c.matches(p, sourceID, controller, g, ability) {
			return true
		}
	}
	return false
}

func (c *tapMatchingCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	ability := AbilityContext{SourceID: sourceID, Controller: controller}
	var candidates []*Permanent
	for _, p := range g.zones.battlefield {
		if c.matches(p, sourceID, controller, g, ability) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no permanent to tap")
	}
	player := g.GetPlayer(controller)
	chosen := player.ChoosePermanent(candidates, c.text, g)
	if chosen == nil {
		return fmt.Errorf("no permanent chosen")
	}
	g.TapPermanent(chosen)
	return nil
}

func (c *tapMatchingCost) Text() string { return c.text }

// discardCost requires discarding cards from hand.
type discardCost struct {
	amount int
	filter ObjectFilter
	text   string
	cards  []uuid.UUID
}

// DiscardCost creates a cost that requires the controller to discard n cards.
func DiscardCost(n int) Cost {
	return &discardCost{amount: n}
}

// DiscardMatchingCost creates a cost that discards n cards from hand that match filter.
func DiscardMatchingCost(n int, filter ObjectFilter, text string) Cost {
	return &discardCost{amount: n, filter: filter, text: text}
}

func (c *discardCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	if p == nil {
		return false
	}
	matching := 0
	for _, card := range p.Hand() {
		if c.filter.IsZero() || c.filter.Match(card, g) {
			matching++
		}
	}
	if matching < c.amount {
		return false
	}
	for _, id := range c.cards {
		if !slices.ContainsFunc(p.Hand(), func(card *Card) bool { return card.ID() == id && (c.filter.IsZero() || c.filter.Match(card, g)) }) {
			return false
		}
	}
	return true
}

func (c *discardCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	locked := c
	if c.cards == nil {
		var err error
		locked, err = c.lock(p, g, nil)
		if err != nil {
			return err
		}
	}
	if !locked.CanPay(sourceID, controller, g) {
		return fmt.Errorf("cards chosen for discard are no longer in hand")
	}
	for _, id := range locked.cards {
		g.PlayerDiscard(p, id)
	}
	return nil
}

func (c *discardCost) lock(chooser Player, g *Game, excluded map[uuid.UUID]bool) (*discardCost, error) {
	if c.cards != nil {
		return c, nil
	}
	player := g.GetPlayer(chooser.PlayerID())
	if player == nil {
		return nil, ErrPlayerNotFound
	}
	hand := player.Hand()
	available := make([]*Card, 0, len(hand))
	for _, card := range hand {
		if !excluded[card.ID()] && (c.filter.IsZero() || c.filter.Match(card, g)) {
			available = append(available, card)
		}
	}
	if len(available) < c.amount {
		return nil, fmt.Errorf("not enough cards to discard")
	}
	var chosen []*Card
	if c.filter.IsZero() && sameCardSet(available, chooser.Hand()) {
		chosen = chooser.ChooseCardsFromHand(c.amount, "discard cost", g)
	} else {
		// A spell leaves hand, a filter restricts choices, or an earlier discard locks cards.
		candidates := slices.Clone(available)
		chosen = make([]*Card, 0, c.amount)
		for range c.amount {
			card := chooser.ChooseCardFromHand(candidates, "discard cost", g)
			if card == nil {
				break
			}
			index := slices.IndexFunc(candidates, func(candidate *Card) bool { return candidate.ID() == card.ID() })
			if index < 0 {
				return nil, fmt.Errorf("card chosen for discard is not in hand")
			}
			chosen = append(chosen, card)
			candidates = slices.Delete(candidates, index, index+1)
		}
	}
	if len(chosen) != c.amount {
		return nil, fmt.Errorf("discard cost requires %d card(s)", c.amount)
	}
	ids := make([]uuid.UUID, 0, c.amount)
	for _, card := range chosen {
		if card == nil || slices.Contains(ids, card.ID()) || !slices.ContainsFunc(available, func(candidate *Card) bool { return candidate.ID() == card.ID() }) {
			return nil, fmt.Errorf("discard cost requires distinct cards in hand")
		}
		ids = append(ids, card.ID())
	}
	return &discardCost{amount: c.amount, filter: c.filter, text: c.text, cards: ids}, nil
}

func sameCardSet(a, b []*Card) bool {
	if len(a) != len(b) {
		return false
	}
	for _, card := range a {
		if !slices.ContainsFunc(b, func(other *Card) bool { return other.ID() == card.ID() }) {
			return false
		}
	}
	return true
}

func (c *discardCost) Text() string {
	if c.text != "" {
		return c.text
	}
	if c.amount == 1 {
		return "Discard a card"
	}
	return fmt.Sprintf("Discard %d cards", c.amount)
}

// discardCardsWithDifferentNamesCost is a Cost that requires the
// controller to discard `amount` cards from their hand whose names are
// all distinct (CR 117 cost-payment validity is checked by CanPay).
// Used by Ormos, Archive Keeper — "Discard three cards with different
// names". The chosen set is solicited via Player.ChooseCardsFromHand;
// if the player's selection isn't a valid distinct-name set the cost
// falls back to a deterministic distinct-name selection from hand.
type discardCardsWithDifferentNamesCost struct {
	amount int
}

// DiscardCardsWithDifferentNamesCost creates a cost that requires the
// controller to discard n cards with mutually distinct names. The cost
// is unpayable unless the controller has at least n distinctly-named
// cards in hand.
func DiscardCardsWithDifferentNamesCost(n int) Cost {
	return &discardCardsWithDifferentNamesCost{amount: n}
}

// distinctNameCards returns up to amount cards from hand with mutually
// distinct names, in hand order. Used by both CanPay (length check) and
// Pay (deterministic fallback).
func (c *discardCardsWithDifferentNamesCost) distinctNameCards(hand []*Card) []*Card {
	seen := make(map[string]bool, c.amount)
	out := make([]*Card, 0, c.amount)
	for _, card := range hand {
		if seen[card.Name()] {
			continue
		}
		seen[card.Name()] = true
		out = append(out, card)
		if len(out) == c.amount {
			break
		}
	}
	return out
}

func (c *discardCardsWithDifferentNamesCost) CanPay(_, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	if p == nil {
		return false
	}
	return len(c.distinctNameCards(p.Hand())) >= c.amount
}

func (c *discardCardsWithDifferentNamesCost) Pay(_, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	chosen := p.ChooseCardsFromHand(c.amount, c.Text(), g)
	valid := len(chosen) == c.amount
	if valid {
		seen := make(map[string]bool, c.amount)
		for _, card := range chosen {
			if card == nil || seen[card.Name()] {
				valid = false
				break
			}
			seen[card.Name()] = true
		}
	}
	if !valid {
		chosen = c.distinctNameCards(p.Hand())
		if len(chosen) < c.amount {
			return fmt.Errorf("not enough distinctly-named cards to discard")
		}
	}
	for _, card := range chosen {
		g.PlayerDiscard(p, card.ID())
	}
	return nil
}

func (c *discardCardsWithDifferentNamesCost) Text() string {
	if c.amount == 1 {
		return "Discard a card"
	}
	return fmt.Sprintf("Discard %d cards with different names", c.amount)
}

// revealFromHandCost is an additional cost that requires the controller
// to reveal a card from their hand matching the given filter. The card
// stays in hand after being revealed (CR 701.16) — no zone change.
//
// Used by "as an additional cost, reveal an X card from your hand"
// (Wren's Run Vanquisher's first OR branch, etc.).
type revealFromHandCost struct {
	filter ObjectFilter
	label  string
}

// RevealFromHandCost creates a cost that requires revealing a card from
// the controller's hand that matches filter. Combine with [EitherCost]
// to encode "reveal X or pay {N}" patterns.
//
// Example: Wren's Run Vanquisher — "As an additional cost to cast this
// spell, reveal an Elf card from your hand or pay {3}":
//
//	WithAdditionalCost(EitherCost(
//	    RevealFromHandCost(ObjectHasSubtype("Elf"), "Reveal an Elf card"),
//	    ManaCostOf("{3}"),
//	))
func RevealFromHandCost(filter ObjectFilter, label string) Cost {
	return &revealFromHandCost{filter: filter, label: label}
}

func (c *revealFromHandCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	if p == nil {
		return false
	}
	ctx := AbilityContext{SourceID: sourceID, Controller: controller}
	for _, card := range p.Hand() {
		// Skip the card currently being cast (it is no longer in hand
		// by the time costs are paid, but defensively skip).
		if card.ID() == sourceID {
			continue
		}
		if c.filter.IsZero() || c.filter.Match(card, g, ctx) {
			return true
		}
	}
	return false
}

func (c *revealFromHandCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	ctx := AbilityContext{SourceID: sourceID, Controller: controller}
	var matches []*Card
	for _, card := range p.Hand() {
		if card.ID() == sourceID {
			continue
		}
		if c.filter.IsZero() || c.filter.Match(card, g, ctx) {
			matches = append(matches, card)
		}
	}
	if len(matches) == 0 {
		return fmt.Errorf("no matching card to reveal")
	}
	// Use ChooseCardsFromHand to pick one. For TestPlayer this routes
	// through scripted choices; for BasePlayer it returns the first.
	// We delegate the picking by passing the matches as if they were a
	// standalone hand via ChooseFromCards on the player when available;
	// otherwise pick the first match.
	chosen := matches[0]
	if cp, ok := p.(interface {
		ChooseFromCards(cards []*Card, reason string) *Card
	}); ok {
		if c2 := cp.ChooseFromCards(matches, c.label); c2 != nil {
			chosen = c2
		}
	}
	// Reveal the card; no zone change (CR 701.16). The card stays in
	// hand. Engine clients can observe the reveal via [Game.LastCostReveal].
	g.resolution.SetLastCostReveal(chosen)
	return nil
}

// LastCostReveal returns the most recently revealed card from a
// [RevealFromHandCost] payment, or nil if none.
func (g *Game) LastCostReveal() *Card { return g.resolution.LastCostReveal() }

func (c *revealFromHandCost) Text() string {
	if c.label != "" {
		return c.label
	}
	return "Reveal a card from your hand"
}

// eitherCost is a branching additional cost: the controller chooses one of
// several alternatives at pay time. Used for "as an additional cost,
// discard a card or pay {N}" and similar OR-style additional costs.
type eitherCost struct {
	options []Cost
}

// EitherCost creates a branching cost that lets the controller pick which
// underlying cost to pay (CR 118.1 — "or" in cost text). All options are
// tried during CanPay; payment routes to the option chosen by the player
// via ChooseMode. If only one option is payable, that one is selected
// automatically.
//
// Example: "As an additional cost, discard a card or pay {5}." →
// EitherCost(DiscardCost(1), ManaCostOf("{5}")).
func EitherCost(options ...Cost) Cost {
	return &eitherCost{options: options}
}

func (c *eitherCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	for _, opt := range c.options {
		if opt.CanPay(sourceID, controller, g) {
			return true
		}
	}
	return false
}

func (c *eitherCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	var payable []int
	var labels []string
	for i, opt := range c.options {
		if opt.CanPay(sourceID, controller, g) {
			payable = append(payable, i)
			labels = append(labels, opt.Text())
		}
	}
	if len(payable) == 0 {
		return fmt.Errorf("no payable option")
	}
	if len(payable) == 1 {
		return c.options[payable[0]].Pay(sourceID, controller, g)
	}
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	choice := p.ChooseMode(labels, c.Text())
	if choice < 0 || choice >= len(payable) {
		choice = 0
	}
	return c.options[payable[choice]].Pay(sourceID, controller, g)
}

func (c *eitherCost) Text() string {
	var parts strings.Builder
	for i, opt := range c.options {
		if i > 0 {
			parts.WriteString(" or ")
		}
		parts.WriteString(opt.Text())
	}
	return parts.String()
}

// exileFromGraveyardCost requires exiling cards from your graveyard.
type exileFromGraveyardCost struct {
	amount int
}

// ExileFromGraveyardCost creates a cost that requires the controller to exile n cards from their graveyard.
func ExileFromGraveyardCost(n int) Cost {
	return &exileFromGraveyardCost{amount: n}
}

func (c *exileFromGraveyardCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	return p != nil && len(p.Graveyard()) >= c.amount
}

func (c *exileFromGraveyardCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	gy := p.Graveyard()
	n := min(c.amount, len(gy))
	ids := make([]uuid.UUID, 0, n)
	for i := range n {
		ids = append(ids, gy[i].ID())
	}
	removed := g.MoveCardsFromGraveyard(controller, ids, ZoneExile)
	for _, card := range removed {
		g.ExileCard(card, sourceID)
	}
	return nil
}

func (c *exileFromGraveyardCost) Text() string {
	if c.amount == 1 {
		return "Exile a card from your graveyard"
	}
	return fmt.Sprintf("Exile %d cards from your graveyard", c.amount)
}

type exileMatchingCardFromGraveyardCost struct {
	filter ObjectFilter
	text   string
}

// ExileMatchingCardFromGraveyardCost creates a cost that requires the controller
// to exile a card matching the given filter from their graveyard.
func ExileMatchingCardFromGraveyardCost(filter ObjectFilter, text string) Cost {
	return &exileMatchingCardFromGraveyardCost{filter: filter, text: text}
}

func (c *exileMatchingCardFromGraveyardCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	if p == nil {
		return false
	}
	ctx := AbilityContext{SourceID: sourceID, Controller: controller}
	return slices.ContainsFunc(p.Graveyard(), func(card *Card) bool {
		return c.filter.Match(card, g, ctx)
	})
}

func (c *exileMatchingCardFromGraveyardCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	ctx := AbilityContext{SourceID: sourceID, Controller: controller}
	var candidates []*Card
	for _, card := range p.Graveyard() {
		if c.filter.Match(card, g, ctx) {
			candidates = append(candidates, card)
		}
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no matching card in graveyard to exile")
	}
	chosen := p.ChooseCardFromGraveyard(candidates, c.text, g)
	if chosen == nil {
		chosen = candidates[0]
	}
	removed, ok := g.MoveFromGraveyard(controller, chosen.ID(), ZoneExile)
	if !ok || removed == nil {
		return fmt.Errorf("failed to move card %s from graveyard", chosen.Name())
	}
	g.ExileCard(removed, sourceID)
	g.SetLastExiledCard(removed)
	return nil
}

func (c *exileMatchingCardFromGraveyardCost) Text() string {
	if c.text != "" {
		return c.text
	}
	return "Exile a card from your graveyard"
}

// returnToHandCost requires returning a permanent you control to its owner's hand.
type returnToHandCost struct {
	filter        *ObjectFilter
	includeSource bool
	text          string
}

// ReturnToHandCost creates a cost that requires bouncing a permanent you control to hand.
// Pass nil for filter to allow any permanent.
func ReturnToHandCost(filter *ObjectFilter) Cost {
	return &returnToHandCost{filter: filter}
}

// ReturnMatchingToHandCost creates a cost that returns a matching permanent that
// the controller controls to its owner's hand, including the source.
func ReturnMatchingToHandCost(filter ObjectFilter, text string) Cost {
	f := filter
	return &returnToHandCost{filter: &f, includeSource: true, text: text}
}

func (c *returnToHandCost) matchFilter(p *Permanent, g *Game, ability AbilityContext) bool {
	return c.filter == nil || c.filter.Match(p, g, ability)
}

func (c *returnToHandCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	ability := AbilityContext{SourceID: sourceID, Controller: controller}
	for _, p := range g.zones.battlefield {
		if p.ControllerID() == controller && (c.includeSource || p.ID() != sourceID) && c.matchFilter(p, g, ability) {
			return true
		}
	}
	return false
}

func (c *returnToHandCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	ability := AbilityContext{SourceID: sourceID, Controller: controller}
	var candidates []*Permanent
	for _, p := range g.zones.battlefield {
		if p.ControllerID() == controller && (c.includeSource || p.ID() != sourceID) && c.matchFilter(p, g, ability) {
			candidates = append(candidates, p)
		}
	}
	if len(candidates) == 0 {
		return fmt.Errorf("no permanent to return")
	}
	player := g.GetPlayer(controller)
	chosen := player.ChoosePermanent(candidates, "return to hand cost", g)
	if chosen == nil {
		return fmt.Errorf("no permanent chosen")
	}
	isToken := chosen.IsToken
	chosenID := chosen.ID()
	chosenController := chosen.ControllerID()
	card := chosen.Card
	g.RemoveFromBattlefield(chosen)
	if !isToken {
		owner := g.GetPlayer(card.Owner())
		if owner != nil {
			owner.AddToHand(card)
		}
	}
	g.FireEvent(GameEvent{
		Type:     EvtZoneChange,
		SourceID: chosenID,
		PlayerID: chosenController,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneHand,
	})
	return nil
}

func (c *returnToHandCost) Text() string {
	if c.text != "" {
		return c.text
	}
	return "Return a permanent you control to its owner's hand"
}

type returnSourceToHandCost struct{}

// ReturnSourceToHandCost creates a cost that returns the source permanent to its owner's hand.
func ReturnSourceToHandCost() Cost { return &returnSourceToHandCost{} }

func (*returnSourceToHandCost) CanPay(sourceID, _ uuid.UUID, g *Game) bool {
	return g.FindPermanent(sourceID) != nil
}

func (*returnSourceToHandCost) Pay(sourceID, _ uuid.UUID, g *Game) error {
	perm := g.FindPermanent(sourceID)
	if perm == nil {
		return ErrSourceNotFound
	}
	isToken := perm.IsToken
	permID := perm.ID()
	controller := perm.ControllerID()
	card := perm.Card
	g.RemoveFromBattlefield(perm)
	if !isToken {
		if owner := g.GetPlayer(card.Owner()); owner != nil {
			owner.AddToHand(card)
		}
	}
	g.FireEvent(GameEvent{
		Type:     EvtZoneChange,
		SourceID: permID,
		PlayerID: controller,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneHand,
	})
	return nil
}

func (*returnSourceToHandCost) Text() string { return "Return ~ to its owner's hand" }

// exileSourceCost requires exiling the source permanent.
type exileSourceCost struct{}

// ExileSourceCost creates a cost that requires exiling the source permanent.
func ExileSourceCost() Cost { return &exileSourceCost{} }

func (c *exileSourceCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	return g.FindPermanent(sourceID) != nil
}

func (c *exileSourceCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.FindPermanent(sourceID)
	if p == nil {
		return ErrSourceNotFound
	}
	g.ExilePermanent(p)
	return nil
}

func (c *exileSourceCost) Text() string { return "Exile ~" }

type exileTopMatchingGraveyardCost struct {
	filter ObjectFilter
	text   string
}

// ExileTopMatchingCardFromGraveyardCost exiles the top matching card from the
// controller's graveyard (the most recently added matching card).
func ExileTopMatchingCardFromGraveyardCost(filter ObjectFilter, text string) Cost {
	return &exileTopMatchingGraveyardCost{filter: filter, text: text}
}

func (c *exileTopMatchingGraveyardCost) findTop(sourceID, controller uuid.UUID, g *Game) *Card {
	p := g.GetPlayer(controller)
	if p == nil {
		return nil
	}
	ability := AbilityContext{SourceID: sourceID, Controller: controller}
	gy := p.Graveyard()
	for _, g0 := range slices.Backward(gy) {
		if c.filter.IsZero() || c.filter.Match(g0, g, ability) {
			return g0
		}
	}
	return nil
}

func (c *exileTopMatchingGraveyardCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	return c.findTop(sourceID, controller, g) != nil
}

func (c *exileTopMatchingGraveyardCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	card := c.findTop(sourceID, controller, g)
	if card == nil {
		return fmt.Errorf("no matching card in graveyard to exile")
	}
	removed, ok := g.MoveFromGraveyard(controller, card.ID(), ZoneExile)
	if !ok {
		return fmt.Errorf("failed to remove card from graveyard")
	}
	g.ExileCard(removed, sourceID)
	return nil
}

func (c *exileTopMatchingGraveyardCost) Text() string { return c.text }

type zeroCost struct{ text string }

func (*zeroCost) CanPay(_, _ uuid.UUID, _ *Game) bool { return true }
func (*zeroCost) Pay(_, _ uuid.UUID, _ *Game) error   { return nil }
func (c *zeroCost) Text() string                      { return c.text }

type payXLifeCost struct{}

// PayXLifeCost creates a contextual cost that pays X life based on the announced X value.
func PayXLifeCost() Cost { return &payXLifeCost{} }

func (*payXLifeCost) CanPay(_, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	return p != nil && p.Life() >= max(0, g.resolution.X())
}
func (*payXLifeCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	x := max(0, g.resolution.X())
	if x == 0 {
		return nil
	}
	return LifePayCost(x).Pay(sourceID, controller, g)
}
func (*payXLifeCost) Text() string { return "Pay X life" }
func (*payXLifeCost) resolveActionCost(ctx actionCostContext) Cost {
	if ctx.XValue <= 0 {
		return &zeroCost{text: "Pay 0 life"}
	}
	return LifePayCost(ctx.XValue)
}

type discardXCardsCost struct{}

// DiscardXCardsCost creates a contextual cost that discards X cards based on the announced X value.
func DiscardXCardsCost() Cost { return &discardXCardsCost{} }

func (*discardXCardsCost) CanPay(_, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	return p != nil && len(p.Hand()) >= max(0, g.resolution.X())
}
func (*discardXCardsCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	x := max(0, g.resolution.X())
	if x == 0 {
		return nil
	}
	return DiscardCost(x).Pay(sourceID, controller, g)
}
func (*discardXCardsCost) Text() string { return "Discard X cards" }
func (*discardXCardsCost) resolveActionCost(ctx actionCostContext) Cost {
	if ctx.XValue <= 0 {
		return &zeroCost{text: "Discard 0 cards"}
	}
	return DiscardCost(ctx.XValue)
}

// xManaCost requires paying X generic mana, where X is set by the game/harness.
type xManaCost struct{}

// XManaCost creates a cost that requires paying X generic mana.
// The X value must be set on g.currentX before activation.
func XManaCost() Cost { return &xManaCost{} }

func (c *xManaCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	return true // X can always be 0
}

func (c *xManaCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	x := g.resolution.X()
	if x <= 0 {
		return nil
	}
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	mc := ManaCost{Generic: x}
	if !p.ManaPool().CanPay(mc, nil) {
		return fmt.Errorf("cannot pay {%d}", x)
	}
	return p.ManaPool().Pay(mc, nil)
}

func (c *xManaCost) Text() string { return "{X}" }

// discardRandomCost requires discarding n cards at random from hand.
type discardRandomCost struct {
	amount int
}

// DiscardRandomCost creates a cost that requires the controller to discard n cards at random.
func DiscardRandomCost(n int) Cost {
	return &discardRandomCost{amount: n}
}

func (c *discardRandomCost) CanPay(sourceID, controller uuid.UUID, g *Game) bool {
	p := g.GetPlayer(controller)
	return p != nil && len(p.Hand()) >= c.amount
}

func (c *discardRandomCost) Pay(sourceID, controller uuid.UUID, g *Game) error {
	p := g.GetPlayer(controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	hand := p.Hand()
	if len(hand) < c.amount {
		return fmt.Errorf("not enough cards in hand to discard")
	}
	for i := 0; i < c.amount; i++ {
		hand = p.Hand()
		if len(hand) == 0 {
			break
		}
		idx := g.RandIntn(len(hand))
		card := hand[idx]
		g.PlayerDiscard(p, card.ID())
	}
	return nil
}

func (c *discardRandomCost) Text() string {
	if c.amount == 1 {
		return "Discard a card at random"
	}
	return fmt.Sprintf("Discard %d cards at random", c.amount)
}
