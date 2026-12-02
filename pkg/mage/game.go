package mage

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Sentinel errors for common failure conditions.
var (
	ErrPlayerNotFound    = errors.New("player not found")
	ErrSourceNotFound    = errors.New("source not found on battlefield")
	ErrPermanentNotFound = errors.New("permanent not found")
	ErrCardNotInHand     = errors.New("card not found in hand")
	ErrSourceTapped      = errors.New("source is already tapped")
	ErrNoCreature        = errors.New("no creature to sacrifice")
	ErrSorcerySpeed      = errors.New("can only activate at sorcery speed")
	ErrAnteDisabled      = errors.New("ante is not enabled for this game")
	ErrAnteSettled       = errors.New("ante result has already been settled")
)

// ExiledCard records a card in exile and the reason for the exile.
//
// FaceDown: When true, the card is in exile face down (CR 707, 406.3).
// The engine hides the card characteristics from unauthorized players.
// Cards such as Gonti, Lord of Luxury use this field to hide cards from opponents.
//
// RevealedTo: Contains the IDs of players permitted to inspect the card (CR 408).
// This list usually includes the exiling player and the card owner.
// Other players see only that a face-down card is in exile.
// Unauthorized players cannot inspect card characteristics.
type ExiledCard struct {
	Card       *Card
	ExiledBy   uuid.UUID // ID of the permanent/spell that caused the exile
	FaceDown   bool
	RevealedTo []uuid.UUID
}

// VisibleTo reports whether the given player may inspect this exiled card's
// identity. Face-up exiled cards are visible to everyone; face-down exiled
// cards are visible only to players in RevealedTo.
func (ec *ExiledCard) VisibleTo(playerID uuid.UUID) bool {
	if !ec.FaceDown {
		return true
	}
	return slices.Contains(ec.RevealedTo, playerID)
}

// Game is the central game state and engine.
type Game struct {
	abilityActivations      map[abilityActivationKey]int
	abilityZoneIncarnations map[uuid.UUID]uuid.UUID
	players                 []Player
	anteEnabled             bool
	originalOwners          map[uuid.UUID]uuid.UUID
	anteResult              []OwnershipChange
	anteSettled             bool
	zones                   ZoneSystem
	stack                   *Stack
	combat                  *Combat
	effects                 *EffectManager
	layer2Controllers       map[uuid.UUID]uuid.UUID
	mana                    ManaSystem

	// TurnSystem owns turn, step, active player, extra turns, scheduling, and untap skips.
	turns TurnSystem

	// TriggerSystem owns pending, delayed, and state-triggered abilities.
	triggers TriggerSystem

	// ResolutionState owns transient resolution and cost scratch state.
	resolution ResolutionState

	// TrackerSystem owns turn-scoped and duel-scoped observations and counters.
	trackers TrackerSystem

	// DamageSystem owns damage execution, history, aggregation, and reflection.
	damage DamageSystem

	// Mill amount modifiers (CR 614 replacement-style) keyed by source permanent ID.
	// Each entry maps milled-player ID -> proposed amount -> new amount; modifiers
	// stack and are dropped when the source leaves the battlefield (cleared in Apply).
	millModifiers []millModifierEntry

	// Life-gain amount modifiers (CR 614 replacement-style) keyed by source
	// permanent ID. Used by Rhox Faithmender ("If you would gain life, you
	// gain twice that much life instead.") and similar effects.
	lifeGainModifiers []lifeGainModifierEntry

	// RandomSource encapsulates random number and coin flip outcomes
	random RandomSource

	// Priority handler — called when a player receives priority.
	// If nil, the engine drains the stack atomically (legacy behavior).
	onPriority PriorityHandler

	// AfterPriorityAction is called after a non-pass priority action is executed.
	// Used by the interactive layer for logging and display.
	afterPriorityAction   func(g *Game, playerIdx int, action PriorityAction)
	onPriorityActionError func(error)
	planManaPayment       func(uuid.UUID, ManaCost) ([]ManaTap, error)
	afterManaPayment      func(uuid.UUID, []ManaTap)

	// BeforeStackResolve is called before the top of the stack is resolved
	// during a priority round. Used by the interactive layer for logging.
	beforeStackResolve func(g *Game)

	// Control flags
	stopped bool

	// customState is a per-game string-keyed bag for set-specific keyword
	// support to stash auxiliary state (e.g. Paradigm "have I resolved a
	// spell with this name yet?" tracking). Populate via paradigmStateOf
	// and similar accessors in keyword_sos.go. Survives the lifetime of
	// the game; cleared per-game via NewGame.
	customState map[string]any
}

func (g *Game) ActivePlayer() Player {
	return g.players[g.turns.ActivePlayerIndex()]
}

// NewGame creates a new 2-player game.
func NewGame(playerA, playerB Player) *Game {
	return newGame(playerA, playerB, false)
}

func newGame(playerA, playerB Player, anteEnabled bool) *Game {
	g := &Game{
		players:        []Player{playerA, playerB},
		anteEnabled:    anteEnabled,
		originalOwners: make(map[uuid.UUID]uuid.UUID),
		zones:          NewZoneSystem(),
		stack:          NewStack(),
		combat:         NewCombat(),
		effects:        NewEffectManager(),
		resolution:     NewResolutionState(),
		trackers:       NewTrackerSystem(),
		random:         NewRandomSource(),
		triggers:       NewTriggerSystem(),
		mana:           NewManaSystem(),
		damage:         NewDamageSystem(),
		turns:          NewTurnSystem(),
		customState:    make(map[string]any),
	}
	g.attachPlayerRandomSources()
	return g
}

func (g *Game) attachPlayerRandomSources() {
	for _, p := range g.players {
		if attached, ok := p.(interface{ setRandomSource(*RandomSource) }); ok {
			attached.setRandomSource(&g.random)
		}
	}
}

// GetPlayer returns the player with the given ID.
func (g *Game) GetPlayer(id uuid.UUID) Player {
	for _, p := range g.players {
		if p.PlayerID() == id {
			return p
		}
	}
	return nil
}

// GetOpponent returns the other player.
func (g *Game) GetOpponent(id uuid.UUID) Player {
	for _, p := range g.players {
		if p.PlayerID() != id {
			return p
		}
	}
	return nil
}

// ActivePlayerObj returns the currently active player.
func (g *Game) ActivePlayerObj() Player {
	if len(g.players) == 0 {
		return nil
	}
	idx := g.turns.ActivePlayerIndex()
	if idx < 0 || idx >= len(g.players) {
		return nil
	}
	return g.players[idx]
}

// NonActivePlayerObj returns the non-active player.
func (g *Game) NonActivePlayerObj() Player {
	if len(g.players) < 2 {
		return nil
	}
	idx := (g.turns.ActivePlayerIndex() + 1) % len(g.players)
	return g.players[idx]
}

// FindPermanent finds a permanent by ID on the battlefield.
// Phased-out permanents are invisible.
func (g *Game) FindPermanent(id uuid.UUID) *Permanent {
	return g.zones.FindPermanent(id)
}

// PhaseOut phases the permanent with the given ID out of the battlefield, along
// with any Auras and Equipment attached to it (CR 702.26f, "phasing out
// indirectly"). Counters, attachments, and other on-permanent state are
// retained while phased out (CR 702.26d). It returns the IDs that were phased
// out — the permanent followed by its attachments — so the caller can later
// phase exactly that set back in with PhaseIn.
func (g *Game) PhaseOut(id uuid.UUID) []uuid.UUID {
	phased := g.zones.PhaseOut(id)
	if len(g.combat.Groups) > 0 {
		for _, id := range phased {
			g.combat.RemoveFromCombat(id)
		}
	}
	return phased
}

// PhaseIn phases the given permanents back onto the battlefield. IDs that are
// not currently phased out are skipped.
func (g *Game) PhaseIn(ids []uuid.UUID) {
	g.zones.PhaseIn(ids)
}

// FindPermanentIncludingPhased finds a permanent by ID even if phased out.
func (g *Game) FindPermanentIncludingPhased(id uuid.UUID) *Permanent {
	return g.zones.FindPermanentIncludingPhased(id)
}

// MutablePermanent returns a permanent that can be changed.
// Phased-out permanents are not visible.
func (g *Game) MutablePermanent(id uuid.UUID) *Permanent {
	return g.zones.MutablePermanent(id)
}

// mutablePermanentIncludingPhased is the mutable counterpart to
// FindPermanentIncludingPhased.
func (g *Game) mutablePermanentIncludingPhased(id uuid.UUID) *Permanent {
	return g.zones.MutablePermanentIncludingPhased(id)
}

// MutablePermanentIncludingPhased is the exported mutable counterpart to
// FindPermanentIncludingPhased. The returned permanent can be changed.
func (g *Game) MutablePermanentIncludingPhased(id uuid.UUID) *Permanent {
	return g.zones.MutablePermanentIncludingPhased(id)
}

// FindPermanentByName finds a permanent by name on the battlefield (first match).
// Phased-out permanents are invisible.
func (g *Game) FindPermanentByName(name string, controller uuid.UUID) *Permanent {
	return g.zones.FindPermanentByName(name, controller)
}

// AnyBattlefield returns true if any permanent on the battlefield matches f.
// Phased-out permanents are invisible.
func (g *Game) AnyBattlefield(f ObjectFilter, contexts ...AbilityContext) bool {
	return g.zones.AnyBattlefield(f, g, contexts...)
}

// FilterBattlefield returns all permanents on the battlefield matching f.
// Phased-out permanents are invisible.
func (g *Game) FilterBattlefield(f ObjectFilter, contexts ...AbilityContext) []*Permanent {
	return g.zones.FilterBattlefield(f, g, contexts...)
}

// CountBattlefield returns the number of permanents on the battlefield matching f.
// Phased-out permanents are invisible.
func (g *Game) CountBattlefield(f ObjectFilter, contexts ...AbilityContext) int {
	return g.zones.CountBattlefield(f, g, contexts...)
}

// FindCardAnywhere finds a card by ID anywhere in the game.
// Also checks the currently resolving card (which may be in limbo between
// stack pop and graveyard placement during resolution).
func (g *Game) FindCardAnywhere(id uuid.UUID) *Card {
	for _, p := range g.zones.battlefield {
		if p.ID() == id {
			return p.Card
		}
	}
	// Search the stack (spells that have been cast but not yet resolved)
	for _, obj := range g.stack.Objects() {
		if obj.Card != nil && (obj.Card.ID() == id || obj.ID == id) {
			return obj.Card
		}
		if obj.IsAbility && obj.ID == id {
			return obj.TargetSource
		}
	}
	// Check the currently resolving card (popped from stack, not yet in graveyard)
	if rc := g.resolution.ResolvingCard(); rc != nil && rc.ID() == id {
		return rc
	}
	for _, pl := range g.players {
		for _, c := range pl.Library() {
			if c.ID() == id {
				return c
			}
		}
		for _, c := range pl.Hand() {
			if c.ID() == id {
				return c
			}
		}
		for _, c := range pl.Graveyard() {
			if c.ID() == id {
				return c
			}
		}
		for _, c := range pl.Ante() {
			if c.ID() == id {
				return c
			}
		}
	}
	for _, ec := range g.zones.exile {
		if ec.Card.ID() == id {
			return ec.Card
		}
	}
	return nil
}

// findCardForDamageSource finds the Card associated with a damage source ID.
// This looks at permanents, graveyard, and the currently resolving card.
func (g *Game) findCardForDamageSource(sourceID uuid.UUID) *Card {
	perm := g.FindPermanent(sourceID)
	if perm != nil {
		return perm.Card
	}
	if rc := g.resolution.ResolvingCard(); rc != nil && rc.ID() == sourceID {
		return rc
	}
	return g.FindCardAnywhere(sourceID)
}

// FlipCoin simulates a coin flip. Returns true for "win" (heads).
// If CoinFlipResults is non-empty, pops from the front (for test determinism).
func (g *Game) FlipCoin(playerID uuid.UUID) bool {
	return g.random.FlipCoin(playerID)
}

// TryPayMana attempts to pay a mana cost using floating mana and any untapped
// mana sources the player may activate. It is suitable for resolving effects
// that ask a player to pay mana outside the spell-casting pipeline.
func (g *Game) TryPayMana(playerID uuid.UUID, manaCostStr string) bool {
	return g.tryPayManaCost(playerID, ParseManaCost(manaCostStr))
}

func (g *Game) tryPayManaCost(playerID uuid.UUID, cost ManaCost) bool {
	tx, err := g.prepareActionPaymentTransaction(actionPaymentSpec{
		Controller: playerID,
		Costs:      []Cost{&ManaCostPayment{MC: cost}},
	})
	if err != nil {
		return false
	}
	return tx.Commit() == nil
}

// PutOnBattlefield puts a card onto the battlefield under the given controller.
func (g *Game) PutOnBattlefield(card *Card, controller uuid.UUID) *Permanent {
	return g.putOnBattlefield(card, controller, nil, uuid.Nil(), false)
}

// PutTokenOnBattlefield puts a token onto the battlefield under the given controller.
func (g *Game) PutTokenOnBattlefield(card *Card, controller uuid.UUID) *Permanent {
	if card.Owner() == uuid.Nil() {
		card.SetOwner(controller)
	}
	return g.putOnBattlefield(card, controller, nil, uuid.Nil(), true)
}

func (g *Game) putOnBattlefield(card *Card, controller uuid.UUID, colors *[]Color, colorSourceID uuid.UUID, isToken bool, entryOptions ...battlefieldEntryOptions) *Permanent {
	options := battlefieldEntryOptions{from: ZoneAny}
	if len(entryOptions) > 0 {
		options = entryOptions[0]
	}
	perm := g.prepareBattlefieldEntry(card, controller, colors, isToken, options)
	if perm == nil {
		return nil
	}
	g.addBattlefieldEntry(perm, colors, colorSourceID, options.worldTime)
	g.runBattlefieldEntryEffects(perm, controller)
	g.effects.Apply(g)
	g.fireBattlefieldEntry(perm, controller, options.from)
	return perm
}

func (g *Game) prepareBattlefieldEntry(card *Card, controller uuid.UUID, colors *[]Color, isToken bool, options battlefieldEntryOptions) *Permanent {
	if card.HasType(TypeLand) && g.effects.Rules.LandsCantEnter() {
		return nil
	}
	perm := NewPermanent(card, controller)
	perm.IsToken = isToken
	if colors != nil {
		override := append([]Color(nil), (*colors)...)
		perm.ColorOverride = &override
	}
	perm.turnControlGained = g.turns.Turn()

	// Expose the entering permanent to FindPermanent for the duration of ETB
	// resolution so counter-placement replacements (ETB additional counters,
	// doublers) can match it before it joins g.battlefield.
	g.zones.SetEnteringPermanent(perm)
	defer g.zones.ClearEnteringPermanent()

	for _, ability := range perm.RuntimeAbilities {
		copyEntry, ok := ability.(*CopyCreatureOnETBAbility)
		if !ok {
			continue
		}
		player := g.GetPlayer(controller)
		candidates := g.FilterBattlefield(IsCreature)
		if player == nil || len(candidates) == 0 {
			continue
		}
		if !player.ChooseMayAbility("have " + perm.Name() + " enter as a copy of a creature") {
			continue
		}
		selected := player.ChoosePermanent(candidates, "choose a creature to copy", g)
		if selected == nil {
			continue
		}
		valid := slices.Contains(candidates, selected)
		if !valid {
			continue
		}
		g.effects.AddCopyEffect(perm.ID(), selected, copyEntry.Options)
		effect := g.effects.effects[len(g.effects.effects)-1]
		_ = effect.Apply(&EffectContext{Game: g})
		break
	}

	// EntersTapped keyword check — consumed on entry, attr cleared immediately after.
	if options.tapped || perm.HasKeyword(EntersTapped) || g.effects.Rules.ShouldEnterTapped(perm) {
		perm.Tapped = true
		perm.RevokeBaseAttr(EntersTapped)
	}

	// Other replacement effects can change the counters a permanent enters with.
	baseCtrTypes := map[CounterType]bool{}
	for _, a := range perm.RuntimeAbilities {
		if xc, ok := a.(*EntersWithXCountersAbility); ok && options.castX > 0 {
			g.AddCountersWithReplacement(perm, xc.CounterType, options.castX, perm.ID(), true)
			baseCtrTypes[xc.CounterType] = true
		}
	}
	if perm.Card.baseLoyalty > 0 {
		g.AddCountersWithReplacement(perm, Loyalty, perm.Card.baseLoyalty, perm.ID(), true)
		baseCtrTypes[Loyalty] = true
	}

	for _, a := range perm.RuntimeAbilities {
		if nc, ok := a.(*EntersWithNCountersAbility); ok && nc.Count > 0 {
			g.AddCountersWithReplacement(perm, nc.CounterType, nc.Count, perm.ID(), true)
			baseCtrTypes[nc.CounterType] = true
		}
	}

	// Add computed counters if configured (CR 614.1c self-replacement whose
	// count depends on board state, e.g. Towering Titan: X = total toughness
	// of other creatures you control).
	for _, a := range perm.RuntimeAbilities {
		if cc, ok := a.(*EntersWithComputedCountersAbility); ok && cc.Compute != nil {
			n := cc.Compute(g, perm)
			if n > 0 {
				g.AddCountersWithReplacement(perm, cc.CounterType, n, perm.ID(), true)
			}
			baseCtrTypes[cc.CounterType] = true
		}
	}

	// CR 614.1c: "enters with N counters" effects from other sources (Oona's
	// Blackguard, Winding Constrictor) are self-replacements applied during the
	// ETB process even when the entering permanent has no native "enters with"
	// clause for that counter type. Synthesize a 0-amount AddCountersAction so
	// the registered etbAdditionalCountersReplacement effects can intercept it
	// (CR 614.5: multiple such effects combine into a single application).
	for _, ct := range g.etbAdditionalCounterTypesFor(perm) {
		if baseCtrTypes[ct] {
			continue
		}
		action := NewAddCountersAction(perm.ID(), perm.ID(), ct, 0, true)
		result := g.effects.ApplyReplacements(action, g)
		if aca, ok := result.(*AddCountersAction); ok && aca.Amount() > 0 {
			perm.AddCounter(aca.CounterType(), aca.Amount())
		}
	}

	for _, a := range perm.RuntimeAbilities {
		if asEnter, ok := UnwrapAbility(a).(AsEntersBattlefieldAbility); ok {
			if !asEnter.OnEnter(g, perm) {
				if !perm.IsToken {
					owner := perm.Card.Owner()
					if owner == uuid.Nil() {
						owner = perm.ControllerID()
					}
					p := g.GetPlayer(owner)
					if p != nil {
						p.AddToGraveyard(perm.Card)
					}
				}
				return nil
			}
		}
	}

	return perm
}

func (g *Game) addBattlefieldEntry(perm *Permanent, colors *[]Color, colorSourceID uuid.UUID, worldTime *uint64) {
	if worldTime != nil {
		g.zones.addPermanent(perm, worldTime)
	} else {
		g.zones.AddPermanent(perm)
	}
	if colors != nil {
		g.effects.Add(permanentColorEffect(perm, *colors), colorSourceID)
	}

	for abilityIndex, a := range perm.RuntimeAbilities {
		if sa, ok := a.(*StaticAbilityHolder); ok {
			for effectIndex, e := range sa.Effects {
				g.effects.addPrinted(e, perm.ID(), abilityIndex, effectIndex)
			}
		}
	}
}

func (g *Game) runBattlefieldEntryEffects(perm *Permanent, controller uuid.UUID) {
	// Run unconditional ETB effects (e.g. Primal Clay mode choice)
	for _, a := range perm.RuntimeAbilities {
		if etb, ok := a.(*ETBEffectAbility); ok {
			_ = ApplyEffect(g, etb.Effect, perm.ID(), controller, nil)
		}
	}

	// Run ETB-with-targets effects (e.g. Oubliette exile on entry)
	for _, a := range perm.RuntimeAbilities {
		if etb, ok := a.(*ETBWithTargetsAbility); ok && len(g.resolution.ResolvingTargets()) > 0 {
			_ = ApplyEffect(g, etb.Effect, perm.ID(), controller, g.resolution.ResolvingTargets())
			break
		}
	}
}

func (g *Game) fireBattlefieldEntry(perm *Permanent, controller uuid.UUID, from Zone) {
	g.FireEvent(GameEvent{
		Type:     EvtZoneChange,
		SourceID: perm.ID(),
		PlayerID: controller,
		Amount:   g.resolution.X(), // preserve X from resolving spell for ETB triggers
		FromZone: from,
		ToZone:   ZoneBattlefield,
	})
}

func (g *Game) putTokensOnBattlefield(count int, build func() *Card, controller uuid.UUID) {
	if count == 1 {
		g.PutTokenOnBattlefield(build(), controller)
		return
	}
	if count <= 0 {
		return
	}
	entries := make([]*Permanent, 0, count)
	for range count {
		card := build()
		card.SetOwner(controller)
		if perm := g.prepareBattlefieldEntry(card, controller, nil, true, battlefieldEntryOptions{}); perm != nil {
			entries = append(entries, perm)
		}
	}
	if len(entries) == 0 {
		return
	}
	// Entry triggers check the battlefield after all tokens enter.
	var worldTime uint64
	for _, perm := range entries {
		g.addBattlefieldEntry(perm, nil, uuid.Nil(), &worldTime)
	}
	for _, perm := range entries {
		g.runBattlefieldEntryEffects(perm, controller)
	}
	g.effects.Apply(g)
	for _, perm := range entries {
		g.fireBattlefieldEntry(perm, controller, ZoneAny)
	}
}

// PutOnBattlefieldAttacking (CR 508.4) puts a creature onto the battlefield and
// marks it as attacking the given defender (player or planeswalker). For the
// purpose of trigger events and effects, such a creature is "attacking" but
// never "attacked" — AttacksTrigger does not fire. Per CR 508.4a, if the
// specified defender is no longer in the game (zero UUID or unknown player),
// the creature still enters but never becomes an attacking creature.
func (g *Game) PutOnBattlefieldAttacking(card *Card, controller, defenderID uuid.UUID) *Permanent {
	return g.putOnBattlefieldAttacking(card, controller, defenderID, false)
}

// PutTokenOnBattlefieldAttacking puts a token creature onto the battlefield
// attacking the given defender (CR 508.4).
func (g *Game) PutTokenOnBattlefieldAttacking(card *Card, controller, defenderID uuid.UUID) *Permanent {
	return g.putOnBattlefieldAttacking(card, controller, defenderID, true)
}

func (g *Game) putOnBattlefieldAttacking(card *Card, controller, defenderID uuid.UUID, isToken bool) *Permanent {
	if card.Owner() == uuid.Nil() {
		card.SetOwner(controller)
	}
	perm := g.putOnBattlefield(card, controller, nil, uuid.Nil(), isToken)
	if perm == nil || defenderID == uuid.Nil() || !g.isValidDefender(defenderID) {
		return perm
	}
	g.combat.AddAttacker(perm.ID(), defenderID)
	return perm
}

// PutOnBattlefieldBlocking (CR 509.4) puts a creature onto the battlefield and
// marks it as blocking the given attacker. Per CR 509.4, such a creature is
// "blocking" but never "blocked" — BlocksTrigger does not fire. Per CR 509.4a,
// if the specified attacker is no longer attacking, the creature still enters
// but never becomes a blocking creature.
func (g *Game) PutOnBattlefieldBlocking(card *Card, controller, attackerID uuid.UUID) *Permanent {
	return g.putOnBattlefieldBlocking(card, controller, attackerID, false)
}

// PutTokenOnBattlefieldBlocking puts a token creature onto the battlefield
// blocking the given attacker (CR 509.4).
func (g *Game) PutTokenOnBattlefieldBlocking(card *Card, controller, attackerID uuid.UUID) *Permanent {
	return g.putOnBattlefieldBlocking(card, controller, attackerID, true)
}

func (g *Game) putOnBattlefieldBlocking(card *Card, controller, attackerID uuid.UUID, isToken bool) *Permanent {
	if card.Owner() == uuid.Nil() {
		card.SetOwner(controller)
	}
	perm := g.putOnBattlefield(card, controller, nil, uuid.Nil(), isToken)
	if perm == nil || attackerID == uuid.Nil() || !g.combat.IsAttacking(attackerID) {
		return perm
	}
	g.combat.addBlocker(perm.ID(), attackerID, false)
	g.trackers.Turn.RecordBlocked(perm.ID(), attackerID)
	return perm
}

func (g *Game) isValidDefender(id uuid.UUID) bool {
	for _, p := range g.players {
		if p.PlayerID() == id {
			return g.playerIsAlive(p)
		}
	}
	defender := g.FindPermanent(id)
	return defender != nil && defender.HasType(TypePlaneswalker)
}

// turnFaceUp flips a face-down permanent face up, restoring its original characteristics.
func (g *Game) turnFaceUp(perm *Permanent) {
	perm = g.MutablePermanent(perm.ID())
	if perm == nil {
		return
	}
	if !perm.FaceDown {
		return
	}
	perm.FaceDown = false
	perm.BasePTOverride = nil
	var worldTime uint64
	g.zones.recordWorldType(perm, &worldTime)
	// Restore original abilities from the card
	perm.RuntimeAbilities = slices.Clone(perm.Card.abilities)

	// Register continuous effects from static abilities
	for abilityIndex, a := range perm.RuntimeAbilities {
		if sa, ok := a.(*StaticAbilityHolder); ok {
			for effectIndex, e := range sa.Effects {

				g.effects.addPrinted(e, perm.ID(), abilityIndex, effectIndex)
			}
		}
	}
	g.effects.Apply(g)
}

// RemoveFromBattlefield removes a permanent and handles cleanup.
func (g *Game) RemoveFromBattlefield(perm *Permanent) {
	if perm == nil {
		return
	}
	g.turns.RemoveSkipNextUntap(perm.ID())
	perm = g.mutablePermanentIncludingPhased(perm.ID())
	if perm == nil {
		return
	}
	// Snapshot LKI before any state mutation so death/leave-triggers can
	// read the dying permanent's controller, types, and P/T after the move.
	g.captureLKI(perm)
	if len(g.combat.Groups) > 0 {
		g.combat.RemoveFromCombat(perm.ID())
	}
	if perm.Card.unflippedValues != nil {
		perm.Card.ApplyCopiableValues(*perm.Card.unflippedValues)
	}
	for _, effect := range g.effects.effects {
		if copyEffect, ok := effect.ContinuousEffect.(*doppelgangerCopyEffect); ok && copyEffect.doppelgangerID == perm.ID() && effect.initialized {
			perm.Card.ApplyCopiableValues(effect.originalValues)
			break
		}
	}

	perm.Card.CardDefinition = perm.Card.definition

	// Remove continuous effects sourced from this permanent
	g.effects.Remove(perm.ID())

	// If this was attached to something, remove it from that thing's attachments
	if perm.IsAttached() {
		host := g.mutablePermanentIncludingPhased(perm.AttachedTo)
		if host != nil {
			filtered := host.Attachments[:0]
			for _, id := range host.Attachments {
				if id != perm.ID() {
					filtered = append(filtered, id)
				}
			}
			host.Attachments = filtered
		}
	}

	// Snapshot attachments before removal so we can clean them up after
	attachments := make([]uuid.UUID, len(perm.Attachments))
	copy(attachments, perm.Attachments)

	// Remove from battlefield
	g.zones.RemovePermanent(perm.ID())

	if g.triggers.zoneBatch == nil {
		g.effects.Apply(g)
	}
	// Leave-zone trigger dispatch (CR 603.6c) happens in the destination-
	// specific path (Destroy / Sacrifice / Exile / Bounce /
	// PutPermanentIntoGraveyard) via EvtZoneChange + LKIAbilities. The
	// permanent's runtime abilities are captured into LKI by captureLKI
	// above.

	// Detach equipment immediately. Auras are left for SBAs to put into the
	// graveyard so that "when enchanted creature dies" triggers can still see
	// the attachment relationship when the host's death events fire.
	for _, attID := range attachments {
		att := g.mutablePermanentIncludingPhased(attID)
		if att == nil {
			continue
		}
		if att.PhasedOut || !att.HasSubType("Aura") {
			att.AttachedTo = uuid.Nil()
		}
	}
}

// DestroyPermanent destroys a permanent (sends to graveyard).
func (g *Game) DestroyPermanent(perm *Permanent) {
	if perm.HasKeyword(Indestructible) {
		return
	}
	// Run through the replacement pipeline (regeneration is now a replacement)
	action := NewDestroyPermanentAction(uuid.Nil(), perm.ID())
	result := g.effects.ApplyReplacements(action, g)
	if result == nil {
		return // regenerated or otherwise replaced
	}
	controller := perm.ControllerID()
	owner := perm.Card.Owner()
	if owner == uuid.Nil() {
		panic("DestroyPermanent: Pemanent has no owner")
	}

	isCreature := perm.HasType(TypeCreature)
	permID := perm.ID()
	card := perm.Card

	isToken := perm.IsToken

	g.RemoveFromBattlefield(perm)
	selfAbilities := g.LKIAbilities(permID)

	if !isToken {
		p := g.GetPlayer(owner)
		if p != nil {
			p.AddToGraveyard(card)
		}
	}

	graveyardEvt := GameEvent{
		Type:     EvtZoneChange,
		SourceID: permID,
		PlayerID: controller,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneGraveyard,
	}
	g.FireEvent(graveyardEvt)
	g.checkAbilitiesForEvent(selfAbilities, &graveyardEvt, permID, controller)

	if isCreature {
		g.trackers.Turn.RecordCreatureDeath()
		g.recordCreatureDeath(controller)
	}
}

// TapPermanent taps a permanent and fires the EvtTapped event.
func (g *Game) TapPermanent(perm *Permanent) {
	if perm == nil {
		return
	}
	perm = g.MutablePermanent(perm.ID())
	if perm == nil || perm.Tapped {
		return
	}
	perm.Tapped = true
	event := GameEvent{
		Type:     EvtTapped,
		SourceID: perm.ID(),
		PlayerID: perm.ControllerID(),
	}
	if len(g.effects.effects) > 0 {
		g.effects.Apply(g)
	}
	g.FireEvent(event)
}

// checkAbilitiesForEvent checks a set of abilities (from a removed permanent) for triggers.
func (g *Game) checkAbilitiesForEvent(abilities []Ability, evt *GameEvent, sourceID, controller uuid.UUID) {
	if g.triggers.zoneBatch != nil && isBattlefieldLeaveEvent(evt) {
		return
	}
	var incarnation uuid.UUID
	if lki := g.zones.LKI(sourceID); lki != nil && lki.Snapshot != nil {
		incarnation = lki.Snapshot.incarnationID
	}
	for _, a := range abilities {
		ta, ok := UnwrapAbility(a).(TriggeredAbility)
		if !ok {
			continue
		}

		if ta.IsStateTrigger() {
			continue
		}
		if !ta.CheckEventType(evt.Type) {
			continue
		}
		if ta.CheckTrigger(evt, AbilityContext{SourceID: sourceID, Controller: controller}, g) {
			g.triggers.AddPending(&pendingTrigger{
				ability:           ta,
				event:             evt,
				sourceID:          sourceID,
				sourceIncarnation: incarnation,
				controller:        controller,
			})
		}
	}
}

// PutPermanentIntoGraveyard puts a permanent into its owner's graveyard without
// destroying it. This bypasses indestructible and regeneration. Used by SBAs
// (e.g., 0-toughness creatures) and other rules that move permanents to the
// graveyard without destruction.
func (g *Game) PutPermanentIntoGraveyard(perm *Permanent) {
	controller := perm.ControllerID()
	owner := perm.Card.Owner()
	if owner == uuid.Nil() {
		owner = controller
	}

	isCreature := perm.HasType(TypeCreature)
	isToken := perm.IsToken
	permID := perm.ID()
	card := perm.Card

	g.RemoveFromBattlefield(perm)
	selfAbilities := g.LKIAbilities(permID)

	if !isToken {
		p := g.GetPlayer(owner)
		if p != nil {
			p.AddToGraveyard(card)
		}
	}

	graveyardEvt := GameEvent{
		Type:     EvtZoneChange,
		SourceID: permID,
		PlayerID: controller,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneGraveyard,
	}
	g.FireEvent(graveyardEvt)
	g.checkAbilitiesForEvent(selfAbilities, &graveyardEvt, permID, controller)

	if isCreature {
		g.trackers.Turn.RecordCreatureDeath()
		g.recordCreatureDeath(controller)
	}
}

// MoveFromGraveyard removes a card from the graveyard of a player.
// The function sends an EvtZoneChange event for the card.
// The function also sends an EvtCardsLeftGraveyard event with Amount set to 1.
// The function does not put the card into the destination zone.
// The caller must put the card into the destination zone.
//
// The function returns the removed card, or nil and false if the card was not present.
//
// When multiple cards leave a graveyard together (CR 603.10), use MoveCardsFromGraveyard.
func (g *Game) MoveFromGraveyard(playerID, cardID uuid.UUID, to Zone) (*Card, bool) {
	p := g.GetPlayer(playerID)
	if p == nil {
		return nil, false
	}
	card, ok := p.RemoveFromGraveyard(cardID)
	if !ok {
		return nil, false
	}
	g.FireEvent(GameEvent{
		Type:     EvtZoneChange,
		SourceID: cardID,
		PlayerID: playerID,
		FromZone: ZoneGraveyard,
		ToZone:   to,
	})
	g.FireEvent(GameEvent{
		Type:     EvtCardsLeftGraveyard,
		PlayerID: playerID,
		Amount:   1,
	})
	return card, true
}

// MoveFromAnyGraveyard removes a card from whichever player's graveyard
// contains it and returns that player's ID for zone-change attribution.
func (g *Game) MoveFromAnyGraveyard(cardID uuid.UUID, to Zone) (*Card, uuid.UUID, bool) {
	for _, player := range g.players {
		if card, ok := g.MoveFromGraveyard(player.PlayerID(), cardID, to); ok {
			return card, player.PlayerID(), true
		}
	}
	return nil, uuid.Nil(), false
}

// MoveCardsFromGraveyard removes the listed cards from playerID's graveyard,
// firing per-card EvtZoneChange events and a SINGLE EvtCardsLeftGraveyard
// event with Amount = number of cards actually removed (CR 603.10 — multiple
// cards moving via the same effect form one zone-change event for the
// purposes of "one or more cards leave your graveyard" triggers). Returns
// the removed cards in input order, skipping any that weren't found.
func (g *Game) MoveCardsFromGraveyard(playerID uuid.UUID, cardIDs []uuid.UUID, to Zone) []*Card {
	p := g.GetPlayer(playerID)
	if p == nil {
		return nil
	}
	removed := make([]*Card, 0, len(cardIDs))
	for _, id := range cardIDs {
		c, ok := p.RemoveFromGraveyard(id)
		if !ok {
			continue
		}
		removed = append(removed, c)
		g.FireEvent(GameEvent{
			Type:     EvtZoneChange,
			SourceID: id,
			PlayerID: playerID,
			FromZone: ZoneGraveyard,
			ToZone:   to,
		})
	}
	if len(removed) > 0 {
		g.FireEvent(GameEvent{
			Type:     EvtCardsLeftGraveyard,
			PlayerID: playerID,
			Amount:   len(removed),
		})
	}
	return removed
}

// PlayerDiscard removes a card from the player's hand into their graveyard and
// fires EvtDiscard. SourceID = card ID, PlayerID = discarding player.
// Returns the card and true on success.
func (g *Game) PlayerDiscard(p Player, cardID uuid.UUID) (*Card, bool) {
	c, ok := p.DiscardCard(cardID)
	if !ok {
		return nil, false
	}
	g.FireEvent(GameEvent{
		Type:     EvtDiscard,
		SourceID: cardID,
		PlayerID: p.PlayerID(),
	})
	return c, true
}

// PlayerDiscardByEffect discards a card through the replacement pipeline.
// Costs and turn-based discards must continue to use PlayerDiscard.
func (g *Game) PlayerDiscardByEffect(p Player, cardID, sourceID uuid.UUID) (*Card, bool) {
	if p == nil {
		return nil, false
	}
	action := NewDiscardAction(sourceID, p.PlayerID(), cardID)
	result := g.effects.ApplyReplacements(action, g)
	if result == nil {
		return nil, false
	}
	discard, ok := result.(*DiscardAction)
	if !ok {
		return nil, false
	}
	return g.executeDiscard(discard)
}

func (g *Game) executeDiscard(action *DiscardAction) (*Card, bool) {
	p := g.GetPlayer(action.PlayerID())
	if p == nil {
		return nil, false
	}
	c, ok := p.RemoveFromHand(action.CardID())
	if !ok {
		return nil, false
	}
	if action.Destination() == ZoneLibrary {
		p.SetLibrary(append([]*Card{c}, p.Library()...))
	} else {
		p.AddToGraveyard(c)
	}
	g.FireEvent(GameEvent{Type: EvtDiscard, SourceID: c.ID(), PlayerID: p.PlayerID()})
	return c, true
}

// PlayerLoseLife reduces a player's life total and fires EvtLifeLost. Used by
// effects that cause direct life loss (CR 119.3). Damage that causes life loss
// fires EvtLifeLost separately from executeDamageToPlayer.
func (g *Game) PlayerLoseLife(p Player, amount int) {
	if amount <= 0 {
		return
	}
	p.LoseLife(amount)
	g.FireEvent(GameEvent{
		Type:     EvtLifeLost,
		PlayerID: p.PlayerID(),
		Amount:   amount,
	})
}

// PlayerGainLife handles life gain with replacement effects (Lich) and
// life-gain amount modifiers (Rhox Faithmender — "If you would gain
// life, you gain twice that much life instead.").
func (g *Game) PlayerGainLife(p Player, amount int) {
	if amount <= 0 {
		return
	}
	amount = g.ApplyLifeGainModifiers(p.PlayerID(), amount)
	if amount <= 0 {
		return
	}
	action := NewLifeGainAction(uuid.Nil(), p.PlayerID(), amount)
	result := g.effects.ApplyReplacements(action, g)
	if result == nil {
		return // Lich or other replacement consumed it
	}
	// If the result is still a LifeGainAction, gain the life
	if lga, ok := result.(*LifeGainAction); ok {
		p.GainLife(lga.Amount())
	}
}

// BouncePermanentToHand removes a permanent from the battlefield and adds the
// underlying card to its owner's hand, firing an EvtZoneChange{From: BF,
// To: Hand}. Self-referencing leave triggers fire via the LKI snapshot's
// captured abilities per CR 603.6c.
func (g *Game) BouncePermanentToHand(perm *Permanent) {
	if perm == nil {
		return
	}
	controller := perm.ControllerID()
	permID := perm.ID()
	card := perm.Card
	isToken := perm.IsToken
	owner := card.Owner()
	if owner == uuid.Nil() {
		owner = controller
	}
	g.RemoveFromBattlefield(perm)
	selfAbilities := g.LKIAbilities(permID)
	if !isToken {
		// CR 111.7 / 111.10g: tokens cease to exist when they leave the
		// battlefield. The zone-change event still fires, but the card is
		// not added to a hand.
		if p := g.GetPlayer(owner); p != nil {
			p.AddToHand(card)
		}
	}
	zoneEvt := GameEvent{
		Type:     EvtZoneChange,
		SourceID: permID,
		PlayerID: controller,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneHand,
	}
	g.FireEvent(zoneEvt)
	g.checkAbilitiesForEvent(selfAbilities, &zoneEvt, permID, controller)
}

// ExilePermanent removes a permanent from the battlefield to exile and fires
// an EvtZoneChange{From: Battlefield, To: Exile}. Self-referencing leave
// triggers fire via the LKI snapshot's captured abilities per CR 603.6c.
func (g *Game) ExilePermanent(perm *Permanent) {
	if perm == nil {
		return
	}
	controller := perm.ControllerID()
	permID := perm.ID()
	card := perm.Card
	isToken := perm.IsToken
	g.RemoveFromBattlefield(perm)
	selfAbilities := g.LKIAbilities(permID)
	if !isToken {
		// CR 111.7 / 704.5d: tokens cease to exist outside the battlefield.
		g.zones.ExileCard(card, uuid.Nil())
	}
	zoneEvt := GameEvent{
		Type:     EvtZoneChange,
		SourceID: permID,
		PlayerID: controller,
		FromZone: ZoneBattlefield,
		ToZone:   ZoneExile,
	}
	g.FireEvent(zoneEvt)
	g.checkAbilitiesForEvent(selfAbilities, &zoneEvt, permID, controller)
	g.consumePendingExileZoneChange(permID)
}

// ExileCard moves a card (from any zone) to the exile zone.
func (g *Game) ExileCard(card *Card, exiledBy uuid.UUID) {
	g.zones.ExileCard(card, exiledBy)
	g.recordCardPutIntoExile(card)
}

// ExileCardFaceDown moves a card to the exile zone face down. Only players in
// revealedTo may inspect the card's identity (via FindExiledCard / GetExile +
// ExiledCard.VisibleTo). For Gonti-style "exile face down" effects, only the
// exiling player (not the card's owner) sees the identity — pass that player's
// ID in revealedTo. Owners of face-down exiled cards do not automatically see
// the identity, matching Gonti's printed ruling.
func (g *Game) ExileCardFaceDown(card *Card, exiledBy uuid.UUID, revealedTo ...uuid.UUID) {
	g.zones.ExileCardFaceDown(card, exiledBy, revealedTo...)
	g.recordCardPutIntoExile(card)
}

// RevealExiledCardTo grants the given player permission to see the identity of
// the face-down exiled card with the given ID. No-op if the card is face up
// (already public) or not in exile.
func (g *Game) RevealExiledCardTo(cardID, playerID uuid.UUID) {
	g.zones.RevealExiledCardTo(cardID, playerID)
}

// FindExiledCard finds an exiled card by its ID.
func (g *Game) FindExiledCard(cardID uuid.UUID) *ExiledCard {
	return g.zones.FindExiledCard(cardID)
}

// RemoveFromExile removes a card from exile by ID and returns it.
func (g *Game) RemoveFromExile(cardID uuid.UUID) (*Card, bool) {
	return g.zones.RemoveFromExile(cardID)
}

// RemoveExiledCardBySource removes all exiled cards with the given ExiledBy ID
// and returns them. Used by Tawnos's Coffin and similar cards.
func (g *Game) RemoveExiledCardBySource(exiledBy uuid.UUID) []ExiledCard {
	return g.zones.RemoveExiledCardBySource(exiledBy)
}

func (g *Game) flushCombatDamageAggregator() {
	g.damage.FlushCombatDamageAggregator(g)
}

// CombatDamageSourcesThisStep returns the per-source combat damage breakdown
// for the given (controllerID, recipientPlayerID) pair during the current
// EvtCombatDamageDealt fire. Returns nil if no combat damage was dealt for
// this pair this step. The map is sourcePermanentID -> amount. Trigger
// condition closures listening to EvtCombatDamageDealt may use this to
// filter on source attributes (e.g., "non-Human creatures you control").
func (g *Game) CombatDamageSourcesThisStep(controllerID, recipientID uuid.UUID) map[uuid.UUID]int {
	return g.damage.CombatDamageSourcesThisStep(controllerID, recipientID)
}

// CounterSpellOnStack counters a spell or ability by its stack or source ID.
// The countered spell's card goes to its owner's graveyard.
//
// If the targeted spell is currently uncounterable — either because the
// card was registered with [WithUncounterable] or a static filter
// installed via [RegisterUncounterableStatic] matches — the counter has
// no effect: the spell stays on the stack.
func (g *Game) CounterSpellOnStack(spellID uuid.UUID) {
	obj := g.stack.FindByID(spellID)
	if obj == nil {
		obj = g.stack.findSpellBySourceID(spellID)
	}
	if obj == nil {
		obj = g.stack.FindBySourceID(spellID)
	}
	if obj == nil || g.IsSpellUncounterable(obj) {
		return
	}
	if obj.ID == uuid.Nil() {
		g.stack.RemoveBySourceID(obj.SourceID)
	} else {
		g.stack.RemoveByID(obj.ID)
	}
	g.cleanupSpell(obj)
}

// PlayerDrawCard draws a card for the player, running the replacement
// pipeline first so that "if you would draw a card" replacement effects
// (Aladdin's Lamp, Ormos's empty-library counters, etc.) intercept the
// draw. When the action is fully replaced, no card is drawn and (false,
// nil) is returned; otherwise the next library card moves to hand and
// EvtCardDrawn fires. The draw is marked isNormalDraw=false because this
// entry point is used by effect-driven draws; the turn-based draw step
// builds its own action with isNormalDraw=true.
func (g *Game) PlayerDrawCard(p Player) (*Card, bool) {
	if p == nil {
		return nil, false
	}
	action := NewDrawCardAction(uuid.Nil(), p.PlayerID(), false)
	result := g.effects.ApplyReplacements(action, g)
	if result == nil {
		return nil, false
	}
	return g.drawCardRaw(p)
}

// drawCardRaw performs the underlying library-to-hand transfer and fires
// EvtCardDrawn without running the replacement pipeline. Used by the
// normal draw step (which applies replacements itself) and by
// replacement implementations that need to draw after rearranging the
// library (Aladdin's Lamp).
func (g *Game) drawCardRaw(p Player) (*Card, bool) {
	c, ok := p.DrawCard()
	if ok {
		g.FireEvent(GameEvent{
			Type:     EvtCardDrawn,
			PlayerID: p.PlayerID(),
		})
	}
	return c, ok
}

// PerformScry executes the scry action for N cards (CR 701.18).
// The player examines the top N cards of the library.
// The player can put any number of these cards on the bottom of the library.
// The player puts the remaining cards on top of the library in any order.
// If the library contains fewer than N cards, the player examines all available cards.
// The function returns the quantity of cards examined.
//
// The method delegates card placement to Player.ChooseScryPlacement.
// The engine validates the returned IDs.
// If an ID mismatch occurs, the engine puts all cards on top in the original order.
func (g *Game) PerformScry(p Player, n int) int {
	if p == nil || n <= 0 {
		return 0
	}
	lib := p.Library()
	if len(lib) == 0 {
		return 0
	}
	count := min(n, len(lib))
	top := make([]*Card, count)
	copy(top, lib[:count])

	bottom, topOrder := p.ChooseScryPlacement(top, "scry", g)
	bottom, topOrder = validateScryPlacement(top, bottom, topOrder)

	idToCard := make(map[uuid.UUID]*Card, count)
	for _, c := range top {
		idToCard[c.ID()] = c
	}

	rest := lib[count:]
	newLib := make([]*Card, 0, len(lib))
	for _, id := range topOrder {
		newLib = append(newLib, idToCard[id])
	}
	newLib = append(newLib, rest...)
	for _, id := range bottom {
		newLib = append(newLib, idToCard[id])
	}
	p.SetLibrary(newLib)

	g.FireEvent(GameEvent{
		Type:     EvtScry,
		PlayerID: p.PlayerID(),
		Amount:   count,
	})
	return count
}

// PerformSurveil implements surveil N (CR 701.42): the player looks at the top
// N cards of their library, then puts any number of them into their graveyard
// and the rest on top of their library in any order. If the library has fewer
// than N cards, the player surveils however many are present. Returns the
// number of cards actually surveiled.
//
// The placement decision is delegated to Player.ChooseSurveilPlacement; the
// engine validates the returned IDs and falls back to "all on top, original
// order" on any mismatch so a buggy player implementation cannot lose cards.
func (g *Game) PerformSurveil(p Player, n int) int {
	if p == nil || n <= 0 {
		return 0
	}
	lib := p.Library()
	if len(lib) == 0 {
		return 0
	}
	count := min(n, len(lib))
	top := make([]*Card, count)
	copy(top, lib[:count])

	graveyard, topOrder := p.ChooseSurveilPlacement(top, "surveil", g)
	graveyard, topOrder = validateScryPlacement(top, graveyard, topOrder)

	idToCard := make(map[uuid.UUID]*Card, count)
	for _, c := range top {
		idToCard[c.ID()] = c
	}

	rest := lib[count:]
	newLib := make([]*Card, 0, len(lib))
	for _, id := range topOrder {
		newLib = append(newLib, idToCard[id])
	}
	newLib = append(newLib, rest...)
	p.SetLibrary(newLib)
	for _, id := range graveyard {
		if c, ok := idToCard[id]; ok {
			p.AddToGraveyard(c)
		}
	}
	return count
}

// validateScryPlacement ensures the player's choice is a valid partition of
// `top`. On any inconsistency it returns the safe default (all on top in the
// original order) so cards are never dropped.
func validateScryPlacement(top []*Card, bottom, topOrder []uuid.UUID) (validBottom, validTopOrder []uuid.UUID) {
	want := make(map[uuid.UUID]bool, len(top))
	for _, c := range top {
		want[c.ID()] = true
	}
	if len(bottom)+len(topOrder) != len(top) {
		return nil, defaultScryTopOrder(top)
	}
	seen := make(map[uuid.UUID]bool, len(top))
	for _, id := range topOrder {
		if !want[id] || seen[id] {
			return nil, defaultScryTopOrder(top)
		}
		seen[id] = true
	}
	for _, id := range bottom {
		if !want[id] || seen[id] {
			return nil, defaultScryTopOrder(top)
		}
		seen[id] = true
	}
	return bottom, topOrder
}

func defaultScryTopOrder(top []*Card) []uuid.UUID {
	out := make([]uuid.UUID, len(top))
	for i, c := range top {
		out[i] = c.ID()
	}
	return out
}

// DealDamageToPlayer deals damage to a player, running it through the replacement pipeline.
func (g *Game) DealDamageToPlayer(p Player, amount int, sourceID uuid.UUID) {
	g.damage.DealDamageToPlayer(g, p, amount, sourceID)
}

// executeAction dispatches a post-replacement action to the appropriate executor.
func (g *Game) executeAction(action Action) {
	switch a := action.(type) {
	case *DamageToPlayerAction:
		g.damage.ExecuteDamageToPlayer(g, a)
	case *DamageToCreatureAction:
		g.damage.ExecuteDamageToCreature(g, a)
	}
}

// DealDamageToPermanent deals damage to a permanent, running it through the replacement pipeline.
func (g *Game) DealDamageToPermanent(perm *Permanent, amount int, sourceID uuid.UUID) {
	g.damage.DealDamageToPermanent(g, perm, amount, sourceID)
}

// auraHostIsLegal checks the host against the Aura's enchant restrictions
// (CR 303.4c). It uses the cast-target filters without targeting checks because
// an Aura permanent does not target the object it enchants (CR 115.1b).
func auraHostIsLegal(auraCard *Card, host *Permanent, g *Game) bool {
	targets := auraCard.CastTargets()
	if len(targets) == 0 {
		return true
	}
	for _, t := range targets {
		if creature, ok := t.(*CreatureTarget); ok {
			t = creature.PermanentTarget
		}
		switch tt := t.(type) {
		case *PermanentTarget:
			owner := auraCard.Owner()
			if p := g.FindPermanent(auraCard.ID()); p != nil {
				owner = p.ControllerID()
			}
			if tt.objectFilter.Match(host, g, AbilityContext{SourceID: auraCard.ID(), Controller: owner}) {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func (g *Game) attachmentIsLegal(attachment, host *Permanent) bool {
	if host == nil || host.PhasedOut || host.ID() == attachment.ID() || attachment.HasType(TypeCreature) {
		return false
	}
	switch {
	case attachment.HasSubType("Aura"):
		if host.HasAttr(AttrCantBeEnchanted) || !auraHostIsLegal(attachment.Card, host, g) {
			return false
		}
	case attachment.HasSubType("Equipment"):
		if !host.HasType(TypeCreature) {
			return false
		}
	case attachment.HasSubType("Fortification"):
		if !host.HasType(TypeLand) {
			return false
		}
	default:
		return false
	}
	return !host.HasProtectionFromInGame(attachment.Card, g)
}

func (g *Game) detach(attachment *Permanent) {
	if !attachment.IsAttached() {
		return
	}
	if host := g.mutablePermanentIncludingPhased(attachment.AttachedTo); host != nil {
		host.Attachments = slices.DeleteFunc(host.Attachments, func(id uuid.UUID) bool { return id == attachment.ID() })
	}
	attachment.AttachedTo = uuid.Nil()
}

// HasDealtDamageToPlayer reports whether the given source permanent has dealt damage to playerID this game.
func (g *Game) HasDealtDamageToPlayer(sourceID, playerID uuid.UUID) bool {
	return g.damage.HasDealtDamageToPlayer(sourceID, playerID)
}

// HasDealtDamageToPermanent reports whether the given source permanent has dealt damage to permID this game.
func (g *Game) HasDealtDamageToPermanent(sourceID, permID uuid.UUID) bool {
	return g.damage.HasDealtDamageToPermanent(sourceID, permID)
}

// Attach attaches source to target (for auras and equipment).
func (g *Game) Attach(sourceID, targetID uuid.UUID) {
	src := g.MutablePermanent(sourceID)
	target := g.MutablePermanent(targetID)
	if src == nil || target == nil {
		return
	}

	// "Can't be enchanted" — prevent enchantment attachment entirely.
	if src.HasType(TypeEnchantment) && target.HasAttr(AttrCantBeEnchanted) {
		return
	}

	g.detach(src)
	src.AttachedTo = targetID
	target.Attachments = append(target.Attachments, sourceID)

	g.effects.Apply(g)

	g.FireEvent(GameEvent{
		Type:     EvtAttach,
		SourceID: sourceID,
		TargetID: targetID,
	})
}

// fireBecomesTargetEvents sends an EvtBecomesTarget event for each declared target.
// The function runs after a player puts an object on the stack and chooses targets (CR 603.6c, 119.5).
// The engine sends one event for each distinct target permanent or player.
// Field evt.SourceID contains the ID of the spell or ability source.
// Field evt.TargetID contains the ID of the targeted object.
// Field evt.PlayerID contains the ID of the spell or ability controller.
// Field evt.Flag is true for activated abilities and false for spells.
//
// CR 603.6c states that abilities trigger only once for each event when a spell has multiple targets.
// However, each targeted permanent or player receives the event independently.
// The engine sends one event for each distinct target.
// This ensures that triggers on different permanents receive separate events.
func (g *Game) fireBecomesTargetEvents(obj *StackObject, isAbility bool) {
	if obj == nil {
		return
	}
	seen := make(map[uuid.UUID]bool)
	for _, tid := range obj.Targets {
		if tid == uuid.Nil() || seen[tid] {
			continue
		}
		seen[tid] = true
		g.trackers.Turn.RecordTimesTargeted(tid)
		g.FireEvent(GameEvent{
			Type:     EvtBecomesTarget,
			SourceID: obj.SourceID,
			TargetID: tid,
			PlayerID: obj.Controller,
			Flag:     isAbility,
		})
	}
}

// TimesTargetedThisTurn returns how many times the given object (permanent or
// player) has become the target of a spell or activated ability this turn.
// Counter resets at the cleanup step.
func (g *Game) TimesTargetedThisTurn(id uuid.UUID) int {
	return g.trackers.Turn.TimesTargeted(id)
}

// RegisterDelayedTrigger registers a one-shot delayed trigger that will fire
// when the specified event type occurs.
func (g *Game) RegisterDelayedTrigger(dt *DelayedTrigger) {
	g.triggers.RegisterDelayed(dt)
}

// DelayedTriggers returns all active delayed triggers.
func (g *Game) DelayedTriggers() []*DelayedTrigger {
	return g.triggers.Delayed()
}

// FireEvent dispatches an event and checks triggered abilities.
func (g *Game) FireEvent(evt GameEvent) {
	if batch := g.triggers.zoneBatch; batch != nil && isBattlefieldLeaveEvent(&evt) {
		batch.events = append(batch.events, evt)
		return
	}
	g.fireEvent(evt, nil)
}

func (g *Game) fireEvent(evt GameEvent, before *Game) {
	if evt.Type == EvtZoneChange {
		if g.abilityZoneIncarnations == nil {
			g.abilityZoneIncarnations = make(map[uuid.UUID]uuid.UUID)
		}
		g.abilityZoneIncarnations[evt.SourceID] = uuid.New()
	}

	defer g.CheckStateTriggers()
	g.recordPerTurnEvent(&evt)
	g.recordPerDuelEvent(&evt)
	observer := g
	if before != nil {
		observer = before
	}
	for _, perm := range observer.zones.battlefield {

		for _, a := range perm.RuntimeAbilities {
			ta, ok := UnwrapAbility(a).(TriggeredAbility)
			if !ok {
				continue
			}
			if ta.IsStateTrigger() {
				continue
			}
			if ta.TriggerSourceZone() != ZoneBattlefield {
				continue
			}
			if !ta.CheckEventType(evt.Type) {
				continue
			}
			// Default-zone triggers are battlefield-only; explicit
			// non-battlefield zones are scanned in the cross-zone loop below.
			if gt, ok := ta.(*GenericTriggered); ok && !gt.FunctionsInZone(ZoneBattlefield) {
				continue
			}
			if ta.CheckTrigger(&evt, AbilityContext{SourceID: perm.ID(), Controller: perm.ControllerID()}, observer) {
				g.triggers.AddPending(&pendingTrigger{
					ability:           ta,
					event:             &evt,
					sourceID:          perm.ID(),
					sourceIncarnation: perm.incarnationID,
					controller:        perm.ControllerID(),
				})
			}
		}
	}

	// Check card abilities that function in the graveyard (CR 113.6).
	// Set the source and controller before checking trigger conditions.
	for _, pl := range g.players {
		ownerID := pl.PlayerID()
		for _, c := range pl.Graveyard() {
			for _, a := range c.abilities {
				gt, ok := UnwrapAbility(a).(*GenericTriggered)
				if !ok {
					continue
				}
				if !gt.FunctionsInZone(ZoneGraveyard) {
					continue
				}
				if !gt.CheckEventType(evt.Type) {
					continue
				}

				if !gt.CheckTrigger(&evt, AbilityContext{SourceID: c.ID(), Controller: ownerID}, g) {
					continue
				}
				g.triggers.AddPending(&pendingTrigger{
					ability:    gt,
					event:      &evt,
					sourceID:   c.ID(),
					controller: ownerID,
				})
			}
		}
	}

	// Scan spell abilities that function while their source spell is on the
	// stack (CR 113.6i), such as "When you cast this spell, copy it...".
	for _, obj := range g.stack.Objects() {
		if obj == nil || obj.IsAbility || obj.Card == nil {
			continue
		}
		for _, a := range obj.Card.abilities {
			gt, ok := UnwrapAbility(a).(*GenericTriggered)
			if !ok {
				continue
			}
			if !gt.FunctionsInZone(ZoneStack) {
				continue
			}
			if !gt.CheckEventType(evt.Type) {
				continue
			}

			if !gt.CheckTrigger(&evt, AbilityContext{SourceID: obj.SourceID, Controller: obj.Controller}, g) {
				continue
			}
			g.triggers.AddPending(&pendingTrigger{
				ability:    gt,
				event:      &evt,
				sourceID:   obj.SourceID,
				controller: obj.Controller,
			})
		}
	}

	// Check delayed triggers (one-shot unless Persistent, removed after matching)
	var remaining []*DelayedTrigger
	for _, dt := range g.triggers.Delayed() {
		if dt.EventType == evt.Type {
			if dt.MatchEventID != uuid.Nil() && evt.SourceID != dt.MatchEventID {
				remaining = append(remaining, dt)
				continue
			}
			if dt.MatchPlayerID != uuid.Nil() && evt.PlayerID != dt.MatchPlayerID {
				remaining = append(remaining, dt)
				continue
			}
			if dt.MatchTargetID != uuid.Nil() && evt.TargetID != dt.MatchTargetID {
				remaining = append(remaining, dt)
				continue
			}
			if dt.MatchFlag && !evt.Flag {
				remaining = append(remaining, dt)
				continue
			}
			if evt.Type == EvtZoneChange {
				// Default unset zone matchers to ZoneAny so callers that
				// don't care about the from/to don't have to set them.
				wantFrom := dt.MatchFromZone
				if wantFrom == 0 {
					wantFrom = ZoneAny
				}
				wantTo := dt.MatchToZone
				if wantTo == 0 {
					wantTo = ZoneAny
				}
				if wantFrom != ZoneAny && evt.FromZone != wantFrom {
					remaining = append(remaining, dt)
					continue
				}
				if wantTo != ZoneAny && evt.ToZone != wantTo {
					remaining = append(remaining, dt)
					continue
				}
			}
			obj := &StackObject{
				ID:                uuid.New(),
				Controller:        dt.Controller,
				SourceID:          dt.SourceID,
				IsAbility:         true,
				Effects:           dt.Effects,
				RememberedObjects: []uuid.UUID{dt.TargetID},
				TriggerEvent:      newGameCloneContext().event(&evt),
				EventAmount:       evt.Amount,
				EventSourceID:     evt.SourceID,
			}
			g.pushStack(obj)
			if dt.Persistent {
				remaining = append(remaining, dt)
			}
		} else {
			remaining = append(remaining, dt)
		}
	}
	g.triggers.SetDelayed(remaining)
	g.queueParadigmRecurringTriggers(&evt)
}

// CheckStateTriggers records state triggers that have no pending or active instance.
// A condition can trigger again after its ability leaves the stack (CR 603.8).
func (g *Game) CheckStateTriggers() {
	if g.triggers.zoneBatch != nil || g.triggers.stateChecksPaused {
		return
	}
	seen := make(map[stateTriggerKey]bool)
	for _, perm := range g.zones.battlefield {

		for abilityIndex, a := range perm.RuntimeAbilities {
			ta, ok := UnwrapAbility(a).(TriggeredAbility)
			if !ok || !ta.IsStateTrigger() {
				continue
			}
			identity := g.activationKey(perm.ID(), ta.AbilityID(), abilityIndex)
			key := stateTriggerKey{sourceID: perm.ID(), abilityID: ta.AbilityID(), incarnationID: perm.incarnationID, grantID: identity.grant, occurrence: identity.occurrence}
			seen[key] = true
			if g.stateTriggerActive(key) {
				g.triggers.ArmStateTrigger(key)
				continue
			}
			g.triggers.DisarmStateTrigger(key)
			if !ta.CheckTrigger(nil, AbilityContext{SourceID: perm.ID(), Controller: perm.ControllerID()}, g) {
				continue
			}
			g.triggers.ArmStateTrigger(key)
			g.triggers.AddPending(&pendingTrigger{
				stateKey:          key,
				ability:           ta,
				sourceID:          perm.ID(),
				sourceIncarnation: perm.incarnationID,
				controller:        perm.ControllerID(),
			})
		}
	}
	// Drop entries for sources no longer on the battlefield so a re-entered
	// instance starts fresh.
	g.triggers.ClearUnseenArmed(seen)
}

// PutTriggersOnStack puts all pending triggers onto the stack.
//
// CR 603.3b specifies the trigger order when players receive priority.
// The active player puts triggered abilities on the stack first in any chosen order.
// Each non-active player in turn order then puts triggered abilities on the stack.
// The last ability put on the stack resolves first.
//
// The engine divides pending triggers into an active group and a non-active group.
// The engine pushes the active group first.
// The engine then pushes the non-active group.
// Thus, the triggers of the non-active player resolve first.
//
// Within each group, the engine reverses the event source order.
// Therefore, triggers from older permanents resolve first.
// CR 603.3b permits any order.
// The engine uses the XMage order to maintain deterministic test results.
func (g *Game) PutTriggersOnStack() {
	pending := g.triggers.Pending()
	g.triggers.ClearPending()
	if len(pending) > 1 {
		activeID := g.ActivePlayerObj().PlayerID()
		active := make([]*pendingTrigger, 0, len(pending))
		nonActive := make([]*pendingTrigger, 0, len(pending))
		for _, pt := range pending {
			if pt.controller == activeID {
				active = append(active, pt)
			} else {
				nonActive = append(nonActive, pt)
			}
		}
		reverseTriggers(active)
		reverseTriggers(nonActive)
		active = append(active, nonActive...)
		pending = active
	}
	var targetedObjects []*StackObject
	for _, pt := range pending {
		obj := &StackObject{
			stateKey:          pt.stateKey,
			ID:                uuid.New(),
			Controller:        pt.controller,
			SourceID:          pt.sourceID,
			SourceIncarnation: pt.sourceIncarnation,
			TargetSource:      g.FindCardAnywhere(pt.sourceID),
			IsAbility:         true,
			TriggerEvent:      newGameCloneContext().event(pt.event),
		}
		if pt.event != nil {
			obj.EventAmount = pt.event.Amount
			obj.EventSourceID = pt.event.SourceID
			if pt.event.Type == EvtCombatDamageDealt {
				obj.EventSourceID = pt.event.TargetID
			}
			if pt.event.Type == EvtZoneChange && pt.event.ToZone == ZoneBattlefield {
				obj.XValue = pt.event.Amount
			}
		}
		// CR 603.1f / 603.3d: a modal triggered ability picks its mode as it
		// goes on the stack, then gathers targets only for that mode. Push the
		// chosen mode's effects/targets onto the stack object and skip the
		// legacy declared-targets and event-derived auto-binding paths below.
		gt, _ := pt.ability.(*GenericTriggered)
		if gt != nil {
			obj.interveningSourceFilter = gt.interveningSourceFilter
			obj.interveningCondition = gt.interveningCondition
		}
		if gt != nil && gt.IsModal() {
			ctrl := g.GetPlayer(pt.controller)
			modes := gt.Modes()
			labels := make([]string, len(modes))
			for i, m := range modes {
				labels[i] = m.Label
			}
			idx := 0
			if ctrl != nil {
				reason := "modal trigger"
				if c := g.FindCardAnywhere(pt.sourceID); c != nil {
					reason = c.Name()
				}
				idx = ctrl.ChooseMode(labels, reason)
				if idx < 0 || idx >= len(modes) {
					idx = 0
				}
			}
			chosen := modes[idx]
			obj.Effects = append(obj.Effects, chosen.Effects...)
			obj.ModeChoice = idx
			if len(chosen.Targets) > 0 {
				obj.TargetGroups = g.triggerTargetGroups(pt, chosen.Targets)
				obj.Targets = flattenTargetGroups(obj.TargetGroups)
				obj.TargetSpecs = expandedTargetGroups(chosen.Targets, obj.TargetGroups)
				obj.declaredTargets = true
			}
			obj.ModalTargets = make([][]uuid.UUID, len(modes))
			obj.ModalTargets[idx] = slices.Clone(obj.Targets)
			if slices.Contains(obj.Targets, uuid.Nil()) {
				continue
			}
			g.pushStack(obj)
			targetedObjects = append(targetedObjects, obj)
			continue
		}
		obj.Effects = append(obj.Effects, pt.ability.Effects()...)
		// CR 603.3d requires target choices before the trigger goes on the stack.
		if declared := pt.ability.Targets(); len(declared) > 0 {
			obj.TargetGroups = g.triggerTargetGroups(pt, declared)
			obj.Targets = flattenTargetGroups(obj.TargetGroups)
			if pt.event != nil && pt.event.Amount != 0 {
				if gt, ok := pt.ability.(*GenericTriggered); ok {
					switch gt.eventType {
					case EvtZoneChange:
						if pt.event.ToZone == ZoneBattlefield {
							obj.XValue = pt.event.Amount
						}
					case EvtDamageDealt:
						obj.EventAmount = pt.event.Amount
						obj.EventSourceID = pt.event.SourceID
					}
				}
			}
			obj.TargetSpecs = expandedTargetGroups(declared, obj.TargetGroups)
			obj.declaredTargets = true
			if slices.Contains(obj.Targets, uuid.Nil()) {
				continue
			}
			g.pushStack(obj)
			targetedObjects = append(targetedObjects, obj)
			continue
		}

		g.pushStack(obj)
	}
	// Keep each state trigger active before target events check its condition.
	for _, object := range targetedObjects {
		g.fireBecomesTargetEvents(object, true)
	}
	if len(g.triggers.Pending()) > 0 {
		g.PutTriggersOnStack()
	}
}

// chooseTriggerTargets prompts the trigger's controller to choose targets for
// each declared Target on the triggered ability. Returns the flat list of
// chosen UUIDs that becomes the StackObject's Targets.
//
// A required target without a legal candidate produces a uuid.Nil() placeholder.
// PutTriggersOnStack rejects that choice before it puts the ability on the stack.
func (g *Game) chooseTriggerTargets(pt *pendingTrigger, declared []Target) []uuid.UUID {
	controller := g.GetPlayer(pt.controller)
	sourceCard := g.FindCardAnywhere(pt.sourceID)
	var out []uuid.UUID
	for _, t := range declared {
		if pair, ok := t.(*randomActivePlayerExchangePairTarget); ok {
			out = append(out, pair.chooseForTrigger(pt.controller, sourceCard, g)...)
			continue
		}
		if random, ok := t.(*randomTarget); ok {
			chosen := g.chooseRandomTargets(pt.controller, sourceCard, random, 0)
			if len(chosen) == 0 && t.Min() > 0 {
				out = append(out, uuid.Nil())
			} else {
				out = append(out, chosen...)
			}
			continue
		}

		possible := PossibleTargets(t, pt.controller, sourceCard, g, TargetingContext{X: 0, XSpecified: true, TriggerEvent: pt.event})
		if len(possible) == 0 {
			if t.Min() > 0 {
				out = append(out, uuid.Nil())
			}
			continue
		}
		var chosen []uuid.UUID
		// Some targets specify that the *opponent* (not the trigger's
		// controller) chooses from the legal target set, e.g. Mausoleum
		// Turnkey ("of an opponent's choice"). Such targets implement the
		// OpponentChoosesTarget marker interface; we route the prompt to
		// the opposing player.
		chooser := controller
		if oct, ok := t.(interface{ OpponentChoosesTarget() bool }); ok && oct.OpponentChoosesTarget() {
			if opp := g.GetOpponent(pt.controller); opp != nil {
				chooser = opp
			}
		}
		if chooser != nil {
			chosen = chooser.ChooseTargets(possible, t.Min(), t.Max(), g)
		}
		if len(chosen) == 0 && t.Min() > 0 {
			chosen = possible[:1]
		}

		out = append(out, chosen...)
	}
	return out
}

func reverseTriggers(s []*pendingTrigger) {
	for i, j := 0, len(s)-1; i < j; i, j = i+1, j-1 {
		s[i], s[j] = s[j], s[i]
	}
}

// ResolveStack resolves all objects on the stack (simplified: no priority passing).
func (g *Game) ResolveStack() {
	if g.IsGameOver() {
		return
	}
	// Move any pending triggers to the stack first (e.g. from EvtCardDrawn during draw step)
	g.PutTriggersOnStack()
	for !g.IsGameOver() && !g.stack.IsEmpty() {
		g.ResolveTopOfStack()
	}
}

// zoneOfTarget reports the zone the given target id currently occupies, or
// ZoneAny if the id is a player or can't be located in any zone.
func (g *Game) zoneOfTarget(id uuid.UUID) Zone {
	if id == uuid.Nil() || g.GetPlayer(id) != nil {
		return ZoneAny
	}
	if g.FindPermanent(id) != nil {
		return ZoneBattlefield
	}
	if g.stack.FindBySourceID(id) != nil {
		return ZoneStack
	}
	for _, ec := range g.zones.exile {
		if ec.Card != nil && ec.Card.ID() == id {
			return ZoneExile
		}
	}
	for _, p := range g.players {
		for _, c := range p.Graveyard() {
			if c.ID() == id {
				return ZoneGraveyard
			}
		}
		for _, c := range p.Library() {
			if c.ID() == id {
				return ZoneLibrary
			}
		}
		for _, c := range p.Hand() {
			if c.ID() == id {
				return ZoneHand
			}
		}
		for _, c := range p.Ante() {
			if c.ID() == id {
				return ZoneAnte
			}
		}
	}
	return ZoneAny
}

// Used to track game-specific state before pushing object onto stack
func (g *Game) pushStack(obj *StackObject) {
	g.chooseRandomCounterDistribution(obj)
	// Track target zone when targeted, needed for CR 608.2b
	if obj.IsAbility && obj.SourceIncarnation == uuid.Nil() {
		if source := g.FindPermanent(obj.SourceID); source != nil {
			obj.SourceIncarnation = source.incarnationID
		}
	}
	if obj.rememberedZones == nil {
		obj.rememberedZones = make(map[uuid.UUID]Zone, len(obj.RememberedObjects))
		obj.rememberedIncarnations = make(map[uuid.UUID]uuid.UUID, len(obj.RememberedObjects))
		for _, id := range obj.RememberedObjects {
			obj.rememberedZones[id] = g.zoneOfTarget(id)
			if permanent := g.FindPermanent(id); permanent != nil {
				obj.rememberedIncarnations[id] = permanent.incarnationID
			}
		}
	}
	if obj.TargetZones == nil {
		obj.TargetZones = make(map[uuid.UUID]Zone, len(obj.Targets))
		obj.TargetIncarnations = make(map[uuid.UUID]uuid.UUID)
		for _, t := range obj.Targets {
			obj.TargetZones[t] = g.zoneOfTarget(t)
			if permanent := g.FindPermanent(t); permanent != nil {
				obj.TargetIncarnations[t] = permanent.incarnationID
			}
		}
	}

	g.stack.Push(obj)
}

// Check if target is still legal at resolution time. Used in stack responses and
// resolutions.
func (g *Game) isTargetStillLegal(targetID uuid.UUID, sourceCard *Card, controller uuid.UUID, expectedZone Zone, spec Target, ctx TargetingContext) bool {
	if g.GetPlayer(targetID) != nil {
		return true
	}
	// CR 608.2b: "A target that's no longer in the zone it was in when it was
	// targeted is illegal."
	if g.zoneOfTarget(targetID) != expectedZone {
		return false
	}
	if perm := g.FindPermanent(targetID); perm != nil {
		if !perm.CanBeTargetedBy(sourceCard, controller, g) {
			return false
		}
	}
	if spec != nil && !slices.Contains(PossibleTargets(spec, controller, sourceCard, g, ctx), targetID) {
		return false
	}
	return true
}

// ResolveStackObject resolves a single stack object.
func (g *Game) ResolveStackObject(obj *StackObject) {
	previousState := g.triggers.resolvingState
	g.triggers.resolvingState = obj.stateKey
	defer g.CheckStateBasedActions()
	defer func() {
		g.triggers.resolvingState = previousState
		g.CheckStateTriggers()
	}()
	if filter := obj.interveningSourceFilter; filter != nil {
		source := g.sourceForIncarnation(obj.SourceID, obj.SourceIncarnation)
		ctx := AbilityContext{SourceID: obj.SourceID, Controller: obj.Controller, sourceIncarnation: obj.SourceIncarnation}
		if !filter.Match(source, g, ctx) {
			return
		}
	}
	if cond := obj.interveningCondition; cond != nil {
		ec := NewEffectContext(g, obj.SourceID, obj.Controller, obj.Targets)
		ec.TargetGroups = cloneTargetGroups(obj.TargetGroups)
		ec.TriggerEvent = obj.TriggerEvent
		if !cond.Check(ec) {
			return
		}
	}

	// Check for fizzle: if the spell/ability has targets but all are now illegal,
	// it fails to resolve (MTG rule 608.2b)

	defer g.ClearSacrificed()
	defer g.resolution.SetColorOverride(obj.SourceID, obj.ColorOverride)()
	defer g.resolution.setResolvingSpell(obj)()

	// CR 608.2b: a spell/ability with target(s) fails to resolve only if ALL of
	// them are illegal at resolution. uuid.Nil() entries are positional
	// placeholders for target slots that had no legal candidate — not real
	// targets — so they never count as "has a target", and every slot is kept
	// in place (illegal ones nulled) so effects that read targets by index
	// (e.g. Hungry Flames) stay aligned.
	resolvedTargets := make([]uuid.UUID, len(obj.Targets))
	hasRealTarget := false
	anyLegal := false
	targeting := TargetingContext{X: obj.XValue, XSpecified: true, StackObjectID: obj.ID, TriggerEvent: obj.TriggerEvent}
	for i, t := range obj.Targets {
		if t != uuid.Nil() {
			hasRealTarget = true
			if incarnation, exists := obj.TargetIncarnations[t]; exists {
				permanent := g.FindPermanent(t)
				if permanent == nil || permanent.incarnationID != incarnation {
					continue
				}
			}
			var spec Target
			if i < len(obj.TargetSpecs) {
				spec = obj.TargetSpecs[i]
			}
			sourceCard := obj.Card
			if obj.TargetSource != nil {
				sourceCard = obj.TargetSource
			}
			if g.isTargetStillLegal(t, sourceCard, obj.Controller, obj.TargetZones[t], spec, targeting) {
				resolvedTargets[i] = t
				anyLegal = true
				continue
			}
		}
		resolvedTargets[i] = uuid.Nil()
	}

	if hasRealTarget && !anyLegal {
		g.cleanupSpell(obj)
		return
	}

	defer g.resolution.Begin(obj)()
	context := NewEffectContext(g, obj.SourceID, obj.Controller, resolvedTargets)
	context.TriggerEvent = obj.TriggerEvent
	context.RememberedObjects = slices.Clone(obj.RememberedObjects)
	for i, id := range context.RememberedObjects {
		if incarnation, ok := obj.rememberedIncarnations[id]; ok {
			permanent := g.FindPermanent(id)
			if permanent == nil || permanent.incarnationID != incarnation {
				context.RememberedObjects[i] = uuid.Nil()
				continue
			}
		}
		if zone, ok := obj.rememberedZones[id]; ok && zone != ZoneAny && g.zoneOfTarget(id) != zone {
			context.RememberedObjects[i] = uuid.Nil()
		}
	}
	if obj.TargetSource != nil {
		context.SourceCard = obj.TargetSource
	} else if obj.Card != nil {
		context.SourceCard = obj.Card
	}
	if context.SourcePerm != nil {
		context.SourceCard = context.SourcePerm.Card
	}
	context.XValue = obj.XValue
	if len(obj.ModalTargets) > 0 {
		context.ModesChosen = []int{obj.ModeChoice}
	}
	context.TargetGroups = resolvedTargetGroups(obj.TargetGroups, resolvedTargets)
	context.declaredTargets = obj.declaredTargets
	context.Vars = make(map[string]any)
	context.DamageDistribution = obj.DamageDistribution
	context.CounterDistribution = obj.CounterDistribution
	for _, eff := range obj.Effects {
		_ = eff.Apply(context)
		g.CheckStateTriggers()
	}
	g.resolution.ClearDistributions()

	// Copies of spells cease to exist as they resolve (CR 707.10) — no
	// graveyard, no battlefield, no exile. The effects already ran above.
	if obj.IsCopy {
		return
	}

	// If this was a spell (not an ability), put the card in the graveyard
	if obj.Card != nil && !obj.IsAbility {
		// Permanents go to the battlefield instead
		if obj.Card.HasType(TypeCreature) || obj.Card.HasType(TypeArtifact) || obj.Card.HasType(TypeEnchantment) || obj.Card.HasType(TypePlaneswalker) {
			perm := g.putOnBattlefield(obj.Card, obj.Controller, obj.ColorOverride, obj.SourceID, false,
				battlefieldEntryOptions{from: ZoneAny, castX: obj.XValue})
			if perm != nil {
				g.bindDamageSourceSpell(obj.ID, perm.incarnationID)
			}

			// Handle aura attachment (only for Aura subtype, not all enchantments)
			if perm != nil && obj.Card.HasType(TypeEnchantment) && len(obj.Targets) > 0 {
				if slices.Contains(obj.Card.SubTypes(), "Aura") {
					g.Attach(perm.ID(), obj.Targets[0])
				}
			}
			if perm != nil && obj.FlashSacrifice {
				g.RegisterDelayedTrigger(&DelayedTrigger{
					EventType:  EvtCleanup,
					TargetID:   perm.ID(),
					SourceID:   perm.ID(),
					Controller: obj.Controller,
					Effects:    []Effect{MoveObjects(RememberedObject(0), ZoneGraveyard, AsSacrificeBy(ObjectController(RememberedObject(0))))},
				})
			}
			return
		}

		if obj.BuybackPaid {
			owner := obj.Card.Owner()
			if owner == uuid.Nil() {
				owner = obj.Controller
			}
			if p := g.GetPlayer(owner); p != nil {
				p.AddToHand(obj.Card)
				return
			}
		}

		g.cleanupSpell(obj)
	}
}

// Move spell to graveyard/exile as appropriate. Used for resolving cast
// instants/sorceries and fizzled spells
func (g *Game) cleanupSpell(obj *StackObject) {
	// do nothing for non-spells
	if obj.Card == nil || obj.IsAbility {
		return
	}

	// Copies of spells cease to exist (CR 707.10) — no graveyard, no exile.
	if obj.IsCopy {
		return
	}

	owner := obj.Card.Owner()
	if owner == uuid.Nil() {
		owner = obj.Controller
	}
	if obj.ExileOnLeaveStack || g.IsCardMarkedExileInsteadOfGraveyard(obj.Card.ID()) {
		g.ExileCard(obj.Card, obj.Card.ID())
	} else {
		p := g.GetPlayer(owner)
		if p != nil {
			p.AddToGraveyard(obj.Card)
		}
	}
}

func (g *Game) validateActionTargets(controller uuid.UUID, sourceCard *Card, specs []Target, chosen []uuid.UUID, x int, label string) error {
	if len(specs) == 0 {
		return nil
	}
	offset := 0
	for i, spec := range specs {
		minimum, maximum := TargetBounds(spec, x)
		remainingRequired := 0
		for _, later := range specs[i+1:] {
			laterMinimum, _ := TargetBounds(later, x)
			remainingRequired += laterMinimum
		}
		available := max(0, len(chosen)-offset-remainingRequired)
		count := min(maximum, available)
		if count < minimum {
			return fmt.Errorf("not enough targets for %s", label)
		}
		possible := PossibleTargets(spec, controller, sourceCard, g, TargetingContext{X: x, XSpecified: true})
		seen := make(map[uuid.UUID]bool, count)
		for _, id := range chosen[offset : offset+count] {
			if seen[id] || !slices.Contains(possible, id) {
				return fmt.Errorf("invalid target for %s", label)
			}
			seen[id] = true
		}
		offset += count
	}
	if offset != len(chosen) {
		return fmt.Errorf("too many targets for %s", label)
	}
	return nil
}

func addActionManaCost(total *ManaCost, add ManaCost) {
	total.Generic += add.Generic
	total.Colorless += add.Colorless
	total.White += add.White
	total.Blue += add.Blue
	total.Black += add.Black
	total.Red += add.Red
	total.Green += add.Green
	total.Hybrid = append(total.Hybrid, add.Hybrid...)
	if add.HasX {
		total.HasX = true
		total.XCount += add.XCount
	}
}

func (g *Game) prepareActionCosts(costs []Cost, targets []uuid.UUID, x int) []Cost {
	ctx := actionCostContext{Targets: append([]uuid.UUID(nil), targets...), XValue: x}
	resolved := make([]Cost, 0, len(costs))
	var mana ManaCost
	for _, cost := range costs {
		if contextual, ok := cost.(contextualActionCost); ok {
			cost = contextual.resolveActionCost(ctx)
		}
		if payment, ok := cost.(*ManaCostPayment); ok {
			addActionManaCost(&mana, payment.MC)
			continue
		}
		resolved = append(resolved, cost)
	}
	if !mana.IsZero() || mana.HasX {
		resolved = append([]Cost{&ManaCostPayment{MC: mana}}, resolved...)
	}
	return resolved
}

func newStackObject(controller, sourceID uuid.UUID, card *Card, effects []Effect, targets []uuid.UUID, xValue int, isAbility bool) *StackObject {
	obj := &StackObject{
		ID:         uuid.New(),
		Card:       card,
		Controller: controller,
		SourceID:   sourceID,
		IsAbility:  isAbility,
		Targets:    targets,
		XValue:     xValue,
	}
	obj.Effects = append(obj.Effects, effects...)
	return obj
}

// CastSpellByName finds a card in player's hand, puts it on the stack.
func (g *Game) CastSpellByName(playerID uuid.UUID, name string, targets []uuid.UUID, xValues ...int) error {
	p := g.GetPlayer(playerID)
	if p == nil {
		return ErrPlayerNotFound
	}

	// Find card in hand
	var card *Card
	for _, c := range p.Hand() {
		if c.Name() == name {
			card = c
			break
		}
	}
	if card == nil {
		return fmt.Errorf("card %s not found in hand", name)
	}

	return g.castSpellCard(playerID, card, targets, nil, nil, xValues...)
}

func (g *Game) castSpellCard(playerID uuid.UUID, card *Card, targets []uuid.UUID, groups [][]uuid.UUID, mode *int, xValues ...int) error {

	// CR 307.1, 302.1, 303.1, 301.1 — sorcery-speed timing. Any spell that
	// is not an instant may be cast only during its controller's main phase,
	// when the stack is empty, and when that player is the active player
	// (i.e. could cast a sorcery).
	// CR 702.8 — Flash: "You may cast this spell any time you could cast an
	// instant." A card with Flash bypasses the sorcery-speed gate entirely.
	flashSacrifice := false
	if !card.HasType(TypeInstant) && !cardHasKeyword(card, Flash) && !g.effects.Rules.HasFlashGrant(g, playerID, card) {
		notSorceryTiming := !g.turns.Step().IsMainPhase() || g.ActivePlayerObj().PlayerID() != playerID || !g.stack.IsEmpty()
		if notSorceryTiming {
			if card.HasFlashSacrifice() {
				flashSacrifice = true
			} else {
				return ErrSorcerySpeed
			}
		}
	}

	// Check expansion block (City in a Bottle)
	if g.effects.Rules.IsCardExpansionBlocked(card.Name()) {
		return fmt.Errorf("can't cast %s: card is from a blocked expansion", card.Name())
	}
	// Check player-level cast prohibition (Angelic Arbiter, etc.)
	if g.effects.Rules.PlayerCantCastSpells(playerID) {
		return fmt.Errorf("can't cast %s: a continuous effect prevents this player from casting spells", card.Name())
	}
	if cond := card.CastCondition(); cond != nil {
		ec := NewEffectContext(g, card.ID(), playerID, targets)
		if !cond.Check(ec) {
			return fmt.Errorf("can't cast %s: casting condition not met", card.Name())
		}
	}
	// Determine X value
	xValue := 0
	if len(xValues) > 0 {
		xValue = xValues[0]
	}
	announcement := castStackObjectOptions{
		Card:         card,
		Controller:   playerID,
		Targets:      targets,
		TargetGroups: groups,
		Mode:         mode,
		XValue:       xValue,
		CastZone:     ZoneHand,
		SnapshotCast: true,
	}
	if err := g.prepareSpellAnnouncement(&announcement); err != nil {
		return err
	}
	payment, err := g.prepareSpellPaymentTransaction(spellPaymentSpec{
		Card:       card,
		Controller: playerID,
		Zone:       ZoneHand,
		Mana:       card.ManaCost(),
		Targets:    announcement.Targets,
		XValue:     xValue,
	})
	if err != nil {
		return fmt.Errorf("cannot pay total cost for %s: %w", card.Name(), err)
	}
	if err := payment.Commit(); err != nil {
		return err
	}

	// If an additional cost set g.resolution.X (e.g. sacrifice-capture-CMC), use it
	if !card.ManaCost().HasX && g.resolution.X() != 0 && xValue == 0 {
		announcement.XValue = g.resolution.X()
		g.resolution.SetX(0)
	}
	announcement.BuybackPaid = payment.buybackPaid
	announcement.FlashSacrifice = flashSacrifice

	_, err = g.pushCastSpellObject(announcement)
	return err
}

// CheckStateBasedActions checks and processes state-based actions.
func (g *Game) CheckStateBasedActions() {
	for {
		actions := false

		var toDestroy, toGraveyard []*Permanent
		for _, p := range g.zones.battlefield {
			deathtouchDamage := p.deathtouchDamage
			if deathtouchDamage {
				p.deathtouchDamage = false
			}
			if p.PhasedOut {
				continue
			}
			if p.HasType(TypeCreature) && p.CurrentToughness(g) <= 0 || p.HasType(TypePlaneswalker) && int(p.Counters[Loyalty]) <= 0 {
				toGraveyard = append(toGraveyard, p)
			} else if p.HasType(TypeCreature) && (deathtouchDamage || p.LethalDamage(g)) && !p.HasKeyword(Indestructible) {
				toDestroy = append(toDestroy, p)
			}
		}
		if len(toDestroy)+len(toGraveyard) > 0 {
			actions = true
			g.withZoneChangeBatch(func() {
				g.DestroyPermanents(toDestroy)
				for _, p := range toGraveyard {
					if current := g.FindPermanent(p.ID()); current != nil && current.incarnationID == p.incarnationID {
						g.PutPermanentIntoGraveyard(current)
					}
				}
			})
		}

		// MTG rule 704.5q: +1/+1 and -1/-1 counter annihilation
		for _, p := range g.zones.battlefield {
			if p.PhasedOut {
				continue
			}
			plus := p.Counters[P1P1]
			minus := p.Counters[M1M1]
			if plus > 0 && minus > 0 {
				remove := min(minus, plus)
				p = g.MutablePermanent(p.ID())
				if p == nil {
					continue
				}
				p.Counters[P1P1] -= remove
				p.Counters[M1M1] -= remove
				actions = true
			}
		}

		actions = g.checkAttachmentStateBasedActions() || actions

		// Sacrifice creatures that require a land type the controller doesn't have
		var toSacrifice []*Permanent
		for _, p := range g.zones.battlefield {
			var landSubtype string
			for _, a := range p.RuntimeAbilities {
				if sa, ok := a.(*SacrificeUnlessLandAbility); ok {
					landSubtype = sa.LandSubtype
					break
				}
			}
			if landSubtype == "" {
				continue
			}
			hasLand := false
			for _, other := range g.zones.battlefield {
				if other.ControllerID() == p.ControllerID() && other.HasSubType(landSubtype) {
					hasLand = true
					break
				}
			}
			if !hasLand {
				toSacrifice = append(toSacrifice, p)
				actions = true
			}
		}
		for _, p := range toSacrifice {
			g.DoSacrifice(p)
		}

		// Sacrifice creatures if controller controls a specific subtype (e.g. Goblins of the Flarg)
		var toSacrificeControls []*Permanent
		for _, p := range g.zones.battlefield {
			var forbidSubtype string
			for _, a := range p.RuntimeAbilities {
				if sa, ok := a.(*SacrificeIfControlsAbility); ok {
					forbidSubtype = sa.Subtype
					break
				}
			}
			if forbidSubtype == "" {
				continue
			}
			controlsForbid := false
			for _, other := range g.zones.battlefield {
				if other.ID() != p.ID() && other.ControllerID() == p.ControllerID() && other.HasSubType(forbidSubtype) {
					controlsForbid = true
					break
				}
			}
			if controlsForbid {
				toSacrificeControls = append(toSacrificeControls, p)
				actions = true
			}
		}
		for _, p := range toSacrificeControls {
			g.DoSacrifice(p)
		}

		// MTG rule 704.5j: Legend rule — if a player controls two or more legendary
		// permanents with the same name, they choose one and sacrifice the rest.
		var legendCounts map[uuid.UUID]map[string][]*Permanent // controller -> name -> perms
		for _, p := range g.zones.battlefield {
			if !p.PhasedOut && p.HasSuperType(SuperLegendary) {
				if legendCounts == nil {
					legendCounts = make(map[uuid.UUID]map[string][]*Permanent)
				}
				if legendCounts[p.ControllerID()] == nil {
					legendCounts[p.ControllerID()] = make(map[string][]*Permanent)
				}
				legendCounts[p.ControllerID()][p.Name()] = append(legendCounts[p.ControllerID()][p.Name()], p)
			}
		}
		for ctrlID, byName := range legendCounts {
			for _, perms := range byName {
				if len(perms) > 1 {
					player := g.GetPlayer(ctrlID)
					keep := player.ChoosePermanent(perms, "legend rule: keep one", g)
					for _, p := range perms {
						if p != keep {
							g.PutPermanentIntoGraveyard(p)
						}
					}
					actions = true
				}
			}
		}

		actions = g.checkWorldStateBasedAction() || actions

		// MTG rule 704.5c: player with 10 or more poison counters loses
		for _, p := range g.players {
			if p.PoisonCounters() >= 10 {
				p.SetLost()
			}
		}

		// MTG rule 704.5b: player who attempted to draw from empty library loses
		for _, p := range g.players {
			if p.DrewFromEmpty() {
				p.ClearDrewFromEmpty()
				p.SetLost()
			}
		}

		// MTG rule 704.5d / CR 111.7: a token in any zone other than the battlefield
		// ceases to exist. Token status lives on Permanent, so when a token permanent
		// leaves the battlefield its underlying Card is just a regular card — it is
		// skipped by DestroyPermanent/bounce rather than cleaned up here.

		if !actions {
			break
		}
	}

	if !g.IsGameOver() {
		g.PutTriggersOnStack()
	}
}

func (g *Game) checkAttachmentStateBasedActions() bool {
	var auras, detach []*Permanent
	for _, p := range g.zones.battlefield {
		if p.PhasedOut {
			continue
		}
		isAura := p.HasSubType("Aura")
		if !p.IsAttached() && !isAura {
			continue
		}
		if g.attachmentIsLegal(p, g.FindPermanent(p.AttachedTo)) {
			continue
		}
		if isAura {
			auras = append(auras, p)
		} else {
			detach = append(detach, p)
		}
	}
	for _, p := range detach {
		g.detach(p)
	}
	if len(auras) > 0 {
		g.withZoneChangeBatch(func() {
			for _, p := range auras {
				g.PutPermanentIntoGraveyard(p)
			}
		})
	} else if len(detach) > 0 {
		g.effects.Apply(g)
	}
	return len(auras)+len(detach) > 0
}

func (g *Game) checkWorldStateBasedAction() bool {
	var worlds []*Permanent
	var worldTime, newest uint64
	var keep *Permanent
	for _, p := range g.zones.battlefield {
		if p.PhasedOut {
			continue
		}
		g.zones.recordWorldType(p, &worldTime)
		if p.worldSince == 0 {
			continue
		}
		worlds = append(worlds, p)
		if p.worldSince > newest {
			newest, keep = p.worldSince, p
		} else if p.worldSince == newest {
			keep = nil
		}
	}
	if len(worlds) < 2 {
		return false
	}
	g.withZoneChangeBatch(func() {
		for _, p := range worlds {
			if p != keep {
				g.PutPermanentIntoGraveyard(p)
			}
		}
	})
	return true
}

// HasUntapStepRestriction reports whether an ability or continuous effect
// prevents this permanent from untapping during its controller's untap step.
func (g *Game) HasUntapStepRestriction(p *Permanent) bool {
	if p == nil || p.PhasedOut {
		return false
	}
	if p.HasAttr(AttrDoesNotUntap) {
		return true
	}
	for _, rule := range g.effects.Rules.untapRestrictions {
		if rule.filter.Match(p, g, rule.ability) {
			return true
		}
	}
	return false
}

// UntapPermanent untaps the given permanent unless it has a stun counter
// (CR 122.1g — "If a permanent with a stun counter would become untapped,
// remove a stun counter from it instead. It doesn't untap.") If the
// permanent has at least one stun counter, exactly one is removed and the
// permanent stays tapped; no EvtBecameUntapped fires. Otherwise, if the
// permanent is currently tapped it untaps and EvtBecameUntapped fires.
// Returns true if the permanent actually untapped.
func (g *Game) UntapPermanent(p *Permanent) bool {
	if !g.untapPermanentState(p) {
		return false
	}
	if len(g.effects.effects) > 0 {
		g.effects.Apply(g)
	}
	g.FireEvent(GameEvent{Type: EvtBecameUntapped, SourceID: p.ID()})
	return true
}

func (g *Game) untapPermanentState(p *Permanent) bool {
	if p == nil {
		return false
	}
	p = g.MutablePermanent(p.ID())
	if p == nil {
		return false
	}
	if p.Counters[Stun] > 0 {
		p.RemoveCounter(Stun, 1)
		return false
	}
	if !p.Tapped {
		return false
	}
	p.Tapped = false
	return true
}

// SkipNextUntap causes the specific battlefield object to skip its next untap
// attempt during its then-controller's untap step.
func (g *Game) SkipNextUntap(permanentID uuid.UUID) {
	if g.FindPermanent(permanentID) == nil {
		return
	}
	g.turns.SkipNextUntap(permanentID)
}

func (g *Game) doUntap() {
	active := g.ActivePlayerObj()
	activeID := active.PlayerID()
	// Island Sanctuary: clear protection at the start of the player's turn
	g.effects.Rules.ClearSanctuary(activeID)

	// CR 502.1 / 702.26a: phasing occurs before untapping.
	g.doPhasing(activeID)

	// Snapshot the active player's untapped land count before the untap loop
	// runs (CR 502.1 happens at the very start of the turn). Power Surge and
	// similar effects read this at upkeep.
	count := 0
	for _, p := range g.zones.battlefield {
		if !p.PhasedOut && p.ControllerID() == activeID && p.HasType(TypeLand) && !p.Tapped {
			count++
		}
	}
	g.trackers.Turn.SetUntappedLandsAtTurnStart(activeID, count)

	landUntapLimit := g.effects.Rules.LandUntapMax
	landsUntapped := 0
	artifactUntapLimit := g.effects.Rules.ArtifactUntapMax
	artifactsUntapped := 0
	creatureUntapLimit := g.effects.Rules.CreatureUntapMax
	creaturesUntapped := 0

	// Check the restrictions before any permanent untaps (CR 502.3).
	var restricted []bool
	if len(g.effects.Rules.untapRestrictions) > 0 {
		restricted = make([]bool, len(g.zones.battlefield))
		for i, p := range g.zones.battlefield {
			restricted[i] = p.Tapped && p.ControllerID() == activeID && g.HasUntapStepRestriction(p)
		}
	}

	var untapped []uuid.UUID
	untap := func(p *Permanent) bool {
		if !p.Tapped || g.turns.ConsumeSkipNextUntap(p.ID()) || !g.untapPermanentState(p) {
			return false
		}
		untapped = append(untapped, p.ID())
		return true
	}

	for i, p := range g.zones.battlefield {
		if p.PhasedOut {
			continue
		}
		if p.ControllerID() == activeID {
			if p.HasAttr(AttrDoesNotUntap) || (i < len(restricted) && restricted[i]) {
				// Does not untap — skip
			} else if p.Tapped && p.HasAttr(AttrMayNotUntap) {
				// Player may choose not to untap, but only when staying tapped
				// still maintains a continuous effect on a target that remains
				// on the battlefield. Once that target is gone (e.g. Tawnos's
				// Weaponry's boosted creature or Phyrexian Gremlins' tapped
				// artifact left play), there is nothing left to maintain, so
				// untap automatically instead of asking.
				hasTapEffect, targetLives := g.effects.SourceTapMaintainedStatus(g, p.ID())
				autoUntap := hasTapEffect && !targetLives
				if !autoUntap && !active.ChooseMayAbility("untap "+p.Name()) {
					continue
				}
				untap(p)
			} else if p.HasType(TypeLand) && landUntapLimit >= 0 {
				// Land with untap limit in effect
				if landsUntapped < landUntapLimit && untap(p) {
					landsUntapped++
				}
			} else if p.HasType(TypeArtifact) && !p.HasType(TypeLand) && artifactUntapLimit >= 0 {
				// Artifact (non-land) with untap limit in effect (Damping Field)
				if artifactsUntapped < artifactUntapLimit && untap(p) {
					artifactsUntapped++
				}
			} else if p.HasType(TypeCreature) && creatureUntapLimit >= 0 {
				// Creature with untap limit in effect (Smoke)
				if creaturesUntapped < creatureUntapLimit && untap(p) {
					creaturesUntapped++
				}
			} else {
				untap(p)
			}
			if mp := g.MutablePermanent(p.ID()); mp != nil {
				mp.RevokeBaseAttr(AttrSummonSick)
			}
		}
	}
	// Triggers must see the state after all eligible permanents untap.
	if len(untapped) > 0 && len(g.effects.effects) > 0 {
		g.effects.Apply(g)
	}
	for _, id := range untapped {
		g.FireEvent(GameEvent{Type: EvtBecameUntapped, SourceID: id})
	}
	g.trackers.Turn.ResetLandsPlayed()
}

func (g *Game) doPhasing(activeID uuid.UUID) {
	var toPhaseOut []uuid.UUID
	var toPhaseIn []uuid.UUID
	phaseInSet := make(map[uuid.UUID]bool)
	for _, p := range g.zones.battlefield {
		if p.PhasedOut {
			if !p.PhasedOutIndirectly && p.ControllerID() == activeID {
				toPhaseIn = append(toPhaseIn, p.ID())
				phaseInSet[p.ID()] = true
			}
			continue
		}
		if p.ControllerID() == activeID && p.HasKeyword(Phasing) {
			toPhaseOut = append(toPhaseOut, p.ID())
		}
	}
	if len(phaseInSet) > 0 {
		for _, p := range g.zones.battlefield {
			if p.PhasedOut && p.PhasedOutIndirectly && phaseInSet[p.AttachedTo] {
				toPhaseIn = append(toPhaseIn, p.ID())
			}
		}
	}
	for _, id := range toPhaseOut {
		g.PhaseOut(id)
	}
	if len(toPhaseIn) > 0 {
		g.PhaseIn(toPhaseIn)
	}
	if len(toPhaseOut) > 0 || len(toPhaseIn) > 0 {
		g.effects.Apply(g)
	}
}

// TODO this should "tell" turn to do upkeep actions and give turn a list of actions to do
// this should iterate over permanents & cards in the game and ask if they have upkeep actions to do
// What the fuck is this method doing here? Why isn't it part of Turn or similar?
func (g *Game) doUpkeepActions() {
	active := g.ActivePlayerObj()

	g.FireEvent(GameEvent{
		Type:     EvtUpkeep,
		PlayerID: active.PlayerID(),
	})
	g.PutTriggersOnStack()
}

func (g *Game) doDrawActions() {
	active := g.ActivePlayerObj()

	g.FireEvent(GameEvent{
		Type:     EvtDrawStep,
		PlayerID: active.PlayerID(),
	})

	// Draw for turn
	// Run through replacement pipeline (skip draw, Aladdin's Lamp, etc.)
	action := NewDrawCardAction(uuid.Nil(), active.PlayerID(), true)
	result := g.effects.ApplyReplacements(action, g)
	if result == nil {
		return // draw was replaced (skip draw, Aladdin's Lamp, etc.)
	}
	g.drawCardRaw(active)

	g.PutTriggersOnStack()
}

// applyDrawReplacement handles Aladdin's Lamp draw replacement.
// Look at top X cards, choose one, put rest on bottom randomly, draw the chosen card.
func (g *Game) applyDrawReplacement(p Player, count int) {
	lib := p.Library()
	if count > len(lib) {
		count = len(lib)
	}
	if count == 0 {
		return
	}
	candidates := make([]*Card, count)
	copy(candidates, lib[:count])
	chosen := p.ChooseCardFromLibrary(candidates, "choose card from Aladdin's Lamp", g)
	if chosen == nil {
		chosen = candidates[0]
	}
	var rest []*Card
	for _, c := range candidates {
		if c.ID() != chosen.ID() {
			rest = append(rest, c)
		}
	}
	g.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	newLib := make([]*Card, 1, 1+len(lib)-count+len(rest))
	newLib[0] = chosen
	newLib = append(newLib, lib[count:]...)
	newLib = append(newLib, rest...)
	p.SetLibrary(newLib)
	g.drawCardRaw(p)
}

// 1. Rule 508.1: First, the active player declares attackers.
// 2. Rule 508.2: Second, the active player gets priority.
func (g *Game) doDeclareAttackers() {
	active := g.ActivePlayerObj()
	attackerIDs := active.DeclareAttackers(g)
	defender := g.NonActivePlayerObj()

	// Auto-add creatures with MustAttack keyword (from Nettling Imp, etc.)
	declared := make(map[uuid.UUID]bool)
	for _, id := range attackerIDs {
		declared[id] = true
	}
	for _, p := range g.zones.battlefield {
		if p.ControllerID() == active.PlayerID() && p.HasAttr(AttrMustAttack) && !declared[p.ID()] {
			if p.CanDeclareAsAttacker(g) {
				attackerIDs = append(attackerIDs, p.ID())
			}
		}
	}

	for _, id := range attackerIDs {
		atk := g.FindPermanent(id)
		if atk == nil {
			continue
		}
		if !atk.CanDeclareAsAttacker(g) {
			continue
		}
		// Island Sanctuary: only flying or islandwalk creatures can attack
		if g.effects.Rules.IsSanctuaryActive(defender.PlayerID()) {
			if !atk.HasKeyword(Flying) && !atk.HasKeyword(Islandwalk) {
				continue
			}
		}

		// Attack costs (CR 508.1e): declined or unpayable means not declared.
		if !g.PayAttackCosts(atk, active.PlayerID(), true) {
			continue
		}

		// Tap attacker (unless vigilance)
		if !atk.HasKeyword(Vigilance) {
			g.TapPermanent(atk)
		}

		g.combat.AddAttacker(id, defender.PlayerID())
		g.trackers.Turn.RecordAttacked(id)
		g.FireEvent(GameEvent{
			Type:     EvtDeclaredAttacker,
			SourceID: id,
			PlayerID: active.PlayerID(),
			TargetID: defender.PlayerID(),
		})
	}

	// Form attacking bands if the player has scripted them.
	if bf, ok := active.(BandFormer); ok {
		for _, band := range bf.GetBandFormations(g.turns.Turn(), g) {
			if g.isValidBand(band) {
				g.combat.AddBand(band)
			}
		}
	}

	// CR 506.5 — snapshot "attacks alone" once all attackers have been
	// declared this step.
	g.combat.SnapshotAttackedAlone()

	// CR 506.4 / 603.6e: once-per-combat "whenever one or more creatures
	// attack" trigger. Fired only if at least one creature was declared as
	// an attacker. evt.Amount carries the attacker count.
	if len(g.combat.Groups) > 0 {
		g.FireEvent(GameEvent{
			Type:     EvtAttackersDeclared,
			PlayerID: active.PlayerID(),
			Amount:   len(g.combat.Groups),
		})
	}

	g.ResolveStack()
}

// AttackedDuringLastTurn reports whether the given creature attacked during playerID's most recent turn.
func (g *Game) AttackedDuringLastTurn(playerID, permID uuid.UUID) bool {
	if m := g.trackers.Turn.AttackedLastTurn(playerID); m != nil {
		return m[permID]
	}
	return false
}

// isValidBand checks that a slice of attacker IDs meets banding requirements:
// all must be currently attacking, at least one must have banding, and at most
// one may lack banding.
func (g *Game) isValidBand(memberIDs []uuid.UUID) bool {
	if len(memberIDs) < 2 {
		return false
	}
	bandingCount := 0
	nonBandingCount := 0
	for _, id := range memberIDs {
		perm := g.FindPermanent(id)
		if perm == nil || !g.combat.IsAttacking(id) {
			return false
		}
		if perm.HasKeyword(Banding) {
			bandingCount++
		} else {
			nonBandingCount++
		}
	}
	return bandingCount >= 1 && nonBandingCount <= 1
}

func (g *Game) doDeclareBlockers() {
	nonActive := g.NonActivePlayerObj()
	assignments := nonActive.DeclareBlockers(g)
	if assignments == nil {
		// Even with no scripted blockers, we may need to enforce
		// CR 509.1c "must be blocked if able" before firing the event.
		g.enforceMustBeBlockedIfAble(nonActive.PlayerID())
		g.combat.SnapshotBlockedAlone()
		g.FireEvent(GameEvent{
			Type:     EvtBlockersDecl,
			PlayerID: nonActive.PlayerID(),
		})
		return
	}

	// Check for Lure: if any attacker has MustBeBlocked, redirect all blocks to it
	var luredAttackerID uuid.UUID
	for _, group := range g.combat.Groups {
		atk := g.FindPermanent(group.AttackerID)
		if atk != nil && atk.HasKeyword(MustBeBlocked) {
			luredAttackerID = group.AttackerID
			break
		}
	}

	blockerCount := make(map[uuid.UUID]int) // how many attackers each blocker is assigned to
	for _, ba := range assignments {
		blocker := g.FindPermanent(ba.BlockerID)
		attackerID := ba.AttackerID
		// If there's a Lure creature, redirect all blocks to it
		if luredAttackerID != uuid.Nil() {
			attackerID = luredAttackerID
		}
		attacker := g.FindPermanent(attackerID)
		if blocker == nil || attacker == nil {
			continue
		}
		if !blocker.CanDeclareAsBlocker(g) {
			continue
		}
		if !CanBlock(blocker, attacker, g) {
			continue
		}
		// Landwalk: if attacker has landwalk and defender controls matching land, can't be blocked
		if HasLandwalkEvasion(attacker, nonActive.PlayerID(), g) {
			continue
		}
		if attacker.HasAttr(AttrCantBeBlockedByMoreThanOne) {
			alreadyBlocked := false
			for _, group := range g.combat.Groups {
				if group.AttackerID == attackerID && len(group.BlockerIDs) >= 1 {
					alreadyBlocked = true
					break
				}
			}
			if alreadyBlocked {
				continue
			}
		}
		// Check multi-block limit: normally a creature can only block one attacker
		maxBlocks := 1
		if blocker.HasKeyword(CanBlockAny) {
			maxBlocks = 999
		} else if blocker.HasKeyword(CanBlockAdditional) {
			maxBlocks = 2
		}
		if blockerCount[ba.BlockerID] >= maxBlocks {
			continue
		}
		firstForBlocker := blockerCount[ba.BlockerID] == 0
		blockerCount[ba.BlockerID]++
		g.combat.AddBlocker(ba.BlockerID, attackerID)
		g.trackers.Turn.RecordBlocked(ba.BlockerID, attackerID)
		// CR 509.3a — Flag=true marks the once-per-combat "Whenever ~ blocks"
		// firing for this blocker; subsequent attackers fire with Flag=false
		// for "blocks a creature" per-pair triggers only.
		g.FireEvent(GameEvent{
			Type:     EvtDeclaredBlocker,
			SourceID: ba.BlockerID,
			TargetID: attackerID,
			PlayerID: nonActive.PlayerID(),
			Flag:     firstForBlocker,
		})
	}

	// Enforce minimum-blocker restrictions (CR 509.1b — Goblin Goon style):
	// if an attacker requires N+ blockers and fewer than N are declared,
	// none of them are legal blockers. Remove them all.
	g.enforceMinimumBlockers()

	// Enforce CR 509.1c "must be blocked if able": for every attacker with
	// AttrMustBeBlockedIfAble, if no blocker has been declared and at least
	// one creature controlled by the defender could legally block it, force
	// one such creature into the block.
	g.enforceMustBeBlockedIfAble(nonActive.PlayerID())

	// CR 506.5 — snapshot "blocks alone" once all blockers have been
	// declared this step.
	g.combat.SnapshotBlockedAlone()

	// Fire EvtBlockersDecl once after all blockers are assigned
	g.FireEvent(GameEvent{
		Type:     EvtBlockersDecl,
		PlayerID: nonActive.PlayerID(),
	})
}

// enforceMinimumBlockers removes blockers from groups whose attacker has a
// minimum-blocker requirement (e.g. Goblin Goon "can't be blocked except by
// three or more creatures") that isn't met.
func (g *Game) enforceMinimumBlockers() {
	for _, group := range g.combat.Groups {
		minN := g.effects.MinBlockers(group.AttackerID)
		if minN <= 0 {
			continue
		}
		if len(group.BlockerIDs) >= minN {
			continue
		}
		// Insufficient blockers — none of them are legal. Drop them all,
		// and reset the Blocked flag so the attacker is treated as unblocked
		// for damage assignment (CR 509.1b — those creatures aren't legal
		// blockers, so the attacker was never legally blocked).
		dropped := group.BlockerIDs
		group.BlockerIDs = nil
		group.Blocked = false
		group.soleBlockerWhenBlocked = uuid.Nil()
		for _, bid := range dropped {
			// Also clean up the per-turn blocked tracking for this attacker.
			g.trackers.Turn.RemoveBlockedAttacker(bid, group.AttackerID)
		}
	}
}

// enforceMustBeBlockedIfAble implements CR 509.1c: for each attacker with
// AttrMustBeBlockedIfAble, if no blocker is currently declared, force one
// legal blocker controlled by defenderID into the block. Picks the first
// untapped creature that passes CanBlock; ignores creatures already maxed-out
// on blocks.
func (g *Game) enforceMustBeBlockedIfAble(defenderID uuid.UUID) {
	for _, group := range g.combat.Groups {
		atk := g.FindPermanent(group.AttackerID)
		if atk == nil || !atk.HasAttr(AttrMustBeBlockedIfAble) {
			continue
		}
		if len(group.BlockerIDs) > 0 {
			continue
		}
		minN := max(g.effects.MinBlockers(group.AttackerID), 1)
		// Find legal blockers controlled by the defender.
		var candidates []*Permanent
		for _, p := range g.zones.battlefield {
			if p.ControllerID() != defenderID {
				continue
			}
			if !p.CanDeclareAsBlocker(g) {
				continue
			}
			if !CanBlock(p, atk, g) {
				continue
			}
			if HasLandwalkEvasion(atk, defenderID, g) {
				continue
			}
			candidates = append(candidates, p)
		}
		if len(candidates) < minN {
			continue
		}
		for i := 0; i < minN && i < len(candidates); i++ {
			b := candidates[i]
			g.combat.AddBlocker(b.ID(), atk.ID())
			g.trackers.Turn.RecordBlocked(b.ID(), atk.ID())
			g.FireEvent(GameEvent{
				Type:     EvtDeclaredBlocker,
				SourceID: b.ID(),
				TargetID: atk.ID(),
				PlayerID: defenderID,
				Flag:     true,
			})
		}
	}
}

// doCleanupActions performs cleanup housekeeping and places any triggers on the stack.
// Returns true if triggers were placed on the stack (requiring priority + another cleanup).
func (g *Game) doCleanupActions() bool {
	active := g.ActivePlayerObj()
	g.FireEvent(GameEvent{
		Type:     EvtCleanup,
		PlayerID: active.PlayerID(),
	})
	// Hand size discard: active player discards down to max hand size (CR 514.1)
	p := active
	maxHS := g.effects.Rules.MaxHandSize(p.PlayerID())
	for maxHS >= 0 && len(p.Hand()) > maxHS {
		chosen := p.ChooseCardsFromHand(1, "discard to hand size", g)
		if len(chosen) == 0 {
			break
		}
		g.PlayerDiscard(p, chosen[0].ID())
	}
	// Clear damage from all creatures
	for _, p := range g.zones.battlefield {
		if p.Damage == 0 {
			continue
		}
		p = g.MutablePermanent(p.ID())
		if p == nil {
			continue
		}
		p.Damage = 0
	}
	// Clear mana pools
	for _, p := range g.players {
		p.ManaPool().Clear()
	}
	// Remove end-of-turn effects and clear turn-scoped state
	g.effects.RemoveEndOfTurn()
	g.effects.Apply(g)
	g.effects.ClearReplacementsEndOfTurn()
	g.zones.ClearEndOfTurn()
	g.damage.ClearEndOfTurn()
	g.effects.Rules.ClearEndOfTurn()
	// Clear non-persistent delayed triggers (they only last "this turn")
	g.triggers.ClearEndOfTurn()
	g.trackers.Turn.ResetForNewTurn(active.PlayerID())
	clear(g.abilityActivations)
	// Clear last-drawn-card tracking for all players
	for _, p := range g.players {
		p.ClearLastDrawnCard()
	}
	for _, p := range g.zones.battlefield {
		// Clear activation tracking (Charge counters used for per-turn counts)
		p.Counters[Charge] = 0
	}
	// MTG 514.3a: if triggers fire during cleanup, put them on stack
	g.PutTriggersOnStack()
	return !g.stack.IsEmpty()
}

// Run executes the game until the stop condition.
func (g *Game) Run(stopTurn int, stopStep PhaseStep, maxTurns int) {
	for g.turns.Turn() <= maxTurns {
		// Turn-skip (CR 500.11): if the active player's next turn is
		// marked as skipped, consume the skip and advance past this turn
		// without running any steps.
		activeID := g.ActivePlayerObj().PlayerID()
		if g.turns.ConsumeTurnSkip(activeID) {
			// Fall through to the extra-turn / next-player logic below.
		} else if g.RunTurn(stopTurn, stopStep) {
			return
		}
		// Check for extra turns
		if extraPlayerID, ok := g.turns.PopExtraTurn(); ok {
			// Find the player index
			for i, p := range g.players {
				if p.PlayerID() == extraPlayerID {
					g.turns.SetActivePlayerIndex(i)
					break
				}
			}
		} else {
			// Next turn: swap active player
			g.turns.SetActivePlayerIndex((g.turns.ActivePlayerIndex() + 1) % len(g.players))
		}
		g.turns.IncrementTurn()
	}
}

// MaxLandPlays returns the maximum number of lands that can be played this turn.
func (g *Game) MaxLandPlays() int {
	limit := 1
	if g.effects.Rules.UnlimitedLandPlays {
		limit = 999
	}
	activeID := g.ActivePlayerObj().PlayerID()
	limit += g.trackers.Turn.ExtraLandPlays(activeID)
	limit += g.effects.Rules.AdditionalLandPlays(activeID)
	return limit
}

// GrantExtraLandPlay increases the active player's land-play allowance by n
// for the current turn. Cumulative across multiple grants. Reset alongside
// landsPlayedThisTurn during the cleanup step. Implements the rules-modifier
// half of Explore / Walking Atlas / Azusa-style effects.
func (g *Game) GrantExtraLandPlay(playerID uuid.UUID, n int) {
	if n <= 0 {
		return
	}
	g.trackers.Turn.AddExtraLandPlays(playerID, n)
}

// ExtraLandPlaysGrantedThisTurn returns the cumulative additional land-play
// allowance granted to the player this turn (not including the base 1).
func (g *Game) ExtraLandPlaysGrantedThisTurn(playerID uuid.UUID) int {
	return g.trackers.Turn.ExtraLandPlays(playerID)
}

// AddRevealedTopCardEffect marks playerID as playing with the top card of
// their library revealed for this Apply() cycle (Future Sight, Oracle of
// Mul Daya, Magus of the Future). Card implementations should normally
// register the RevealTopCardOfLibrary continuous effect via
// WithStaticAbility; this method is the direct entry point for callers
// (UI, AI) and tests that need to set the flag explicitly.
func (g *Game) AddRevealedTopCardEffect(playerID uuid.UUID) {
	g.effects.Rules.AddRevealedTopCard(playerID)
}

// IsTopCardRevealed reports whether the given player is currently playing
// with the top card of their library revealed.
func (g *Game) IsTopCardRevealed(playerID uuid.UUID) bool {
	return g.effects.Rules.IsTopCardRevealed(playerID)
}

// AddPlayLandsFromZone permits playerID to play lands from the given zone
// (in addition to their hand) for this Apply() cycle. Used by Oracle of
// Mul Daya and similar cards via PlayLandsFromTopOfLibrary.
func (g *Game) AddPlayLandsFromZone(playerID uuid.UUID, zone Zone) {
	g.effects.Rules.AddPlayLandsFromZone(playerID, zone)
}

// CanPlayLandsFromZone reports whether playerID may currently play lands
// from the given zone.
func (g *Game) CanPlayLandsFromZone(playerID uuid.UUID, zone Zone) bool {
	return g.effects.Rules.CanPlayLandsFromZone(playerID, zone)
}

// AddAdditionalLandPlay registers a static-ability per-cycle additional
// land-play allowance for the player. Re-registered each Apply() cycle by
// the source's continuous effect, so it auto-clears when the source
// leaves the battlefield (Azusa, Oracle of Mul Daya, Exploration).
func (g *Game) AddAdditionalLandPlay(playerID uuid.UUID, n int) {
	g.effects.Rules.AddAdditionalLandPlay(playerID, n)
}

// playLandCore moves a land from a player's hand (or, with an active
// AddPlayLandsFromZone(ZoneLibrary) grant, from the top of their library)
// to the battlefield and fires landfall triggers, but does NOT resolve the
// stack. Callers are responsible for draining the stack (via ResolveStack
// or RunPriorityRound).
func (g *Game) playLandCore(playerID, cardID uuid.UUID) error {
	if g.effects.Rules.CantPlayLands() {
		return fmt.Errorf("players can't play lands")
	}
	if !g.turns.Step().IsMainPhase() {
		return fmt.Errorf("can only play lands during a main phase")
	}
	if g.ActivePlayerObj().PlayerID() != playerID {
		return fmt.Errorf("only the active player can play a land")
	}
	if g.trackers.Turn.LandsPlayed() >= g.MaxLandPlays() {
		return fmt.Errorf("already played a land this turn")
	}

	p := g.GetPlayer(playerID)
	if p == nil {
		return ErrPlayerNotFound
	}

	card, ok := p.RemoveFromHand(cardID)
	fromZone := ZoneHand
	if !ok {
		// Try the top of library if the player has a grant for that zone.
		if g.effects.Rules.CanPlayLandsFromZone(playerID, ZoneLibrary) {
			lib := p.Library()
			if len(lib) > 0 && lib[0].ID() == cardID {
				card = lib[0]
				p.SetLibrary(lib[1:])
				ok = true
				fromZone = ZoneLibrary
			}
		}
	}
	if !ok {
		return ErrCardNotInHand
	}
	if !card.HasType(TypeLand) {
		if fromZone == ZoneLibrary {
			// Restore to top of library.
			p.SetLibrary(append([]*Card{card}, p.Library()...))
		} else {
			p.AddToHand(card)
		}
		return fmt.Errorf("card is not a land")
	}
	// Check expansion block (City in a Bottle)
	if g.effects.Rules.IsCardExpansionBlocked(card.Name()) {
		if fromZone == ZoneLibrary {
			p.SetLibrary(append([]*Card{card}, p.Library()...))
		} else {
			p.AddToHand(card)
		}
		return fmt.Errorf("can't play %s: card is from a blocked expansion", card.Name())
	}

	g.PutOnBattlefield(card, playerID)
	g.trackers.Turn.RecordLandPlayed()

	g.FireEvent(GameEvent{
		Type:     EvtLandPlayed,
		SourceID: card.ID(),
		PlayerID: playerID,
		Amount:   g.trackers.Turn.LandsPlayed(), // which land number this was
	})
	g.PutTriggersOnStack()

	return nil
}

// PlayLand moves a land from a player's hand to the battlefield.
func (g *Game) PlayLand(playerID, cardID uuid.UUID) error {
	if err := g.playLandCore(playerID, cardID); err != nil {
		return err
	}
	g.ResolveStack()
	return nil
}

// TapForMana taps a permanent for mana using its first mana ability.
// Equivalent to TapForManaWithColor with no color preference. Recognizes both
// *ManaAbility (built via WithManaAbility/WithMultiManaAbility) and
// *SimpleActivatedAbility whose only cost is tapping and whose effects are
// mana-producing (built via WithActivatedAbility(AddMana(...), Tap())
// — e.g. Mana Vault).
func (g *Game) TapForMana(playerID, permanentID uuid.UUID) error {
	return g.mana.TapForMana(g, playerID, permanentID, Colorless)
}

func (g *Game) TapForManaWithColor(playerID, permanentID uuid.UUID, preferredColor Color) error {
	return g.mana.TapForMana(g, playerID, permanentID, preferredColor)
}

// productionsMatchColor reports whether the production list can satisfy a
// request for preferredColor. A specific-color production matches its color;
// an AnyColor production matches every color request.
func productionsMatchColor(productions []ManaProduction, preferredColor Color) bool {
	for _, p := range productions {
		if p.Color == preferredColor || p.Color == AnyColor {
			return true
		}
	}
	return false
}

// abilityManaProductions returns the mana productions for an ability that acts
// as a tap-for-mana mana source, or nil if the ability is not such a source.
// Recognizes both *ManaAbility and *SimpleActivatedAbility whose only cost is
// tapping and whose effects all produce mana (AddMana / AddAnyMana).
func abilityManaProductions(a Ability, g GameReader, sourceID uuid.UUID) []ManaProduction {
	if a.Type() != AbilityMana {
		return nil
	}
	producer, ok := UnwrapAbility(a).(ManaProducer)
	if !ok {
		return nil
	}
	profile := producer.ManaProfile(g, sourceID)
	if len(profile.Costs) != 1 {
		return nil
	}
	if _, ok := profile.Costs[0].(*tap); !ok {
		return nil
	}
	return profile.Productions
}

// manaSourceInfo describes one untapped permanent and each exact mana ability
// it can currently activate. Colors is the union used only by preservation
// scoring; payment planning operates on Abilities without merging their output.
type manaSourceInfo struct {
	PermanentID uuid.UUID
	Colors      []Color
	Abilities   []manaSourceAbility
	Bonuses     []ManaBonusColor
}

// AutoTapHint informs the smart auto-tap algorithm about the action being paid
// for. Callers pass a hint so the algorithm can deprioritize tapping the
// permanent that is activating an ability and weight color preferences by
// other spells the player still wants to cast.
type AutoTapHint struct {
	// ReservedSources lists permanents that the surrounding action must keep
	// untapped while mana is produced. Attack declarations use this for chosen
	// attackers; multi-source total costs may reserve more than one permanent.
	ReservedSources []uuid.UUID
	// ActivationSource is the permanent whose activated ability is being paid
	// for (zero UUID if not applicable, e.g. when casting a spell). Sources
	// matching this id are penalized so we only tap them as a last resort.
	ActivationSource uuid.UUID
	// ActivationTapsSource is true when the ability being activated includes
	// a {T} cost on its source. In that case the source will be tapped during
	// cost payment anyway, so it must be hard-excluded from auto-tap to avoid
	// a "source already tapped" failure later.
	ActivationTapsSource bool
	// CastingCard is the card currently being cast (zero UUID if not casting).
	// Its colored pips are excluded from the hand-demand calculation so we
	// don't count the cost we're paying for against itself.
	CastingCard uuid.UUID
}

var manaPoolColors = [...]Color{White, Blue, Black, Red, Green, Colorless}

// AutoTapForCost taps untapped lands/mana sources to pay a mana cost,
// accounting for mana already in the player's pool.
func (g *Game) AutoTapForCost(playerID uuid.UUID, mc ManaCost) error {
	return g.mana.AutoTapForCost(g, playerID, mc, AutoTapHint{}, nil)
}

// AutoTapForCostWithHint taps untapped lands/mana sources to pay a mana cost with a hint.
func (g *Game) AutoTapForCostWithHint(playerID uuid.UUID, mc ManaCost, hint AutoTapHint) error {
	return g.mana.AutoTapForCost(g, playerID, mc, hint, nil)
}

func (g *Game) HypotheticalMana(playerID uuid.UUID) int {
	return g.mana.HypotheticalMana(g, playerID)
}

func (g *Game) CanAfford(playerID uuid.UUID, mc ManaCost, spellCtx *SpellPaymentContext) bool {
	return g.mana.CanAfford(g, playerID, mc, spellCtx)
}

func (g *Game) MaxXValue(playerID uuid.UUID, mc ManaCost, spellCtx *SpellPaymentContext) int {
	return g.mana.MaxXValue(g, playerID, mc, spellCtx)
}

// ActivatableInfo describes an activated ability on a permanent that can currently be used.
type ActivatableInfo struct {
	PermanentID   uuid.UUID
	PermanentName string
	AbilityIndex  int
	Description   string
}

// GetCastableSpells returns cards in a player's hand they can currently cast.
func (g *Game) GetCastableSpells(playerID uuid.UUID) []*Card {
	p := g.GetPlayer(playerID)
	if p == nil {
		return nil
	}
	isMainPhase := g.turns.Step().IsMainPhase()
	isActive := g.ActivePlayerObj().PlayerID() == playerID

	var castable []*Card
	for _, card := range p.Hand() {
		if card.HasType(TypeLand) {
			continue
		}
		// CR 702.8 — Flash lets a spell be cast any time you could cast an instant,
		// bypassing the sorcery-speed gate below.
		hasFlash := cardHasKeyword(card, Flash) || g.effects.Rules.HasFlashGrant(g, p.PlayerID(), card)
		// Sorceries can only be cast at sorcery speed (main phase, active player, empty stack)
		if card.HasType(TypeSorcery) && !hasFlash {
			if !isMainPhase || !isActive || !g.stack.IsEmpty() {
				continue
			}
		}
		// Creatures/artifacts/enchantments are sorcery speed
		if (card.HasType(TypeCreature) || card.HasType(TypeArtifact) || card.HasType(TypeEnchantment)) && !hasFlash {
			if !isMainPhase || !isActive || !g.stack.IsEmpty() {
				continue
			}
		}
		if len(g.SpellTargetOptions(playerID, card, 0)) == 0 {
			continue
		}

		castable = append(castable, card)
	}
	return castable
}

// GetPlayableLands returns the lands a player can legally play right now.
// Checks: main phase, active player, land-play limit (respects Fastbond etc.),
// and expansion blocks.
func (g *Game) GetPlayableLands(playerID uuid.UUID) []*Card {
	if !g.turns.Step().IsMainPhase() {
		return nil
	}
	if g.ActivePlayerObj().PlayerID() != playerID {
		return nil
	}
	if g.trackers.Turn.LandsPlayed() >= g.MaxLandPlays() {
		return nil
	}
	p := g.GetPlayer(playerID)
	if p == nil {
		return nil
	}
	var lands []*Card
	for _, c := range p.Hand() {
		if c.HasType(TypeLand) {
			lands = append(lands, c)
		}
	}
	return lands
}

// GetActivatableAbilities returns activated abilities the player can currently use.
func (g *Game) GetActivatableAbilities(playerID uuid.UUID) []ActivatableInfo {
	var result []ActivatableInfo
	for _, perm := range g.zones.battlefield {
		isOwner := perm.ControllerID() == playerID
		for i, a := range perm.RuntimeAbilities {
			inner := UnwrapAbility(a)
			aa, ok := inner.(ActivatedAbility)
			if !ok {
				continue
			}
			// An ActionDefinition implements ActivatedAbility regardless of kind.
			// Spell-kind actions are the resolution effect of a cast spell, not
			// something a player activates from the battlefield — surfacing them
			// would let the search re-fire an aura's ETB effect indefinitely.
			if def, ok := inner.(*ActionDefinition); ok && def.Kind() != ActionActivated {
				continue
			}
			// Check if this ability can be used by non-controllers
			if !isOwner {
				saa, isSAA := inner.(*SimpleActivatedAbility)
				if !isSAA || !saa.IsAnyPlayerAbility() {
					continue
				}
			}
			// If opponent-only, the controller cannot activate it
			if isOwner {
				saa, isSAA := inner.(*SimpleActivatedAbility)
				if isSAA && saa.IsOpponentOnlyAbility() {
					continue
				}
			}
			// The planner handles mana abilities with supported costs and effects.
			if inner.Type() == AbilityMana {
				if _, planned := manaSourceAbilityForPlanning(inner, perm.ID(), i, g); planned {
					continue
				}
			}
			if !aa.CanActivate(AbilityContext{SourceID: perm.ID(), Controller: playerID, AbilityIndex: i}, g) {
				continue
			}
			if aa.SorcerySpeed() && !g.turns.Step().IsMainPhase() {
				continue
			}
			desc := ""
			for _, e := range aa.Effects() {
				if desc != "" {
					desc += ", "
				}
				desc += e.Text()
			}
			result = append(result, ActivatableInfo{
				PermanentID:   perm.ID(),
				PermanentName: perm.Name(),
				AbilityIndex:  i,
				Description:   desc,
			})
		}
	}
	return result
}

func formatManaProductions(productions []ManaProduction) string {
	if len(productions) == 0 {
		return "add mana"
	}
	var parts []string
	for _, p := range productions {
		amt := p.Amount
		if amt <= 0 {
			amt = 1
		}
		if p.Color == AnyColor {
			if amt == 1 {
				parts = append(parts, "add 1 mana of any color")
			} else {
				parts = append(parts, fmt.Sprintf("add %d mana of any color", amt))
			}
		} else {
			parts = append(parts, fmt.Sprintf("add %d %s mana", amt, p.Color))
		}
	}
	return strings.Join(parts, ", ")
}

// GetActivatableManaAbilities returns mana abilities the player can currently activate to produce mana.
func (g *Game) GetActivatableManaAbilities(playerID uuid.UUID) []ActivatableInfo {
	var result []ActivatableInfo
	for _, perm := range g.zones.battlefield {
		if perm.ControllerID() != playerID {
			continue
		}
		if perm.Tapped || !perm.CanTapForEffect(g) {
			continue
		}
		if perm.HasAttr(AttrCantActivate) {
			continue
		}
		for i, a := range perm.RuntimeAbilities {
			inner := UnwrapAbility(a)
			if inner.Type() != AbilityMana {
				continue
			}
			if activation, ok := inner.(interface {
				manaActivationAllowed(AbilityContext, *Game) bool
			}); ok && !activation.manaActivationAllowed(AbilityContext{SourceID: perm.ID(), Controller: playerID, AbilityIndex: i}, g) {
				continue
			}
			productions := abilityManaProductions(a, g, perm.ID())
			if productions == nil {
				continue
			}
			desc := formatManaProductions(productions)
			result = append(result, ActivatableInfo{
				PermanentID:   perm.ID(),
				PermanentName: perm.Name(),
				AbilityIndex:  i,
				Description:   desc,
			})
		}
	}
	return result
}

// CastSpellByID casts a spell from a player's hand by card ID. It resolves
// the ID to the card's name and delegates to CastSpellByName, which owns the
// full cost-modification and additional-cost pipeline. Using a thin adapter
// here means the priority loop and scripted tests go through the same code
// path as the harness / interactive layer.
func (g *Game) CastSpellByID(playerID, cardID uuid.UUID, targets []uuid.UUID, xValue int) error {
	p := g.GetPlayer(playerID)
	if p == nil {
		return ErrPlayerNotFound
	}
	var card *Card
	for _, c := range p.Hand() {
		if c.ID() == cardID {
			card = c
			break
		}
	}
	if card == nil {
		return ErrCardNotInHand
	}

	// Check expansion block (City in a Bottle)
	if g.effects.Rules.IsCardExpansionBlocked(card.Name()) {
		return fmt.Errorf("can't cast %s: card is from a blocked expansion", card.Name())
	}

	return g.castSpellCard(playerID, card, targets, nil, nil, xValue)
}

// ActivateAbilityByIndex activates an ability on a permanent by index.
func (g *Game) ActivateAbilityByIndex(playerID, permanentID uuid.UUID, abilityIndex int, targets []uuid.UUID) error {
	return g.activateAbilityByIndex(playerID, permanentID, abilityIndex, targets, nil)
}

func (g *Game) activateAbilityByIndex(playerID, permanentID uuid.UUID, abilityIndex int, targets []uuid.UUID, suppliedGroups [][]uuid.UUID) error {
	perm := g.FindPermanent(permanentID)
	if perm == nil {
		return ErrPermanentNotFound
	}
	if abilityIndex < 0 || abilityIndex >= len(perm.RuntimeAbilities) {
		return fmt.Errorf("invalid ability index")
	}

	inner := UnwrapAbility(perm.RuntimeAbilities[abilityIndex])

	// Handle mana abilities (don't use the stack)
	if ma, ok := inner.(*ManaAbility); ok {
		if perm.ControllerID() != playerID {
			return fmt.Errorf("only the controller may activate mana abilities")
		}
		if perm.HasAttr(AttrCantActivate) {
			return fmt.Errorf("cannot activate mana ability of %s", perm.Name())
		}
		if perm.Tapped || !perm.CanTapForEffect(g) {
			return fmt.Errorf("cannot tap %s for mana", perm.Name())
		}
		g.TapPermanent(perm)
		p := g.GetPlayer(playerID)
		produced := 0
		if p != nil {
			var err error
			produced, err = g.mana.AddManaFromAbility(g, ma, p, perm)
			if err != nil {
				return err
			}
		}
		g.FireEvent(GameEvent{
			Type:     EvtAbilityActivated,
			SourceID: perm.ID(),
			PlayerID: playerID,
		})
		g.mana.FireTappedForMana(g, perm.ID(), playerID, produced)
		return nil
	}

	aa, ok := inner.(ActivatedAbility)
	if !ok {
		return fmt.Errorf("not an activated ability")
	}
	if def, ok := inner.(*ActionDefinition); ok && def.Kind() != ActionActivated {
		return fmt.Errorf("not an activated ability")
	}
	saa, isSAA := inner.(*SimpleActivatedAbility)
	if perm.ControllerID() != playerID {
		if !isSAA || !saa.IsAnyPlayerAbility() {
			return fmt.Errorf("only the controller may activate this ability")
		}
	}
	if perm.ControllerID() == playerID && isSAA && saa.IsOpponentOnlyAbility() {
		return fmt.Errorf("only opponents may activate this ability")
	}
	if inner.Type() != AbilityMana && perm.HasAttr(AttrCantActivateNonManaAbilities) {
		return fmt.Errorf("non-mana activated abilities of %s are prevented", perm.Name())
	}
	if !aa.CanActivate(AbilityContext{SourceID: perm.ID(), Controller: playerID, AbilityIndex: abilityIndex}, g) {
		return fmt.Errorf("cannot activate ability")
	}

	actionTargets := aa.Targets()
	actionEffects := aa.Effects()
	modeChoice := -1
	var modalTargets [][]uuid.UUID
	actionGroups := cloneTargetGroups(suppliedGroups)
	if modal, ok := aa.(interface{ Modes() []Mode }); ok && len(modal.Modes()) > 0 {
		modes := modal.Modes()
		chooser := g.GetPlayer(playerID)
		if effectChooser, ok := chooser.(EffectModeChooser); ok {
			modeChoice = effectChooser.ChooseModeWithEffects(modes, perm.Card.Name(), g)
		} else if chooser != nil {
			labels := make([]string, len(modes))
			for i, mode := range modes {
				labels[i] = mode.Label
			}
			modeChoice = chooser.ChooseMode(labels, perm.Card.Name())
		}
		if modeChoice < 0 || modeChoice >= len(modes) {
			modeChoice = 0
		}
		mode := modes[modeChoice]
		actionTargets = mode.Targets
		actionEffects = mode.Effects
		if suppliedGroups == nil {
			if definition, ok := aa.(*ActionDefinition); ok && definition.legacyModes && len(targets) > 0 {
				actionGroups = groupTargets(actionTargets, targets, g.resolution.X())
			} else {
				actionGroups = g.promptTargetGroups(playerID, perm.Card, actionTargets, g.resolution.X())
			}
		}
		targets = flattenTargetGroups(actionGroups)
		modalTargets = make([][]uuid.UUID, len(modes))
		modalTargets[modeChoice] = append([]uuid.UUID(nil), targets...)
	}

	// When the caller supplied no targets but the ability's targeting is
	// forced (e.g. "you", or a single legal target), fill them in here so the
	// ability doesn't fizzle. The interactive layer relies on this to skip
	// prompting for targets that offer no real choice.
	if len(targets) == 0 {
		if forced := ForcedActivationTargets(playerID, perm.Card, actionTargets, g); forced != nil {
			targets = forced
		}
	}
	if actionGroups == nil {
		targets = g.acquireRandomTargets(playerID, perm.Card, actionTargets, targets, g.resolution.X())
		targets = g.acquireOpponentChosenTargets(playerID, perm.Card, actionTargets, targets, g.resolution.X())
		actionGroups = groupTargets(actionTargets, targets, g.resolution.X())
	} else if suppliedGroups != nil {
		actionGroups = g.acquireTargetGroups(playerID, perm.Card, actionTargets, actionGroups, g.resolution.X())
		targets = flattenTargetGroups(actionGroups)
	}
	if err := g.validateTargetGroups(playerID, perm.Card, actionTargets, actionGroups, g.resolution.X()); err != nil {
		return err
	}
	damageDistribution, damageTotal, err := g.announceDividedDamage(actionEffects, perm.Card, playerID, targets, g.resolution.X())
	if err != nil {
		return err
	}

	// Lock and validate the total activation cost before changing live state.
	// If the ability includes {T}, reserve its source from mana planning.
	hasTapCost := false
	for _, c := range aa.Costs() {
		if _, ok := c.(*tap); ok {
			hasTapCost = true
			break
		}
	}
	hint := AutoTapHint{ActivationSource: perm.ID(), ActivationTapsSource: hasTapCost}
	preparedCosts := g.prepareActionCosts(aa.Costs(), targets, g.resolution.X())
	payment, err := g.prepareActionPaymentTransaction(actionPaymentSpec{
		Controller:               playerID,
		SourceID:                 perm.ID(),
		Costs:                    preparedCosts,
		Targets:                  targets,
		XValue:                   g.resolution.X(),
		Hint:                     hint,
		ApplyActivationReduction: true,
	})
	if err != nil {
		return fmt.Errorf("cannot pay activation costs: %w", err)
	}
	if err := payment.Commit(); err != nil {
		return err
	}

	// Mark once-per-turn abilities as used
	if saa, ok := aa.(*SimpleActivatedAbility); ok {
		g.markAbilityActivated(perm.ID(), saa.AbilityID(), abilityIndex)
	}

	obj := newStackObject(playerID, perm.ID(), nil, actionEffects, targets, g.resolution.X(), true)
	if actionGroups == nil {
		actionGroups = groupTargets(actionTargets, targets, obj.XValue)
	}
	obj.TargetGroups = actionGroups
	obj.TargetSpecs = expandedTargetGroups(actionTargets, actionGroups)
	obj.declaredTargets = len(actionTargets) > 0
	obj.SourceIncarnation = perm.incarnationID
	obj.TargetSource = perm.Card
	obj.ModeChoice = modeChoice
	obj.ModalTargets = modalTargets
	obj.DamageDistribution = damageDistribution
	obj.damageTotal = damageTotal

	if inner.Type() == AbilityMana {
		produced := tappedForManaAmount(aa, actionEffects, actionTargets)
		g.FireEvent(GameEvent{
			Type:     EvtAbilityActivated,
			SourceID: perm.ID(),
			PlayerID: playerID,
			Flag:     hasTapCost,
		})
		g.ResolveStackObject(obj)
		g.mana.FireTappedForMana(g, perm.ID(), playerID, produced)
		return nil
	}

	g.pushStack(obj)

	g.FireEvent(GameEvent{
		Type:     EvtAbilityActivated,
		SourceID: perm.ID(),
		PlayerID: playerID,
		Flag:     hasTapCost,
	})

	g.fireBecomesTargetEvents(obj, true)

	return nil
}

func tappedForManaAmount(ability ActivatedAbility, effects []Effect, targets []Target) int {
	if len(targets) != 0 {
		return 0
	}
	hasTapCost := false
	for _, cost := range ability.Costs() {
		if _, ok := cost.(*tap); ok {
			hasTapCost = true
			break
		}
	}
	if !hasTapCost {
		return 0
	}
	amount := 0
	for _, effect := range effects {
		if producer, ok := effect.(ManaProductionEffect); ok {
			for _, production := range producer.ManaProductions() {
				amount += max(production.Amount, 0)
			}
		} else if choice, ok := effect.(*addManaChoiceEffect); ok && len(choice.options) > 0 {
			for _, production := range choice.options[0] {
				amount += max(production.Amount, 0)
			}
		}
	}

	return amount
}

// ResolveTopOfStack resolves just the top item on the stack.
func (g *Game) ResolveTopOfStack() {
	if g.stack.IsEmpty() {
		return
	}
	obj := g.stack.Pop()
	g.ResolveStackObject(obj)
	if !g.IsGameOver() {
		g.PutTriggersOnStack()
	}
}

func (g *Game) playerIsAlive(p Player) bool {
	if p.IsAlive() {
		return true
	}
	if p.Life() > 0 || !g.IsLichActive(p.PlayerID()) {
		return false
	}
	loss, ok := p.(interface{ hasLost() bool })
	return ok && !loss.hasLost()
}

// IsGameOver reports whether any player has lost the game.
func (g *Game) IsGameOver() bool {
	for _, p := range g.players {
		if !g.playerIsAlive(p) {
			return true
		}
	}
	return false
}

// Winner returns the name of the winning player, or "" if no winner yet.
func (g *Game) Winner() string {
	if !g.IsGameOver() {
		return ""
	}
	for _, p := range g.players {
		if g.playerIsAlive(p) {
			return p.Name()
		}
	}
	return ""
}

func (g *Game) Stack() *Stack {
	return g.stack
}

func (g *Game) stateTriggerActive(key stateTriggerKey) bool {
	if g.triggers.resolvingState == key {
		return true
	}
	for _, pt := range g.triggers.Pending() {
		if pt.stateKey == key {
			return true
		}
	}
	for _, obj := range g.stack.Objects() {
		if obj.stateKey == key {
			return true
		}
	}
	return false
}
