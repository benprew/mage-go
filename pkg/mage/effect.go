package mage

import (
	"fmt"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Effect represents a one-shot effect that resolves. Each concrete type
// implements Apply, which performs its mutations against the EffectContext.
// Use ApplyEffect to run an Effect against a *Game.
type Effect interface {
	Text() string
	Properties() EffectProperties
	Apply(*EffectContext) error
}

// funcEffect wraps an anonymous function as an Effect. Use FuncEffect to create
// one-off effects inline in card definitions without needing a dedicated struct.
type funcEffect struct {
	text  string
	props EffectProperties
	fn    func(g *Game, sourceID, controller uuid.UUID, targets []uuid.UUID) error
}

// FuncEffect creates an Effect from an anonymous function. This is ideal for
// card-specific effects that are used by only one card and don't warrant a
// dedicated type. The text parameter is used for Text() (rules text display).
// The props parameter allows callers to declare AI-visible properties (outcome, damage, etc.).
func FuncEffect(text string, props EffectProperties, fn func(g *Game, sourceID, controller uuid.UUID, targets []uuid.UUID) error) Effect {
	return &funcEffect{text: text, props: props, fn: fn}
}

func (e *funcEffect) Text() string                 { return e.text }
func (e *funcEffect) Properties() EffectProperties { return e.props }
func (e *funcEffect) Apply(ctx *EffectContext) error {
	return e.fn(ctx.Game, ctx.SourceID, ctx.Controller, ctx.legacyTargets())
}

// compositeEffect applies multiple effects in sequence.
type compositeEffect struct {
	effects []Effect
	text    string
}

// CompositeEffects creates an effect that applies multiple effects in sequence.
func CompositeEffects(text string, effects ...Effect) Effect {
	return &compositeEffect{effects: effects, text: text}
}

func (e *compositeEffect) Text() string { return e.text }
func (e *compositeEffect) Apply(ctx *EffectContext) error {
	for _, sub := range e.effects {
		if err := sub.Apply(ctx); err != nil {
			return err
		}
		ctx.Game.CheckStateTriggers()
	}
	return nil
}
func (e *compositeEffect) Properties() EffectProperties {
	var out EffectProperties
	for _, effect := range e.effects {
		mergeEffectProperties(&out, effect.Properties())
	}
	return out
}

type ifSourceTappedEffect struct {
	then Effect
}

// IfSourceTapped wraps an effect so it only resolves if the source permanent is tapped (e.g. Eater of the Dead).
func IfSourceTapped(then Effect) Effect {
	return &ifSourceTappedEffect{then: then}
}

func (e *ifSourceTappedEffect) Text() string {
	return "if this creature is tapped, " + e.then.Text()
}

func (e *ifSourceTappedEffect) Properties() EffectProperties {
	return e.then.Properties()
}

func (e *ifSourceTappedEffect) Apply(ctx *EffectContext) error {
	perm := ctx.Game.FindPermanent(ctx.SourceID)
	if perm == nil || !perm.Tapped {
		return nil
	}
	return e.then.Apply(ctx)
}

func mergeEffectProperties(dst *EffectProperties, src EffectProperties) {
	if dst.Outcome == OutcomeUnknown && src.Outcome != OutcomeUnknown {
		dst.Outcome = src.Outcome
	}
	if dst.DamageValue == nil {
		dst.DamageValue = src.DamageValue
	}
	dst.DrawCount += src.DrawCount
	dst.Mass = dst.Mass || src.Mass
	dst.LifeGain += src.LifeGain
	dst.PowerBoost += src.PowerBoost
	dst.ToughnessBoost += src.ToughnessBoost
	dst.IsBounce = dst.IsBounce || src.IsBounce
	dst.Taps = dst.Taps || src.Taps
	dst.Regenerates = dst.Regenerates || src.Regenerates
	dst.Destroys = dst.Destroys || src.Destroys
	dst.SacrificesSource = dst.SacrificesSource || src.SacrificesSource
	dst.TokenPower += src.TokenPower
	dst.TokenToughness += src.TokenToughness
	if dst.GrantedKeyword == 0 {
		dst.GrantedKeyword = src.GrantedKeyword
	}
	dst.AIRoles = append(dst.AIRoles, src.AIRoles...)
	if src.Timing != AITimingAny {
		dst.Timing = src.Timing
	}
	if src.TargetPurposeOverride != AITargetGeneric {
		dst.TargetPurposeOverride = src.TargetPurposeOverride
	}
	if src.PreferTarget != PreferNoTarget {
		dst.PreferTarget = src.PreferTarget
	}
	dst.ValueBias += src.ValueBias
}

// ApplyEffect runs an Effect by constructing an EffectContext and invoking the
// effect's Apply method. This is the canonical entry point for Effect resolution
// from engine code that holds a *Game directly.
func ApplyEffect(g *Game, e Effect, sourceID, controller uuid.UUID, targets []uuid.UUID) error {
	if e == nil {
		return nil
	}
	ctx := NewEffectContext(g, sourceID, controller, targets)
	ctx.Vars = make(map[string]any)
	ctx.DamageDistribution = g.resolution.DamageDistribution()
	ctx.CounterDistribution = g.resolution.CounterDistribution()

	err := e.Apply(ctx)
	g.CheckStateTriggers()
	if err != nil {
		fmt.Println("ERROR: ApplyEffect: ", err)
	}
	return err
}

// Outcome describes whether an effect is beneficial or detrimental to its primary target.
// The AI uses this to choose appropriate targets.
type Outcome int

const (
	OutcomeUnknown   Outcome = iota // context-dependent or not classifiable
	OutcomeBenefit                  // good for the target (buff, heal, protect, untap)
	OutcomeDetriment                // bad for the target (damage, destroy, discard, steal)
)

// AIRole describes the strategic job an effect or action performs.
type AIRole int

const (
	AIRoleRemoval AIRole = iota + 1
	AIRoleBurn
	AIRolePump
	AIRoleProtection
	AIRoleCardDraw
	AIRoleManaSink
	AIRoleCombatTrick
	AIRoleFinisher
	AIRoleEngine
)

// AITiming hints when an otherwise legal action is strategically preferred.
type AITiming int

const (
	AITimingAny AITiming = iota
	AITimingMainPhase
	AITimingPostCombat
	AITimingCombatOnly
	AITimingResponseOnly
	AITimingEndStep
)

// AITargetPurpose can override the target purpose inferred from effects.
type AITargetPurpose int

const (
	AITargetGeneric AITargetPurpose = iota
	AITargetRemoval
	AITargetBurn
	AITargetTap
	AITargetPump
	AITargetBounce
	AITargetAura
	AITargetCounters
	AITargetExile // removal that bypasses indestructibility (exile, sacrifice/edict, -X/-X)
)

// AITargetPreference refines which legal target is strategically preferred.
type AITargetPreference int

const (
	PreferNoTarget AITargetPreference = iota
	PreferOpponentCreature
	PreferOwnCreature
	PreferLethalCreature
	PreferOpponentFaceIfLethal
	PreferEvasiveCreature
	PreferLargestThreat
	PreferSmallestOwnCreature
)

// AIHint provides optional explicit strategy metadata for effects or actions
// whose rules text is too contextual for EffectProperties inference alone.
type AIHint struct {
	Roles         []AIRole
	Timing        AITiming
	TargetPurpose AITargetPurpose
	PreferTarget  AITargetPreference
	ValueBias     int
}

// EffectProperties describes the AI-visible shape of an Effect.
// Effects declare their own properties at construction time; the AI reads
// them without type-switching.
type EffectProperties struct {
	Outcome     Outcome     // benefit / detriment / unknown (from target's perspective)
	DamageValue ValueSource // non-nil if this effect deals damage; call Resolve for amount
	DrawCount   int         // fixed cards drawn; 0 for X or non-draw effects
	Mass        bool        // true if effect is board-wide (wrath, earthquake, etc.)

	// AI-search properties (used by search.go for simplified spell resolution):
	LifeGain       int     // life gained by controller; 0 if not a life-gain effect
	PowerBoost     int     // power boost for target; 0 if not a boost effect
	ToughnessBoost int     // toughness boost for target; 0 if not a boost effect
	IsBounce       bool    // true if this effect bounces a permanent to hand
	Taps           bool    // true if this effect taps a permanent as a detrimental/beneficial action
	Regenerates    bool    // true if this effect sets a regeneration shield
	Destroys       bool    // true if this effect destroys the target via destruction that regeneration can replace (false for exile, "can't be regenerated" destroys, sacrifice, and -X/-X)
	TokenPower     int     // token creature power; 0 if not a token-creation effect
	TokenToughness int     // token creature toughness; 0 if not a token-creation effect
	GrantedKeyword Keyword // non-zero when effect grants a keyword to a creature

	// SacrificesSource is true if this effect sacrifices its own source
	// permanent, so the AI can tell a creature that won't survive the turn.
	SacrificesSource bool

	AIRoles               []AIRole           // strategic roles for otherwise opaque effects
	Timing                AITiming           // preferred strategic timing
	TargetPurposeOverride AITargetPurpose    // overrides inferred targeting purpose when non-zero
	PreferTarget          AITargetPreference // preferred target shape when non-zero
	ValueBias             int                // additive spell/ability score adjustment
}

// IsDamageEffect returns true if the given effect is a damage-dealing effect.
func IsDamageEffect(e Effect) bool {
	return e.Properties().DamageValue != nil
}

// IsRegenerationEffect returns true if the given effect sets a regeneration shield.
func IsRegenerationEffect(e Effect) bool {
	if pipeline, ok := e.(*PipelineData); ok {
		if slices.ContainsFunc(pipeline.Steps, IsRegenerationEffect) {
			return true
		}
	}
	return e.Properties().Regenerates
}

// EffectOutcome classifies a single effect from the primary target's perspective.
func EffectOutcome(e Effect) Outcome {
	return e.Properties().Outcome
}

// SpellOutcome returns the dominant outcome of a spell's effect list.
// It returns the first non-unknown outcome found, or OutcomeUnknown if none is classifiable.
func SpellOutcome(effects []Effect) Outcome {
	for _, e := range effects {
		if o := EffectOutcome(e); o != OutcomeUnknown {
			return o
		}
	}
	return OutcomeUnknown
}

// --- ValueSource, PlayerSelector, PermanentSelector ---

// ValueSource resolves a dynamic integer value for an effect.
// It receives a *Game (read-only view) since value resolution never mutates state.
// targets contains the resolved target IDs from the spell/ability context.
type ValueSource interface {
	Resolve(ctx *EffectContext) int
	Text() string
}

// PlayerSelector picks one or more players for an effect.
// It receives a *Game (read-only view) since player selection never mutates state.
type PlayerSelector interface {
	Select(ctx *EffectContext) []uuid.UUID
	Text() string
}

// PermanentSelector chooses between the target permanent and the source permanent.
type PermanentSelector int

const (
	SelectTarget PermanentSelector = iota
	SelectSource
)

// fixedValue is a ValueSource that always returns a constant.
type fixedValue struct{ n int }

// Fixed creates a ValueSource that always returns the constant n.
func Fixed(n int) ValueSource { return fixedValue{n: n} }
func (v fixedValue) Resolve(ctx *EffectContext) int {

	return v.n
}
func (v fixedValue) Text() string { return fmt.Sprintf("%d", v.n) }

// xValue is a ValueSource that reads g.CurrentX.
type xValue struct{}

// XValue creates a ValueSource that reads the X value from the current spell/ability (g.CurrentX).
func XValue() ValueSource                       { return xValue{} }
func (v xValue) Resolve(ctx *EffectContext) int { return ctx.XValue }
func (v xValue) Text() string                   { return "X" }

// halfXRoundedDown is a ValueSource that returns floor(X/2).
type halfXRoundedDown struct{}

// HalfXRoundedDown creates a ValueSource that returns floor(X/2).
func HalfXRoundedDown() ValueSource { return halfXRoundedDown{} }
func (v halfXRoundedDown) Resolve(ctx *EffectContext) int {
	return ctx.XValue / 2
}
func (v halfXRoundedDown) Text() string { return "half X rounded down" }

// halfXRoundedUp is a ValueSource that returns ceil(X/2).
type halfXRoundedUp struct{}

// HalfXRoundedUp creates a ValueSource that returns ceil(X/2).
func HalfXRoundedUp() ValueSource { return halfXRoundedUp{} }
func (v halfXRoundedUp) Resolve(ctx *EffectContext) int {

	return (ctx.XValue + 1) / 2
}
func (v halfXRoundedUp) Text() string { return "half X rounded up" }

// mulValue multiplies two ValueSources.
type mulValue struct {
	a, b ValueSource
}

// Mul creates a ValueSource that returns a.Resolve() * b.Resolve().
func Mul(a, b ValueSource) ValueSource { return mulValue{a: a, b: b} }
func (v mulValue) Resolve(ctx *EffectContext) int {

	return v.a.Resolve(ctx) * v.b.Resolve(ctx)
}
func (v mulValue) Text() string { return v.a.Text() + " * " + v.b.Text() }

// addValue adds two ValueSources.
type addValue struct {
	a, b ValueSource
}

// Add creates a ValueSource that returns a.Resolve() + b.Resolve().
func Add(a, b ValueSource) ValueSource { return addValue{a: a, b: b} }
func (v addValue) Resolve(ctx *EffectContext) int {

	return v.a.Resolve(ctx) + v.b.Resolve(ctx)
}
func (v addValue) Text() string { return v.a.Text() + " + " + v.b.Text() }

type subValue struct {
	a, b ValueSource
}

// Sub creates a ValueSource that returns a.Resolve() - b.Resolve().
func Sub(a, b ValueSource) ValueSource { return subValue{a: a, b: b} }
func (v subValue) Resolve(ctx *EffectContext) int {
	return v.a.Resolve(ctx) - v.b.Resolve(ctx)
}
func (v subValue) Text() string { return v.a.Text() + " - " + v.b.Text() }

// eventAmountValue is a ValueSource that reads the triggering event's amount
// (e.g. damage dealt). Used for "gain that much life" / "deal that much damage" triggers.
type eventAmountValue struct{}

// EventAmountValue creates a ValueSource that reads g.EventAmount().
func EventAmountValue() ValueSource { return eventAmountValue{} }
func (v eventAmountValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)

	if ctx.TriggerEvent != nil {
		return ctx.TriggerEvent.Amount
	}
	if ctx.Game == nil {
		return 0
	}
	return g.EventAmount()
}
func (v eventAmountValue) Text() string { return "that much" }

// playerLifeValue reads the controller's current life total.
type playerLifeValue struct{}

// PlayerLifeValue creates a ValueSource returning the controller's life total.
func PlayerLifeValue() ValueSource { return playerLifeValue{} }
func (v playerLifeValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)
	controller := ctx.Controller

	p := g.GetPlayer(controller)
	if p == nil {
		return 0
	}
	return p.Life()
}
func (v playerLifeValue) Text() string { return "your life total" }

// halfRoundUpValue returns (inner + 1) / 2.
type halfRoundUpValue struct {
	inner ValueSource
}

// HalfRoundUp creates a ValueSource returning ceil(inner / 2).
func HalfRoundUp(inner ValueSource) ValueSource { return halfRoundUpValue{inner: inner} }
func (v halfRoundUpValue) Resolve(ctx *EffectContext) int {

	n := v.inner.Resolve(ctx)
	return (n + 1) / 2
}
func (v halfRoundUpValue) Text() string { return "half " + v.inner.Text() + " rounded up" }

type halfRoundDownValue struct {
	inner ValueSource
}

// HalfRoundDown creates a ValueSource returning floor(inner / 2).
func HalfRoundDown(inner ValueSource) ValueSource { return halfRoundDownValue{inner: inner} }
func (v halfRoundDownValue) Resolve(ctx *EffectContext) int {
	return v.inner.Resolve(ctx) / 2
}
func (v halfRoundDownValue) Text() string { return "half " + v.inner.Text() + " rounded down" }

type objectStatValue struct {
	sel  ObjectSelector
	stat int
}

const (
	objectStatPower = iota
	objectStatToughness
	objectStatManaValue
)

// ObjectPower creates a ValueSource that returns the power of the selected object.
func ObjectPower(sel ObjectSelector) ValueSource {
	return objectStatValue{sel: sel, stat: objectStatPower}
}

// ObjectToughness creates a ValueSource that returns the toughness of the selected object.
func ObjectToughness(sel ObjectSelector) ValueSource {
	return objectStatValue{sel: sel, stat: objectStatToughness}
}

// ObjectManaValue creates a ValueSource that returns the mana value of the selected object.
func ObjectManaValue(sel ObjectSelector) ValueSource {
	return objectStatValue{sel: sel, stat: objectStatManaValue}
}

func (v objectStatValue) Resolve(ctx *EffectContext) int {
	if ctx == nil || ctx.Game == nil {
		return 0
	}
	ids := v.sel.Select(ctx)
	if len(ids) == 0 {
		return 0
	}
	view := ctx.Game.LookupObject(ids[0])
	if view == nil {
		return 0
	}
	switch v.stat {
	case objectStatToughness:
		return view.ViewToughness()
	case objectStatManaValue:
		return view.ViewManaValue()
	default:
		return view.ViewPower()
	}
}

func (v objectStatValue) Text() string {
	switch v.stat {
	case objectStatToughness:
		return v.sel.Text() + "'s toughness"
	case objectStatManaValue:
		return v.sel.Text() + "'s mana value"
	default:
		return v.sel.Text() + "'s power"
	}
}

type playerHandSizeValue struct {
	player PlayerSelector
}

// PlayerHandSize returns the total number of cards in the selected players' hands.
func PlayerHandSize(player PlayerSelector) ValueSource {
	return playerHandSizeValue{player: player}
}

func (v playerHandSizeValue) Resolve(ctx *EffectContext) int {
	if ctx == nil || ctx.Game == nil {
		return 0
	}
	total := 0
	for _, pid := range v.player.Select(ctx) {
		if p := ctx.Game.GetPlayer(pid); p != nil {
			total += len(p.Hand())
		}
	}
	return total
}

func (v playerHandSizeValue) Text() string {
	return "the number of cards in " + v.player.Text() + "'s hand"
}

type sacrificedPowerValue struct{}

// SacrificedPower returns the power of the permanent last sacrificed as a cost.
func SacrificedPower() ValueSource { return sacrificedPowerValue{} }

func (sacrificedPowerValue) Resolve(ctx *EffectContext) int {
	if ctx == nil || ctx.Game == nil {
		return 0
	}
	snap := ctx.Game.LastSacrificed()
	if snap == nil {
		return 0
	}
	return snap.Power
}

func (sacrificedPowerValue) Text() string { return "the sacrificed creature's power" }

// countBattlefieldValue is a ValueSource that counts permanents on the battlefield.
// If who is nil, all permanents are counted regardless of controller.
type countBattlefieldValue struct {
	who    PlayerSelector
	filter ObjectFilter
}

// CountBattlefield creates a ValueSource that counts permanents on the battlefield
// matching the filter, optionally restricted to those controlled by who.
// Pass who=nil to count across all players.
func CountBattlefield(who PlayerSelector, f ObjectFilter) ValueSource {
	return countBattlefieldValue{who: who, filter: f}
}
func (v countBattlefieldValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)
	ability := ctx.abilityContext()

	if v.who == nil {
		return g.CountBattlefield(v.filter, ability)
	}
	total := 0
	for _, pid := range v.who.Select(ctx) {
		total += g.CountBattlefield(And(v.filter, ControlledBy(pid)), ability)
	}
	return total
}
func (v countBattlefieldValue) Text() string {
	noun := v.filter.Text()
	if noun == "" {
		noun = "permanent"
	}
	if v.who != nil {
		return fmt.Sprintf("the number of %ss the %s controls", noun, v.who.Text())
	}
	return fmt.Sprintf("the number of %ss on the battlefield", noun)
}

type countGraveyardsValue struct {
	who    PlayerSelector
	filter ObjectFilter
}

// CountGraveyards counts matching cards in the selected players' graveyards,
// or across all graveyards when who is nil.
func CountGraveyards(who PlayerSelector, f ObjectFilter) ValueSource {
	return countGraveyardsValue{who: who, filter: f}
}

func (v countGraveyardsValue) Resolve(ctx *EffectContext) int {
	if ctx == nil || ctx.Game == nil {
		return 0
	}
	ability := ctx.abilityContext()
	var players []Player
	if v.who == nil {
		players = ctx.Game.AllPlayers()
	} else {
		for _, pid := range v.who.Select(ctx) {
			if p := ctx.Game.GetPlayer(pid); p != nil {
				players = append(players, p)
			}
		}
	}
	total := 0
	for _, p := range players {
		for _, card := range p.Graveyard() {
			if v.filter.IsZero() || v.filter.Match(card, ctx.Game, ability) {
				total++
			}
		}
	}
	return total
}

func (v countGraveyardsValue) Text() string {
	return "the number of matching cards in graveyards"
}

// untappedLandsAtTurnStartValue resolves to the number of untapped lands the
// selected player controlled at the start of the current turn (snapshot taken
// before the untap step).
type untappedLandsAtTurnStartValue struct {
	who PlayerSelector
}

// UntappedLandsAtTurnStart creates a ValueSource that reads the snapshot of
// untapped lands the selected player controlled at the very start of the
// current turn — before the untap step ran. Used by Power Surge.
func UntappedLandsAtTurnStart(who PlayerSelector) ValueSource {
	return untappedLandsAtTurnStartValue{who: who}
}

func (v untappedLandsAtTurnStartValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)

	total := 0
	for _, pid := range v.who.Select(ctx) {
		total += g.UntappedLandsAtTurnStart(pid)
	}
	return total
}
func (v untappedLandsAtTurnStartValue) Text() string {
	return "the number of untapped lands " + v.who.Text() + " controlled at the beginning of this turn"
}

// countZoneValue is a ValueSource that counts cards in a player zone (hand, graveyard, library).
type countZoneValue struct {
	zone   Zone
	who    PlayerSelector
	filter ObjectFilter
}

// CountZone creates a ValueSource that counts cards in the given zone for the selected
// players. Pass a zero ObjectFilter to count all cards in the zone.
func CountZone(zone Zone, who PlayerSelector, f ObjectFilter) ValueSource {
	return countZoneValue{zone: zone, who: who, filter: f}
}
func (v countZoneValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)
	abilityCtx := ctx.abilityContext()

	total := 0
	for _, pid := range v.who.Select(ctx) {
		p := g.GetPlayer(pid)
		if p == nil {
			continue
		}
		var cards []*Card
		switch v.zone {
		case ZoneHand:
			cards = p.Hand()
		case ZoneGraveyard:
			cards = p.Graveyard()
		case ZoneLibrary:
			cards = p.Library()
		}
		for _, c := range cards {
			if v.filter.Match(c, g, abilityCtx) {
				total++
			}
		}
	}
	return total
}
func (v countZoneValue) Text() string {
	zone := "zone"
	switch v.zone {
	case ZoneHand:
		zone = "hand"
	case ZoneGraveyard:
		zone = "graveyard"
	case ZoneLibrary:
		zone = "library"
	}
	noun := v.filter.Text()
	if noun == "" {
		noun = "card"
	}
	return fmt.Sprintf("the number of %ss in the %s's %s", noun, v.who.Text(), zone)
}

// topOfLibraryManaValue resolves to the mana value of the top card of the
// selected player's library. The library is not modified; this matches the
// engine's existing convention that "look at" and "reveal" are read-only at
// the rules layer (see RevealTopN). Returns 0 if the library is empty.
type topOfLibraryManaValue struct {
	who PlayerSelector
}

// TopOfLibraryManaValue returns a ValueSource equal to the mana value of the
// top card of the selected player's library. Used for spells like Riddle of
// Lightning ("reveal the top card of your library; deals damage equal to that
// card's mana value to that permanent or player").
func TopOfLibraryManaValue(who PlayerSelector) ValueSource {
	return topOfLibraryManaValue{who: who}
}
func (v topOfLibraryManaValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)

	ids := v.who.Select(ctx)
	if len(ids) == 0 {
		return 0
	}
	p := g.GetPlayer(ids[0])
	if p == nil {
		return 0
	}
	lib := p.Library()
	if len(lib) == 0 {
		return 0
	}
	return lib[0].ManaCost().CMC()
}
func (v topOfLibraryManaValue) Text() string {
	return "the mana value of the top card of " + v.who.Text() + "'s library"
}

// selectController returns the effect's controller.
type selectController struct{}

// SelectController creates a PlayerSelector that returns the effect's controller.
func SelectController() PlayerSelector { return selectController{} }
func (s selectController) Select(ctx *EffectContext) []uuid.UUID {
	controller := ctx.Controller

	return []uuid.UUID{controller}
}
func (s selectController) Text() string { return "controller" }

// selectActivePlayer returns the active player (whose turn it is).
type selectActivePlayer struct{}

// SelectActivePlayer creates a PlayerSelector that returns the active player (whose turn it is).
func SelectActivePlayer() PlayerSelector { return selectActivePlayer{} }
func (s selectActivePlayer) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)

	return []uuid.UUID{g.ActivePlayerObj().PlayerID()}
}
func (s selectActivePlayer) Text() string { return "active player" }

// selectEachPlayer returns all players.
type selectEachPlayer struct{}

// SelectEachPlayer creates a PlayerSelector that returns all players in the game.
func SelectEachPlayer() PlayerSelector { return selectEachPlayer{} }
func (s selectEachPlayer) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)

	players := g.AllPlayers()
	ids := make([]uuid.UUID, len(players))
	for i, p := range players {
		ids[i] = p.PlayerID()
	}
	return ids
}
func (s selectEachPlayer) Text() string { return "each player" }

// selectEachOpponent returns all players other than the controller.
type selectEachOpponent struct{}

// SelectEachOpponent creates a PlayerSelector that returns all opponents of the controller.
func SelectEachOpponent() PlayerSelector { return selectEachOpponent{} }
func (s selectEachOpponent) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	controller := ctx.Controller

	var ids []uuid.UUID
	for _, p := range g.AllPlayers() {
		if p.PlayerID() != controller {
			ids = append(ids, p.PlayerID())
		}
	}
	return ids
}
func (s selectEachOpponent) Text() string { return "each opponent" }

// selectOpponent returns the first opponent of the controller (in a 2-player game, the only opponent).
type selectOpponent struct{}

// SelectOpponent creates a PlayerSelector that returns an opponent of the controller.
func SelectOpponent() PlayerSelector { return selectOpponent{} }
func (s selectOpponent) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	controller := ctx.Controller

	for _, p := range g.AllPlayers() {
		if p.PlayerID() != controller {
			return []uuid.UUID{p.PlayerID()}
		}
	}
	return nil
}
func (s selectOpponent) Text() string { return "an opponent" }

// selectAttachedController follows source → AttachedTo → Controller.
type selectAttachedController struct{}

// SelectAttachedController creates a PlayerSelector that returns the controller of the permanent
// the source is attached to (for aura-based effects like Psychic Venom).
func SelectAttachedController() PlayerSelector { return selectAttachedController{} }
func (s selectAttachedController) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	sourceID := ctx.SourceID

	src := g.FindPermanent(sourceID)
	if src == nil || !src.IsAttached() {
		return nil
	}
	target := g.FindPermanent(src.AttachedTo)
	if target == nil {
		return nil
	}
	return []uuid.UUID{target.ControllerID()}
}
func (s selectAttachedController) Text() string { return "enchanted creature's controller" }

// selectDefendingPlayer returns the defending player of the source's combat
// group — i.e. the player being attacked (or the controller of the attacked
// planeswalker). Falls back to the non-active player if the source isn't in
// a combat group, which keeps it safe to use on triggers that fire just
// outside combat resolution.
type selectDefendingPlayer struct{}

// SelectDefendingPlayer creates a PlayerSelector that returns the defending
// player of the source's combat group. Use this for "defending player ..."
// triggers on attacking creatures (Mindstab Thrull, Necrite, etc.).
func SelectDefendingPlayer() PlayerSelector { return selectDefendingPlayer{} }
func (s selectDefendingPlayer) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	sourceID := ctx.SourceID

	if group := g.CombatGroupFor(sourceID); group != nil && group.DefenderID != uuid.Nil() {
		if p := g.GetPlayer(group.DefenderID); p != nil {
			return []uuid.UUID{p.PlayerID()}
		}
		// Planeswalker defender: return its controller.
		if perm := g.FindPermanent(group.DefenderID); perm != nil {
			return []uuid.UUID{perm.ControllerID()}
		}
	}
	if nap := g.NonActivePlayerObj(); nap != nil {
		return []uuid.UUID{nap.PlayerID()}
	}
	return nil
}
func (s selectDefendingPlayer) Text() string { return "defending player" }

type selectTargetPlayer struct{}

// SelectTargetPlayer creates a PlayerSelector that reads targets[0] as a player ID.
// Use for targeted spells and triggers whose event player is bound to targets[0].
func SelectTargetPlayer() PlayerSelector { return selectTargetPlayer{} }
func (s selectTargetPlayer) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	targets := ctx.legacyTargets()

	if len(targets) == 0 {
		return nil
	}
	if g.GetPlayer(targets[0]) == nil {
		return nil
	}
	return []uuid.UUID{targets[0]}
}
func (s selectTargetPlayer) Text() string { return "that player" }

// selectTargetPermanentController resolves targets[0] as a permanent and
// returns its controller. Used for triggers where the target is a permanent
// and the effect needs to affect that permanent's controller.
type selectTargetPermanentController struct{}

func SelectTargetPermanentController() PlayerSelector { return selectTargetPermanentController{} }
func (s selectTargetPermanentController) Select(ctx *EffectContext) []uuid.UUID {
	g := GameReader(ctx.Game)
	targets := ctx.legacyTargets()

	if len(targets) == 0 {
		return nil
	}
	if game, ok := g.(*Game); ok {
		if view := game.LookupObject(targets[0]); view != nil {
			return []uuid.UUID{view.ViewController()}
		}
	}
	if perm := g.FindPermanent(targets[0]); perm != nil {
		return []uuid.UUID{perm.ControllerID()}
	}
	return nil
}
func (s selectTargetPermanentController) Text() string { return "that permanent's controller" }

type exiledCardManaValue struct{}

// ExiledCardManaValue returns a ValueSource equal to the mana value of the most recently exiled card.
func ExiledCardManaValue() ValueSource { return exiledCardManaValue{} }

func (v exiledCardManaValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)

	if c := g.LastExiledCard(); c != nil {
		return c.ManaCost().CMC()
	}
	return 0
}

func (v exiledCardManaValue) Text() string { return "the exiled card's mana value" }

type targetPermanentManaValue struct{}

// TargetPermanentManaValue returns a ValueSource equal to the mana value of targets[0].
func TargetPermanentManaValue() ValueSource { return targetPermanentManaValue{} }

func (v targetPermanentManaValue) Resolve(ctx *EffectContext) int {
	g := GameReader(ctx.Game)
	targets := ctx.legacyTargets()

	if len(targets) == 0 {
		return 0
	}
	if p := g.FindPermanent(targets[0]); p != nil && p.Card != nil {
		return p.Card.ManaCost().CMC()
	}
	if game, ok := g.(*Game); ok {
		if lki := game.LKI(targets[0]); lki != nil && lki.Snapshot != nil && lki.Snapshot.Card != nil {
			return lki.Snapshot.Card.ManaCost().CMC()
		}
	}
	return 0
}

func (v targetPermanentManaValue) Text() string { return "that creature's mana value" }

type exileEventSourceEffect struct{}

// ExileEventSourceEffect exiles the permanent/card that caused the triggering event from the graveyard.
func ExileEventSourceEffect() Effect { return &exileEventSourceEffect{} }

func (e *exileEventSourceEffect) Text() string                 { return "exile that creature" }
func (e *exileEventSourceEffect) Properties() EffectProperties { return EffectProperties{} }

func (e *exileEventSourceEffect) Apply(ctx *EffectContext) error {
	cardID := ctx.Game.EventSourceID()
	for _, p := range ctx.Game.AllPlayers() {
		if card, ok := ctx.Game.MoveFromGraveyard(p.PlayerID(), cardID, ZoneExile); ok {
			ctx.Game.ExileCard(card, ctx.SourceID)
			return nil
		}
	}
	return nil
}

type theFallenUpkeepEffect struct{}

// TheFallenUpkeepEffect deals 1 damage to each opponent and planeswalker the source has dealt damage to this game.
func TheFallenUpkeepEffect() Effect { return &theFallenUpkeepEffect{} }

func (e *theFallenUpkeepEffect) Text() string {
	return "deals 1 damage to each opponent and planeswalker it has dealt damage to this game"
}
func (e *theFallenUpkeepEffect) Properties() EffectProperties { return EffectProperties{} }

func (e *theFallenUpkeepEffect) Apply(ctx *EffectContext) error {
	g := ctx.Game
	sourceID := ctx.SourceID
	controller := ctx.Controller
	for _, p := range g.AllPlayers() {
		if p.PlayerID() != controller && g.HasDealtDamageToPlayer(sourceID, p.PlayerID()) {
			g.DealDamageToPlayer(p, 1, sourceID)
		}
	}
	for _, perm := range g.zones.battlefield {
		if perm.HasType(TypePlaneswalker) && perm.ControllerID() != controller && g.HasDealtDamageToPermanent(sourceID, perm.ID()) {
			g.DealDamageToPermanent(perm, 1, sourceID)
		}
	}
	return nil
}

// StaticInt reads constant values without an execution context.
func StaticInt(value ValueSource) (int, bool) {
	switch v := value.(type) {
	case fixedValue:
		return v.n, true
	case addValue:
		a, okA := StaticInt(v.a)
		b, okB := StaticInt(v.b)
		if !okA || !okB {
			return 0, false
		}
		return a + b, true
	case mulValue:
		a, okA := StaticInt(v.a)
		b, okB := StaticInt(v.b)
		if !okA || !okB {
			return 0, false
		}
		return a * b, true
	default:
		return 0, false
	}
}
