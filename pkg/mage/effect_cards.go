package mage

import (
	"fmt"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// drawCardsTargetEffect draws cards for a player. By default the player is read
// from ctx.legacyTargets()[0] (with controller as fallback). Use Targeting to override
// with a PlayerSelector.
type drawCardsTargetEffect struct {
	props  EffectProperties
	amount ValueSource
	sel    PlayerSelector
}

// DrawCards creates an effect that draws cards for a target player (or controller
// as fallback). Chain .Targeting(sel) to pick the player(s) via a PlayerSelector.
func DrawCards(amount ValueSource) *drawCardsTargetEffect {
	drawCount := 0
	if fv, ok := amount.(fixedValue); ok {
		drawCount = fv.n
	}
	return &drawCardsTargetEffect{
		props:  EffectProperties{Outcome: OutcomeBenefit, DrawCount: drawCount},
		amount: amount,
	}
}

// Targeting overrides the default target (ctx.legacyTargets()[0]) with a PlayerSelector.
func (e *drawCardsTargetEffect) Targeting(sel PlayerSelector) *drawCardsTargetEffect {
	e.sel = sel
	return e
}

func (e *drawCardsTargetEffect) Text() string {
	if _, ok := e.amount.(xValue); ok {
		return "target player draws X cards"
	}
	return fmt.Sprintf("target player draws %s card(s)", e.amount.Text())
}
func (e *drawCardsTargetEffect) Properties() EffectProperties { return e.props }

// DrawCardsActivePlayer draws cards for the active player.
func DrawCardsActivePlayer(amount ValueSource) Effect {
	return DrawForPlayers(SelectActivePlayer(), amount)
}

// discardCardsEffect forces a player to discard cards. By default the player
// is read from ctx.legacyTargets()[0] (the spell's chosen target). Use Targeting to
// override with a PlayerSelector — for example, SelectEachOpponent() for
// "defending player discards" triggers.
type discardCardsEffect struct {
	random bool
	all    bool
	amount ValueSource
	sel    PlayerSelector
}

// DiscardCards creates an effect that forces a player to discard cards.
// Without Targeting, it acts on ctx.legacyTargets()[0]; chain .Targeting(sel) to pick
// the player(s) via a PlayerSelector instead.
func DiscardCards(amount ValueSource) *discardCardsEffect {
	return &discardCardsEffect{amount: amount}
}

// DiscardHand discards every card in the selected players' hands.
// It defaults to the effect controller.
func DiscardHand() *discardCardsEffect {
	return &discardCardsEffect{sel: SelectController(), all: true}
}

// Targeting overrides the default target (ctx.legacyTargets()[0]) with a PlayerSelector.
func (e *discardCardsEffect) Targeting(sel PlayerSelector) *discardCardsEffect {
	e.sel = sel
	return e
}

func (e *discardCardsEffect) Text() string {
	if e.all {
		return "discard your hand"
	}
	who := "target player"
	if e.sel != nil {
		who = e.sel.Text()
	}
	text := fmt.Sprintf("%s discards %s card(s)", who, e.amount.Text())
	if _, ok := e.amount.(xValue); ok {
		text = who + " discards X cards"
	}
	if e.random {
		text += " at random"
	}
	return text
}
func (e *discardCardsEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// DiscardRandom makes selected players discard at random.
func DiscardRandom(amount int) *discardCardsEffect {
	effect := DiscardCards(Fixed(amount))
	effect.random = true
	return effect
}

// returnFromGraveyardEffect returns a target creature from graveyard to battlefield.
type returnFromGraveyardEffect struct{}

type returnFromAnyGraveyardEffect struct{}

// ReturnFromGraveyardToBattlefield creates an effect that returns a target creature card
// from the controller's graveyard directly to the battlefield (e.g. Animate Dead, Resurrection).
func ReturnFromGraveyardToBattlefield() Effect {
	return &returnFromGraveyardEffect{}
}

// ReturnTargetFromAnyGraveyardToBattlefield returns the targeted card from
// either graveyard under the resolving effect controller's control.
func ReturnTargetFromAnyGraveyardToBattlefield() Effect {
	return &returnFromAnyGraveyardEffect{}
}

// exileTargetCardFromGraveyardEffect exiles target card from any graveyard.
type exileTargetCardFromGraveyardEffect struct{}

// ExileTargetCardFromGraveyard exiles target card from a graveyard.
func ExileTargetCardFromGraveyard() Effect {
	return &exileTargetCardFromGraveyardEffect{}
}

// ExileTargetCardFromGraveyardStep returns the Effect for use in pipelines.
func ExileTargetCardFromGraveyardStep() Effect {
	return &exileTargetCardFromGraveyardEffect{}
}

func (e *exileTargetCardFromGraveyardEffect) Text() string {
	return "exile target card from a graveyard"
}

func (e *exileTargetCardFromGraveyardEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

func (e *returnFromGraveyardEffect) Text() string {
	return "return target creature card from your graveyard to the battlefield"
}
func (e *returnFromGraveyardEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

func (e *returnFromAnyGraveyardEffect) Text() string {
	return "return target creature card from a graveyard to the battlefield under your control"
}
func (e *returnFromAnyGraveyardEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// returnSourceFromGraveyardToBattlefieldEffect returns the source card from its
// owner's graveyard directly to the battlefield. Used by graveyard-functional
// triggered abilities like Nether Shadow's "put it onto the battlefield".
type returnSourceFromGraveyardToBattlefieldEffect struct{}

// ReturnSourceFromGraveyardToBattlefield creates an effect that moves the
// source card from its controller's graveyard to the battlefield. If the
// source is no longer in the graveyard at resolution, the effect fizzles.
func ReturnSourceFromGraveyardToBattlefield() Effect {
	return &returnSourceFromGraveyardToBattlefieldEffect{}
}

func (e *returnSourceFromGraveyardToBattlefieldEffect) Text() string {
	return "return ~ from your graveyard to the battlefield"
}
func (e *returnSourceFromGraveyardToBattlefieldEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// returnSourceToHandEffect returns the source card from graveyard to hand.
type returnSourceToHandEffect struct{}

// ReturnSourceToHand creates an effect that returns the source card from the graveyard
// to its owner's hand (e.g. Rancor's triggered ability).
func ReturnSourceToHand() Effect {
	return &returnSourceToHandEffect{}
}

type putGraveyardCardToBattlefieldEffect struct {
	selector     ObjectSelector
	entersTapped bool
}

// PutGraveyardCardToBattlefield moves selected graveyard cards to the battlefield
// under the effect controller's control.
func PutGraveyardCardToBattlefield(selector ObjectSelector, entersTapped bool) Effect {
	return &putGraveyardCardToBattlefieldEffect{selector: selector, entersTapped: entersTapped}
}

func (e *putGraveyardCardToBattlefieldEffect) Text() string {
	return "put card from graveyard onto the battlefield"
}
func (e *putGraveyardCardToBattlefieldEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *putGraveyardCardToBattlefieldEffect) Apply(ctx *EffectContext) error {
	for _, id := range e.selector.Select(ctx) {
		for _, p := range ctx.Game.AllPlayers() {
			if card, ok := ctx.Game.MoveFromGraveyard(p.PlayerID(), id, ZoneBattlefield); ok {
				ctx.Game.putOnBattlefield(card, ctx.Controller, nil, uuid.Nil(), false, battlefieldEntryOptions{
					tapped: e.entersTapped,
					from:   ZoneGraveyard,
				})
				break
			}
		}
	}
	return nil
}

type putGraveyardCardOnTopOfLibraryEffect struct {
	selector ObjectSelector
}

// PutGraveyardCardOnTopOfLibrary moves selected graveyard cards to the top of
// their owners' libraries.
func PutGraveyardCardOnTopOfLibrary(selector ObjectSelector) Effect {
	return &putGraveyardCardOnTopOfLibraryEffect{selector: selector}
}

func (e *putGraveyardCardOnTopOfLibraryEffect) Text() string {
	return "put card from graveyard on top of its owner's library"
}
func (e *putGraveyardCardOnTopOfLibraryEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *putGraveyardCardOnTopOfLibraryEffect) Apply(ctx *EffectContext) error {
	for _, id := range e.selector.Select(ctx) {
		for _, p := range ctx.Game.AllPlayers() {
			if card, ok := ctx.Game.MoveFromGraveyard(p.PlayerID(), id, ZoneLibrary); ok {
				owner := ctx.Game.GetPlayer(card.Owner())
				if owner == nil {
					owner = p
				}
				owner.SetLibrary(append([]*Card{card}, owner.Library()...))
				break
			}
		}
	}
	return nil
}

type returnMatchingToHandEffect struct {
	player PlayerSelector
	filter ObjectFilter
}

// ReturnMatchingToHandEffect makes each selected player return a matching
// permanent they control to its owner's hand.
func ReturnMatchingToHandEffect(player PlayerSelector, filter ObjectFilter) Effect {
	return &returnMatchingToHandEffect{player: player, filter: filter}
}

func (e *returnMatchingToHandEffect) Text() string {
	return "return a " + e.filter.Text() + " you control to its owner's hand"
}
func (e *returnMatchingToHandEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}
func (e *returnMatchingToHandEffect) Apply(ctx *EffectContext) error {
	ability := ctx.abilityContext()
	for _, pid := range e.player.Select(ctx) {
		p := ctx.Game.GetPlayer(pid)
		if p == nil {
			continue
		}
		var candidates []*Permanent
		for _, perm := range ctx.Game.AllBattlefield() {
			if !perm.PhasedOut && perm.ControllerID() == pid && e.filter.Match(perm, ctx.Game, ability) {
				candidates = append(candidates, perm)
			}
		}
		if len(candidates) == 0 {
			continue
		}
		chosen := p.ChoosePermanent(candidates, e.Text(), ctx.Game)
		if chosen == nil {
			chosen = candidates[0]
		}
		isToken := chosen.IsToken
		chosenID := chosen.ID()
		chosenController := chosen.ControllerID()
		card := chosen.Card
		ctx.Game.RemoveFromBattlefield(chosen)
		if !isToken {
			if owner := ctx.Game.GetPlayer(card.Owner()); owner != nil {
				owner.AddToHand(card)
			}
		}
		ctx.Game.FireEvent(GameEvent{
			Type:     EvtZoneChange,
			SourceID: chosenID,
			PlayerID: chosenController,
			FromZone: ZoneBattlefield,
			ToZone:   ZoneHand,
		})
	}
	return nil
}

func (e *returnSourceToHandEffect) Text() string {
	return "return this card to its owner's hand"
}
func (e *returnSourceToHandEffect) Properties() EffectProperties { return EffectProperties{} }

// exileSourceFromGraveyardEffect exiles the source card from the graveyard.
type exileSourceFromGraveyardEffect struct{}

// ExileSourceFromGraveyard creates an effect that exiles the source from the graveyard
// (e.g. Cyclopean Mummy's death trigger).
func ExileSourceFromGraveyard() Effect {
	return &exileSourceFromGraveyardEffect{}
}

func (e *exileSourceFromGraveyardEffect) Text() string                 { return "exile this card from graveyard" }
func (e *exileSourceFromGraveyardEffect) Properties() EffectProperties { return EffectProperties{} }

// millTargetPlayerEffect mills N cards from a player's library. By default the
// player is read from ctx.legacyTargets()[0]. Use Targeting to override with a
// PlayerSelector.
type millTargetPlayerEffect struct {
	amount ValueSource
	sel    PlayerSelector
}

// MillTargetPlayer creates an effect that mills N cards from target player's library.
// Chain .Targeting(sel) to pick the player(s) via a PlayerSelector.
func MillTargetPlayer(amount ValueSource) *millTargetPlayerEffect {
	return &millTargetPlayerEffect{amount: amount}
}

// Targeting overrides the default target (ctx.legacyTargets()[0]) with a PlayerSelector.
func (e *millTargetPlayerEffect) Targeting(sel PlayerSelector) *millTargetPlayerEffect {
	e.sel = sel
	return e
}

func (e *millTargetPlayerEffect) Text() string {
	return "target player mills cards"
}
func (e *millTargetPlayerEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// scryEffect implements Scry N (CR 701.18) for the controller of the effect.
type scryEffect struct {
	amount ValueSource
}

// Scry creates an effect that scries N for the controller (CR 701.18):
// "Look at the top N cards of your library, then put any number of them on the
// bottom of your library and the rest on top in any order."
func Scry(amount ValueSource) Effect {
	return &scryEffect{amount: amount}
}

func (e *scryEffect) Text() string {
	if _, ok := e.amount.(xValue); ok {
		return "scry X"
	}
	return fmt.Sprintf("scry %s", e.amount.Text())
}
func (e *scryEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// surveilEffect implements Surveil N (CR 701.42) for the controller of the
// effect: look at the top N cards of your library, then put any number of
// them into your graveyard and the rest on top of your library in any order.
type surveilEffect struct {
	amount ValueSource
}

// Surveil creates an effect that surveils N for the controller (CR 701.42).
func Surveil(amount ValueSource) Effect {
	return &surveilEffect{amount: amount}
}

func (e *surveilEffect) Text() string {
	if _, ok := e.amount.(xValue); ok {
		return "surveil X"
	}
	return fmt.Sprintf("surveil %s", e.amount.Text())
}
func (e *surveilEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// ReturnToHandTarget creates an effect that bounces a target permanent to its owner's hand.
func ReturnToHandTarget() Effect {
	return MoveObjects(legacyFirstReference{}, ZoneHand)
}

// returnFromGraveyardToHandTargetEffect returns a target card from graveyard to hand.
type returnFromGraveyardToHandTargetEffect struct{}

// ReturnFromGraveyardToHandTarget creates an effect that returns a target card
// from the controller's graveyard to their hand (e.g. Raise Dead, Regrowth).
func ReturnFromGraveyardToHandTarget() Effect {
	return &returnFromGraveyardToHandTargetEffect{}
}

func (e *returnFromGraveyardToHandTargetEffect) Text() string {
	return "return target card from your graveyard to your hand"
}
func (e *returnFromGraveyardToHandTargetEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// searchLibraryEffect lets the controller search their library and put a card in hand.
type searchLibraryEffect struct{}

// SearchLibraryToHand creates an effect that lets the controller search their library for a card
// and put it into their hand (e.g. Demonic Tutor).
func SearchLibraryToHand() Effect {
	return &searchLibraryEffect{}
}

func (e *searchLibraryEffect) Text() string {
	return "search your library for a card and put it into your hand"
}
func (e *searchLibraryEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// searchLibraryToTopEffect lets the controller search their library and put a card on top.
type searchLibraryToTopEffect struct{}

// SearchLibraryToTop creates an effect that lets the controller search their library for a card
// and put it on top of their library (e.g. Worldly Tutor, Vampiric Tutor).
func SearchLibraryToTop() Effect {
	return &searchLibraryToTopEffect{}
}

func (e *searchLibraryToTopEffect) Text() string {
	return "search your library for a card and put it on top"
}
func (e *searchLibraryToTopEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// shuffleHandAndGraveyardIntoLibraryAndDrawEffect shuffles each player's hand
// and graveyard into their library, then each player draws N cards.
type shuffleHandAndGraveyardIntoLibraryAndDrawEffect struct {
	drawCount int
}

// ShuffleHandAndGraveyardIntoLibraryAndDraw creates an effect where each player shuffles their
// hand and graveyard into their library, then draws n cards (e.g. Timetwister).
func ShuffleHandAndGraveyardIntoLibraryAndDraw(n int) Effect {
	return &shuffleHandAndGraveyardIntoLibraryAndDrawEffect{drawCount: n}
}

func (e *shuffleHandAndGraveyardIntoLibraryAndDrawEffect) Text() string {
	return fmt.Sprintf("Each player shuffles their hand and graveyard into their library, then draws %d cards", e.drawCount)
}
func (e *shuffleHandAndGraveyardIntoLibraryAndDrawEffect) Properties() EffectProperties {
	return EffectProperties{}
}

// shuffleLibraryEffect shuffles the controller's library.
type shuffleLibraryEffect struct{}

// ShuffleLibrary creates an effect that shuffles the controller's library.
func ShuffleLibrary() Effect {
	return &shuffleLibraryEffect{}
}

func (e *shuffleLibraryEffect) Text() string                 { return "shuffle your library" }
func (e *shuffleLibraryEffect) Properties() EffectProperties { return EffectProperties{} }

// putFromHandOntoBattlefieldEffect lets the controller put a card from hand onto the battlefield.
type putFromHandOntoBattlefieldEffect struct {
	filter ObjectFilter
}

// PutFromHandOntoBattlefield creates an effect that lets the controller put a card from hand
// onto the battlefield (e.g. Elvish Piper, Show and Tell). Pass a zero ObjectFilter to allow any card.
func PutFromHandOntoBattlefield(filter ObjectFilter) Effect {
	return &putFromHandOntoBattlefieldEffect{filter: filter}
}

func (e *putFromHandOntoBattlefieldEffect) Text() string {
	return "put a card from your hand onto the battlefield"
}
func (e *putFromHandOntoBattlefieldEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// searchLibraryToBattlefieldEffect searches library and puts a matching card onto the battlefield.
type searchLibraryToBattlefieldEffect struct {
	filter ObjectFilter
}

// SearchLibraryToBattlefield creates an effect that searches the controller's
// library for a card matching the filter, puts it onto the battlefield, then
// shuffles (e.g. Untamed Wilds, Rampant Growth).
func SearchLibraryToBattlefield(filter ObjectFilter) Effect {
	return &searchLibraryToBattlefieldEffect{filter: filter}
}

// SearchLibraryOptions configures a library search effect.
type SearchLibraryOptions struct {
	Filter           ObjectFilter
	Count            int
	Destination      Zone
	EntersTapped     bool
	ShuffleBeforePut bool
}

type searchLibraryConfiguredEffect struct {
	opts SearchLibraryOptions
}

// SearchLibrary creates an effect that searches the controller's library, moves
// up to Count matching cards to Destination, and shuffles the library.
func SearchLibrary(opts SearchLibraryOptions) Effect {
	if opts.Count <= 0 {
		opts.Count = 1
	}
	return &searchLibraryConfiguredEffect{opts: opts}
}

func (e *searchLibraryConfiguredEffect) Text() string {
	return "search your library"
}
func (e *searchLibraryConfiguredEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *searchLibraryConfiguredEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	ability := AbilityContext{SourceID: ctx.SourceID, Controller: ctx.Controller}
	var found []*Card
	for range e.opts.Count {
		var candidates []*Card
		for _, card := range p.Library() {
			if e.opts.Filter.IsZero() || e.opts.Filter.Match(card, ctx.Game, ability) {
				candidates = append(candidates, card)
			}
		}
		if len(candidates) == 0 {
			break
		}
		chosen := p.ChooseCardFromLibrary(candidates, "search your library", ctx.Game)
		if chosen == nil {
			break
		}
		card, ok := p.RemoveFromLibrary(chosen.ID())
		if !ok {
			break
		}
		found = append(found, card)
	}
	if e.opts.ShuffleBeforePut {
		p.ShuffleLibrary()
		for _, f := range slices.Backward(found) {
			p.SetLibrary(append([]*Card{f}, p.Library()...))
		}
		return nil
	}
	for _, card := range found {
		switch e.opts.Destination {
		case ZoneHand:
			p.AddToHand(card)
		case ZoneGraveyard:
			p.AddToGraveyard(card)
		case ZoneBattlefield:
			ctx.Game.putOnBattlefield(card, ctx.Controller, nil, uuid.Nil(), false, battlefieldEntryOptions{
				tapped: e.opts.EntersTapped,
				from:   ZoneLibrary,
			})
		case ZoneLibrary:
			p.SetLibrary(append([]*Card{card}, p.Library()...))
		}
	}
	p.ShuffleLibrary()
	return nil
}

func (e *searchLibraryToBattlefieldEffect) Text() string {
	return "search your library for a card, put it onto the battlefield, then shuffle"
}
func (e *searchLibraryToBattlefieldEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// chooseColorEffect lets the controller choose a color and stores it on the source permanent.
type chooseColorEffect struct {
	reason string
}

// ChooseColor creates an effect that asks the controller to choose a color,
// storing the result on the source permanent's ChosenColor field.
func ChooseColor(reason string) Effect {
	return &chooseColorEffect{reason: reason}
}

func (e *chooseColorEffect) Text() string                 { return "choose a color" }
func (e *chooseColorEffect) Properties() EffectProperties { return EffectProperties{} }

// --- Executor functions ---

func (e *drawCardsTargetEffect) Apply(ctx *EffectContext) error {
	amount := e.amount.Resolve(ctx)

	var players []Player
	if e.sel != nil {
		for _, pid := range e.sel.Select(ctx) {
			if p := ctx.Game.GetPlayer(pid); p != nil {
				players = append(players, p)
			}
		}
	} else {
		// Default: targets[0] if it resolves to a player; otherwise controller.
		// Triggers often pass a permanent/spell ID in Targets, so we fall back.
		var p Player
		if len(ctx.legacyTargets()) > 0 {
			p = ctx.Game.GetPlayer(ctx.legacyTargets()[0])
		}
		if p == nil {
			p = ctx.Game.GetPlayer(ctx.Controller)
		}
		if p == nil {
			return ErrPlayerNotFound
		}
		players = []Player{p}
	}

	for _, p := range players {
		for range amount {
			ctx.Game.PlayerDrawCard(p)
		}
	}
	return nil
}

func (e *discardCardsEffect) Apply(ctx *EffectContext) error {
	var playerIDs []uuid.UUID
	switch {
	case e.sel != nil:
		playerIDs = e.sel.Select(ctx)
	case len(ctx.legacyTargets()) > 0:
		playerIDs = []uuid.UUID{ctx.legacyTargets()[0]}
	default:
		if opp := ctx.Game.GetOpponent(ctx.Controller); opp != nil {
			playerIDs = []uuid.UUID{opp.PlayerID()}
		}
	}

	if e.all {
		for _, pid := range playerIDs {
			p := ctx.Game.GetPlayer(pid)
			if p == nil {
				continue
			}
			for _, card := range slices.Clone(p.Hand()) {
				ctx.Game.PlayerDiscardByEffect(p, card.ID(), ctx.SourceID)
			}
		}
		return nil
	}

	amount := e.amount.Resolve(ctx)
	for _, pid := range playerIDs {
		p := ctx.Game.GetPlayer(pid)
		if p == nil {
			continue
		}
		if e.random {
			ctx.Game.DiscardAtRandom(p, amount, ctx.SourceID)
			continue
		}
		chosen := p.ChooseCardsFromHand(amount, "discard", ctx.Game)
		for _, card := range chosen {
			ctx.Game.PlayerDiscardByEffect(p, card.ID(), ctx.SourceID)
		}
	}
	return nil
}

func (*returnFromGraveyardEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for reanimate")
	}
	card, ok := ctx.Game.MoveFromGraveyard(ctx.Controller, ctx.legacyTargets()[0], ZoneBattlefield)
	if !ok {
		return nil // target gone
	}
	ctx.Game.PutOnBattlefield(card, ctx.Controller)
	return nil
}

func (*returnFromAnyGraveyardEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for reanimate")
	}
	card, _, ok := ctx.Game.MoveFromAnyGraveyard(ctx.legacyTargets()[0], ZoneBattlefield)
	if !ok {
		return nil
	}
	ctx.Game.PutOnBattlefield(card, ctx.Controller)
	return nil
}

func (*exileTargetCardFromGraveyardEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	card, _, ok := ctx.Game.MoveFromAnyGraveyard(ctx.legacyTargets()[0], ZoneExile)
	if ok {
		ctx.Game.ExileCard(card, ctx.SourceID)
	}
	return nil
}

func (e *millTargetPlayerEffect) Apply(ctx *EffectContext) error {
	player := e.sel
	if player == nil {
		player = SelectTargetPlayer()
	}
	return MoveObjects(libraryTopReference{player: player, amount: e.amount, mill: true}, ZoneGraveyard).Apply(ctx)
}

func (*exileSourceFromGraveyardEffect) Apply(ctx *EffectContext) error {
	card, ok := ctx.Game.MoveFromGraveyard(ctx.Controller, ctx.SourceID, ZoneExile)
	if ok && card != nil {
		ctx.Game.ExileCard(card, ctx.SourceID)
	}
	return nil
}

func (*returnSourceFromGraveyardToBattlefieldEffect) Apply(ctx *EffectContext) error {
	// Search every graveyard for the source card; the trigger controller is
	// usually the owner, but the card may have moved zones since the trigger
	// was queued.
	for _, p := range ctx.Game.AllPlayers() {
		if card, ok := ctx.Game.MoveFromGraveyard(p.PlayerID(), ctx.SourceID, ZoneBattlefield); ok {
			ctx.Game.PutOnBattlefield(card, p.PlayerID())
			return nil
		}
	}
	return nil
}

func (*returnSourceToHandEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	card, ok := ctx.Game.MoveFromGraveyard(ctx.Controller, ctx.SourceID, ZoneHand)
	if !ok {
		return nil // not in graveyard
	}
	p.AddToHand(card)
	return nil
}

func (*returnFromGraveyardToHandTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for raise dead")
	}
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	cards := ctx.Game.MoveCardsFromGraveyard(ctx.Controller, ctx.legacyTargets(), ZoneHand)
	for _, card := range cards {
		p.AddToHand(card)
	}
	return nil
}

func (*searchLibraryEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	lib := p.Library()
	if len(lib) == 0 {
		return nil
	}
	card := p.ChooseCardFromLibrary(lib, "search", ctx.Game)
	if card == nil {
		return nil
	}
	card, ok := p.RemoveFromLibrary(card.ID())
	if !ok {
		p.ShuffleLibrary()
		return nil
	}
	p.ShuffleLibrary()
	p.AddToHand(card)
	return nil
}

func (*searchLibraryToTopEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	lib := p.Library()
	if len(lib) == 0 {
		return nil
	}
	card := p.ChooseCardFromLibrary(lib, "search to top", ctx.Game)
	if card == nil {
		return nil
	}
	card, ok := p.RemoveFromLibrary(card.ID())
	if !ok {
		return nil
	}
	p.SetLibrary(append([]*Card{card}, p.Library()...))
	return nil
}

func (e *shuffleHandAndGraveyardIntoLibraryAndDrawEffect) Apply(ctx *EffectContext) error {
	for _, p := range ctx.Game.AllPlayers() {
		// Move hand into library (copy slice since RemoveFromHand modifies it)
		hand := append([]*Card(nil), p.Hand()...)
		for _, c := range hand {
			p.RemoveFromHand(c.ID())
			p.AddToLibrary(c)
		}
		// Move graveyard into library
		for _, c := range p.Graveyard() {
			p.AddToLibrary(c)
		}
		p.ClearGraveyard()
		p.ShuffleLibrary()
		// Draw N cards
		for i := 0; i < e.drawCount; i++ {
			ctx.Game.PlayerDrawCard(p)
		}
	}
	return nil
}

func (*shuffleLibraryEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	p.ShuffleLibrary()
	return nil
}

func (e *putFromHandOntoBattlefieldEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	abilityCtx := AbilityContext{SourceID: ctx.SourceID, Controller: ctx.Controller}
	hand := p.Hand()
	var candidates []*Card
	for _, c := range hand {
		if e.filter.Match(c, ctx.Game, abilityCtx) {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	chosen := p.ChooseCardFromLibrary(candidates, "put onto battlefield", ctx.Game)
	if chosen == nil {
		return nil
	}
	if _, ok := p.RemoveFromHand(chosen.ID()); ok {
		ctx.Game.PutOnBattlefield(chosen, ctx.Controller)
	}
	return nil
}

func (e *searchLibraryToBattlefieldEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	abilityCtx := AbilityContext{SourceID: ctx.SourceID, Controller: ctx.Controller}
	lib := p.Library()
	var candidates []*Card
	for _, c := range lib {
		if e.filter.Match(c, ctx.Game, abilityCtx) {
			candidates = append(candidates, c)
		}
	}
	if len(candidates) == 0 {
		p.ShuffleLibrary()
		return nil
	}
	card := p.ChooseCardFromLibrary(candidates, "search to battlefield", ctx.Game)
	if card == nil {
		p.ShuffleLibrary()
		return nil
	}
	card, ok := p.RemoveFromLibrary(card.ID())
	if !ok {
		p.ShuffleLibrary()
		return nil
	}
	p.ShuffleLibrary()
	ctx.Game.PutOnBattlefield(card, ctx.Controller)
	return nil
}

func (e *scryEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	n := e.amount.Resolve(ctx)
	if n <= 0 {
		return nil
	}
	ctx.Game.PerformScry(p, n)
	return nil
}

func (e *surveilEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	n := e.amount.Resolve(ctx)
	if n <= 0 {
		return nil
	}
	ctx.Game.PerformSurveil(p, n)
	return nil
}

func (e *chooseColorEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	perm := ctx.Game.FindPermanent(ctx.SourceID)
	if perm == nil {
		return nil
	}
	perm.ChosenColor = p.ChooseManaColor(e.reason)
	return nil
}
