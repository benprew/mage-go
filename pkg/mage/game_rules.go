package mage

import (
	"maps"
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/catalog"
	. "github.com/benprew/mage-go/pkg/mage/core"
)

// GameRules manages all game-rule modifier state: spell costs, mana conversion,
// untap limits, hand size, land plays, and per-player rule flags like Lich,
// Channel, Sanctuary, and minimum life. It is owned by EffectManager and
// exposed as a public field.
type GameRules struct {
	ManaConversion           map[Color]Color         // from color -> to color (Sunglasses of Urza)
	SpellCostIncreases       map[Color]int           // color -> additional generic cost for spells of that color
	SpellCostReductions      map[Color]int           // color -> generic cost reduction for spells of that color
	SpellTypeCostReductions  map[CardType]int        // type -> generic cost reduction for spells of that type
	LandUntapMax             int                     // -1 = no limit; >= 0 = max lands that may untap per turn
	ArtifactUntapMax         int                     // -1 = no limit; >= 0 = max artifacts that may untap per turn
	CreatureUntapMax         int                     // -1 = no limit; >= 0 = max creatures that may untap per turn
	UnlimitedLandPlays       bool                    // true if a player can play unlimited lands (Fastbond)
	sanctuaryActive          map[uuid.UUID]bool      // player -> if true, only flying/islandwalk can attack them
	lichActive               map[uuid.UUID]uuid.UUID // player -> source permanent ID of active Lich
	skipNextDraw             map[uuid.UUID]bool      // player -> if true, skip normal draw in draw step
	channelActive            map[uuid.UUID]bool      // players with Channel active this turn
	minimumLife              map[uuid.UUID]bool      // players whose life can't go below 1 (Ali from Cairo)
	maxHandSize              map[uuid.UUID]int       // player -> max hand size override (Cursed Rack)
	expansionCastBlock       []string                // set codes blocked from casting/playing
	NullifiedLandwalks       map[Attr]bool           // landwalk attrs that are nullified (Great Wall, etc.)
	ActivationCostReductions map[uuid.UUID]int       // permanent ID → generic mana reduction for activated abilities
	entersTappedRules        []func(*Permanent) bool // filters registered by continuous effects (Kismet, etc.)
	untapRestrictions        []untapRestriction
	SpellCostReducers        []SpellCostReducer          // conditional generic-cost reducers registered each Apply() cycle
	SpellCostIncreasers      []SpellCostReducer          // conditional generic-cost increasers registered each Apply() cycle
	UncounterableFilters     []uncounterableEntry        // static "can't be countered" filters (Allosaurus Shepherd, Vexing Shusher)
	FlashGrants              []flashGrantEntry           // continuous "you may cast X spells as though they had flash" grants (Rattlechains, Vedalken Orrery, Leyline of Anticipation)
	cantCastSpells           map[uuid.UUID]bool          // players forbidden from casting spells this Apply() cycle (Angelic Arbiter, etc.)
	revealedTopCard          map[uuid.UUID]bool          // players playing with top card of library revealed (Future Sight, Oracle of Mul Daya). Per Apply() cycle.
	playLandsFromZones       map[uuid.UUID]map[Zone]bool // player -> zones (other than hand) from which lands may be played. Per Apply() cycle.
	additionalLandPlays      map[uuid.UUID]int           // per-cycle additional land-play allowance from static abilities (Azusa, Oracle of Mul Daya).
	cantPlayLands            bool                        // true if players can't play lands (Worms of the Earth)
	landsCantEnter           bool                        // true if lands can't enter the battlefield (Worms of the Earth)
	deepWaterActive          map[uuid.UUID]bool          // player -> if true, lands they control produce {U} instead of other types (Deep Water)
}

type untapRestriction struct {
	filter  ObjectFilter
	ability AbilityContext
}

// flashGrantEntry stores a flash permission. A zero Player applies the
// permission to all players. A zero Filter matches all cards.
type flashGrantEntry struct {
	SourceID uuid.UUID
	Player   uuid.UUID
	Filter   ObjectFilter
}

// NewGameRules creates a GameRules with writable public maps.
func NewGameRules() *GameRules {
	return &GameRules{
		LandUntapMax:             -1,
		ArtifactUntapMax:         -1,
		CreatureUntapMax:         -1,
		ManaConversion:           make(map[Color]Color),
		SpellCostIncreases:       make(map[Color]int),
		SpellCostReductions:      make(map[Color]int),
		SpellTypeCostReductions:  make(map[CardType]int),
		NullifiedLandwalks:       make(map[Attr]bool),
		ActivationCostReductions: make(map[uuid.UUID]int),
	}
}

// Clone copies rule state for a simulation. Both games can use the same filters.
func (r *GameRules) Clone() *GameRules {
	clone := &GameRules{
		ManaConversion:           cloneWritableRuleMap(r.ManaConversion),
		SpellCostIncreases:       cloneWritableRuleMap(r.SpellCostIncreases),
		SpellCostReductions:      cloneWritableRuleMap(r.SpellCostReductions),
		SpellTypeCostReductions:  cloneWritableRuleMap(r.SpellTypeCostReductions),
		LandUntapMax:             r.LandUntapMax,
		ArtifactUntapMax:         r.ArtifactUntapMax,
		CreatureUntapMax:         r.CreatureUntapMax,
		UnlimitedLandPlays:       r.UnlimitedLandPlays,
		sanctuaryActive:          clonePopulatedRuleMap(r.sanctuaryActive),
		lichActive:               clonePopulatedRuleMap(r.lichActive),
		skipNextDraw:             clonePopulatedRuleMap(r.skipNextDraw),
		channelActive:            clonePopulatedRuleMap(r.channelActive),
		minimumLife:              clonePopulatedRuleMap(r.minimumLife),
		maxHandSize:              clonePopulatedRuleMap(r.maxHandSize),
		NullifiedLandwalks:       cloneWritableRuleMap(r.NullifiedLandwalks),
		ActivationCostReductions: cloneWritableRuleMap(r.ActivationCostReductions),
		untapRestrictions:        slices.Clone(r.untapRestrictions),
	}
	if len(r.SpellCostReducers) > 0 {
		clone.SpellCostReducers = slices.Clone(r.SpellCostReducers)
	}
	if len(r.SpellCostIncreasers) > 0 {
		clone.SpellCostIncreasers = slices.Clone(r.SpellCostIncreasers)
	}
	if len(r.expansionCastBlock) > 0 {
		clone.expansionCastBlock = slices.Clone(r.expansionCastBlock)
	}
	return clone
}

func cloneWritableRuleMap[K comparable, V any](src map[K]V) map[K]V {
	clone := make(map[K]V, len(src))
	maps.Copy(clone, src)
	return clone
}

func clonePopulatedRuleMap[K comparable, V any](src map[K]V) map[K]V {
	if len(src) == 0 {
		return nil
	}
	return cloneWritableRuleMap(src)
}

// ResetPerCycle resets all state that is recomputed each Apply() cycle.
func (r *GameRules) ResetPerCycle() {
	r.LandUntapMax = -1
	r.ArtifactUntapMax = -1
	r.CreatureUntapMax = -1
	r.UnlimitedLandPlays = false
	clear(r.maxHandSize)
	clear(r.SpellCostIncreases)
	clear(r.SpellCostReductions)
	clear(r.SpellTypeCostReductions)
	clear(r.ManaConversion)
	clear(r.minimumLife)
	r.expansionCastBlock = r.expansionCastBlock[:0]
	clear(r.NullifiedLandwalks)
	clear(r.ActivationCostReductions)
	r.entersTappedRules = r.entersTappedRules[:0]
	clear(r.untapRestrictions)
	r.untapRestrictions = r.untapRestrictions[:0]
	r.SpellCostReducers = r.SpellCostReducers[:0]
	r.SpellCostIncreasers = r.SpellCostIncreasers[:0]
	r.UncounterableFilters = r.UncounterableFilters[:0]
	r.FlashGrants = r.FlashGrants[:0]
	clear(r.cantCastSpells)
	clear(r.revealedTopCard)
	clear(r.playLandsFromZones)
	clear(r.additionalLandPlays)
	r.cantPlayLands = false
	r.landsCantEnter = false
}

// AddRevealedTopCard marks playerID as playing with the top card of their
// library revealed for this Apply() cycle. Cleared by ResetPerCycle.
func (r *GameRules) AddRevealedTopCard(playerID uuid.UUID) {
	if r.revealedTopCard == nil {
		r.revealedTopCard = make(map[uuid.UUID]bool)
	}
	r.revealedTopCard[playerID] = true
}

// IsTopCardRevealed reports whether the given player is currently playing
// with the top card of their library revealed.
func (r *GameRules) IsTopCardRevealed(playerID uuid.UUID) bool {
	return r.revealedTopCard[playerID]
}

// AddPlayLandsFromZone permits playerID to play lands from the given zone
// (in addition to their hand) for this Apply() cycle. Cleared by
// ResetPerCycle.
func (r *GameRules) AddPlayLandsFromZone(playerID uuid.UUID, zone Zone) {
	if r.playLandsFromZones == nil {
		r.playLandsFromZones = make(map[uuid.UUID]map[Zone]bool)
	}
	zones := r.playLandsFromZones[playerID]
	if zones == nil {
		zones = make(map[Zone]bool)
		r.playLandsFromZones[playerID] = zones
	}
	zones[zone] = true
}

// CanPlayLandsFromZone reports whether playerID may currently play lands
// from the given zone. Hand is always permitted; other zones require an
// active continuous-effect grant.
func (r *GameRules) CanPlayLandsFromZone(playerID uuid.UUID, zone Zone) bool {
	if zone == ZoneHand {
		return true
	}
	zones := r.playLandsFromZones[playerID]
	if zones == nil {
		return false
	}
	return zones[zone]
}

// AddAdditionalLandPlay registers an additional land play allowance for the
// player from a static ability for this Apply() cycle. This stacks with
// per-turn grants from spells (GrantExtraLandPlay) and is recomputed each
// Apply() so it auto-clears with the source.
func (r *GameRules) AddAdditionalLandPlay(playerID uuid.UUID, n int) {
	if n <= 0 {
		return
	}
	if r.additionalLandPlays == nil {
		r.additionalLandPlays = make(map[uuid.UUID]int)
	}
	r.additionalLandPlays[playerID] += n
}

// AdditionalLandPlays returns the per-cycle static additional land-play
// allowance for the given player.
func (r *GameRules) AdditionalLandPlays(playerID uuid.UUID) int {
	return r.additionalLandPlays[playerID]
}

// AddCantCastSpells registers a continuous "this player can't cast spells"
// rule for this Apply() cycle. Used by Angelic Arbiter and similar global
// restrictions. Cleared by ResetPerCycle.
func (r *GameRules) AddCantCastSpells(playerID uuid.UUID) {
	if r.cantCastSpells == nil {
		r.cantCastSpells = make(map[uuid.UUID]bool)
	}
	r.cantCastSpells[playerID] = true
}

// PlayerCantCastSpells reports whether the given player is currently
// forbidden from casting spells by an active continuous effect.
func (r *GameRules) PlayerCantCastSpells(playerID uuid.UUID) bool {
	return r.cantCastSpells[playerID]
}

// AddFlashGrant registers a flash permission for the current effect cycle.
// A zero player ID applies the permission to all players.
func (r *GameRules) AddFlashGrant(sourceID, player uuid.UUID, filter ObjectFilter) {
	r.FlashGrants = append(r.FlashGrants, flashGrantEntry{SourceID: sourceID, Player: player, Filter: filter})
}

// HasFlashGrant reports if a player can cast the card as though it had flash.
func (r *GameRules) HasFlashGrant(g *Game, player uuid.UUID, card *Card) bool {
	for _, grant := range r.FlashGrants {
		if grant.Player != uuid.Nil() && grant.Player != player {
			continue
		}
		ability := AbilityContext{SourceID: grant.SourceID, Controller: grant.Player}
		if source := g.FindPermanent(grant.SourceID); source != nil {
			ability.Controller = source.ControllerID()
		}
		if grant.Filter.Match(card, g, ability) {
			return true
		}
	}
	return false
}

// AddUncounterableFilter registers a "can't be countered" filter for this
// Apply() cycle. Cleared by ResetPerCycle.
func (r *GameRules) AddUncounterableFilter(sourceID uuid.UUID, filter UncounterableFilter) {
	r.UncounterableFilters = append(r.UncounterableFilters, uncounterableEntry{SourceID: sourceID, Filter: filter})
}

// AddSpellCostReducer registers a conditional spell-cost reducer for this
// Apply() cycle. Cleared by ResetPerCycle.
func (r *GameRules) AddSpellCostReducer(red SpellCostReducer) {
	r.SpellCostReducers = append(r.SpellCostReducers, red)
}

// AddSpellCostIncreaser registers a conditional spell-cost increaser for this
// Apply() cycle. Cleared by ResetPerCycle.
func (r *GameRules) AddSpellCostIncreaser(inc SpellCostReducer) {
	r.SpellCostIncreasers = append(r.SpellCostIncreasers, inc)
}

// AddEntersTappedRule registers a filter that causes matching permanents to enter tapped.
func (r *GameRules) AddEntersTappedRule(f func(*Permanent) bool) {
	r.entersTappedRules = append(r.entersTappedRules, f)
}

// ShouldEnterTapped returns true if any registered rule says this permanent enters tapped.
func (r *GameRules) ShouldEnterTapped(perm *Permanent) bool {
	for _, f := range r.entersTappedRules {
		if f(perm) {
			return true
		}
	}
	return false
}

// ClearEndOfTurn resets all turn-scoped game rule state.
func (r *GameRules) ClearEndOfTurn() {
	clear(r.channelActive)
	clear(r.deepWaterActive)
}

// SyncManaConversions syncs mana conversion state to all player mana pools.
func (r *GameRules) SyncManaConversions(players []Player) {
	for _, p := range players {
		if len(r.ManaConversion) > 0 {
			p.ManaPool().ManaConversions = r.ManaConversion
		} else {
			p.ManaPool().ManaConversions = nil
		}
	}
}

// ---------------------------------------------------------------------------
// Sanctuary (Island Sanctuary)
// ---------------------------------------------------------------------------

// SetSanctuaryActive marks a player as protected by Island Sanctuary.
func (r *GameRules) SetSanctuaryActive(playerID uuid.UUID) {
	if r.sanctuaryActive == nil {
		r.sanctuaryActive = make(map[uuid.UUID]bool)
	}
	r.sanctuaryActive[playerID] = true
}

// IsSanctuaryActive returns true if the player is protected by Island Sanctuary.
func (r *GameRules) IsSanctuaryActive(playerID uuid.UUID) bool {
	return r.sanctuaryActive[playerID]
}

// ClearSanctuary clears Island Sanctuary protection for a player.
func (r *GameRules) ClearSanctuary(playerID uuid.UUID) {
	delete(r.sanctuaryActive, playerID)
}

// ---------------------------------------------------------------------------
// Lich
// ---------------------------------------------------------------------------

// SetLichActive records the source permanent ID of a Lich controlled by playerID.
func (r *GameRules) SetLichActive(playerID, sourceID uuid.UUID) {
	if r.lichActive == nil {
		r.lichActive = make(map[uuid.UUID]uuid.UUID)
	}
	r.lichActive[playerID] = sourceID
}

// IsLichActive returns true if the player has an active Lich still on the battlefield.
func (r *GameRules) IsLichActive(g *Game, playerID uuid.UUID) bool {
	sourceID, ok := r.lichActive[playerID]
	if !ok {
		return false
	}
	return g.FindPermanent(sourceID) != nil
}

// ClearLich clears Lich replacement effects for a player.
func (r *GameRules) ClearLich(playerID uuid.UUID) {
	delete(r.lichActive, playerID)
}

// ---------------------------------------------------------------------------
// Skip Draw
// ---------------------------------------------------------------------------

// SetSkipNextDraw marks a player to skip their next draw step draw.
func (r *GameRules) SetSkipNextDraw(playerID uuid.UUID) {
	if r.skipNextDraw == nil {
		r.skipNextDraw = make(map[uuid.UUID]bool)
	}
	r.skipNextDraw[playerID] = true
}

// ShouldSkipDraw returns true and clears the flag if the player should skip their draw.
func (r *GameRules) ShouldSkipDraw(playerID uuid.UUID) bool {
	if r.skipNextDraw[playerID] {
		delete(r.skipNextDraw, playerID)
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Mana Conversion
// ---------------------------------------------------------------------------

// SetManaConversion sets a mana color conversion (e.g. Red→White for Sunglasses of Urza).
func (r *GameRules) SetManaConversion(from, to Color) {
	r.ManaConversion[from] = to
}

// GetManaConversion returns the converted color for a given color, if any.
func (r *GameRules) GetManaConversion(from Color) (Color, bool) {
	to, ok := r.ManaConversion[from]
	return to, ok
}

// ClearManaConversion clears all mana conversions.
func (r *GameRules) ClearManaConversion() {
	r.ManaConversion = make(map[Color]Color)
}

// ---------------------------------------------------------------------------
// Channel
// ---------------------------------------------------------------------------

// SetChannelActive marks a player as having Channel active this turn.
func (r *GameRules) SetChannelActive(playerID uuid.UUID) {
	if r.channelActive == nil {
		r.channelActive = make(map[uuid.UUID]bool)
	}
	r.channelActive[playerID] = true
}

// IsChannelActive returns true if the player has Channel active.
func (r *GameRules) IsChannelActive(playerID uuid.UUID) bool {
	return r.channelActive[playerID]
}

// ClearChannelActive clears Channel state (called at end of turn).
func (r *GameRules) ClearChannelActive() {
	clear(r.channelActive)
}

// ---------------------------------------------------------------------------
// Minimum Life (Ali from Cairo)
// ---------------------------------------------------------------------------

// SetMinimumLife marks a player as having minimum-life protection (Ali from Cairo).
func (r *GameRules) SetMinimumLife(playerID uuid.UUID) {
	if r.minimumLife == nil {
		r.minimumLife = make(map[uuid.UUID]bool)
	}
	r.minimumLife[playerID] = true
}

// IsMinimumLifeActive returns true if the player's life can't go below 1.
func (r *GameRules) IsMinimumLifeActive(playerID uuid.UUID) bool {
	return r.minimumLife[playerID]
}

// ClearMinimumLife resets minimum-life state (called when effect source leaves).
func (r *GameRules) ClearMinimumLife() {
	clear(r.minimumLife)
}

// ---------------------------------------------------------------------------
// Expansion Blocking (City in a Bottle, Golgothian Sylex)
// ---------------------------------------------------------------------------

// AddExpansionCastBlock registers a set code as blocked from casting/playing.
func (r *GameRules) AddExpansionCastBlock(setCode string) {
	r.expansionCastBlock = append(r.expansionCastBlock, setCode)
}

// IsCardExpansionBlocked returns true if the named card belongs to any blocked set.
func (r *GameRules) IsCardExpansionBlocked(cardName string) bool {
	for _, setCode := range r.expansionCastBlock {
		if catalog.Global().CardInSet(setCode, cardName) {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------
// Hand Size
// ---------------------------------------------------------------------------

// SetMaxHandSize sets the max hand size override for a player.
func (r *GameRules) SetMaxHandSize(playerID uuid.UUID, size int) {
	if r.maxHandSize == nil {
		r.maxHandSize = make(map[uuid.UUID]int)
	}
	r.maxHandSize[playerID] = size
}

// SetNoMaximumHandSize removes the player's maximum hand size while the
// continuous effect that calls it remains active.
func (r *GameRules) SetNoMaximumHandSize(playerID uuid.UUID) {
	r.SetMaxHandSize(playerID, -1)
}

// MaxHandSize returns the max hand size for a player (default 7).
func (r *GameRules) MaxHandSize(playerID uuid.UUID) int {
	if size, ok := r.maxHandSize[playerID]; ok {
		return size
	}
	return 7
}

// ---------------------------------------------------------------------------
// Spell Cost Queries
// ---------------------------------------------------------------------------

// SpellCostIncrease returns the additional generic cost for spells of the given color.
func (r *GameRules) SpellCostIncrease(c Color) int {
	return r.SpellCostIncreases[c]
}

// SpellCostReduction returns the generic cost reduction for spells of the given color.
func (r *GameRules) SpellCostReduction(c Color) int {
	return r.SpellCostReductions[c]
}

// SpellTypeCostReduction returns the generic cost reduction for spells of the given type.
func (r *GameRules) SpellTypeCostReduction(t CardType) int {
	return r.SpellTypeCostReductions[t]
}

// ---------------------------------------------------------------------------
// Landwalk Nullification (Great Wall, Crevasse, Deadfall, Quagmire, Undertow)
// ---------------------------------------------------------------------------

// NullifyLandwalk marks a landwalk attr as nullified (can be blocked as though
// the creature didn't have it).
func (r *GameRules) NullifyLandwalk(kw Attr) {
	r.NullifiedLandwalks[kw] = true
}

// IsLandwalkNullified returns true if the given landwalk attr is nullified.
func (r *GameRules) IsLandwalkNullified(kw Attr) bool {
	return r.NullifiedLandwalks[kw]
}

// ---------------------------------------------------------------------------
// Land Entry Restrictions (Worms of the Earth)
// ---------------------------------------------------------------------------

// SetCantPlayLands sets whether players can play lands during this Apply() cycle.
func (r *GameRules) SetCantPlayLands(val bool) {
	r.cantPlayLands = val
}

// CantPlayLands reports whether players are prohibited from playing lands.
func (r *GameRules) CantPlayLands() bool {
	return r.cantPlayLands
}

// SetLandsCantEnter sets whether lands cannot enter the battlefield during this Apply() cycle.
func (r *GameRules) SetLandsCantEnter(val bool) {
	r.landsCantEnter = val
}

// LandsCantEnter reports whether lands are prohibited from entering the battlefield.
func (r *GameRules) LandsCantEnter() bool {
	return r.landsCantEnter
}

// ---------------------------------------------------------------------------
// Deep Water
// ---------------------------------------------------------------------------

// SetDeepWaterActive sets whether lands controlled by playerID produce {U} this turn.
func (r *GameRules) SetDeepWaterActive(playerID uuid.UUID) {
	if r.deepWaterActive == nil {
		r.deepWaterActive = make(map[uuid.UUID]bool)
	}
	r.deepWaterActive[playerID] = true
}

// IsDeepWaterActive reports whether Deep Water is active for playerID.
func (r *GameRules) IsDeepWaterActive(playerID uuid.UUID) bool {
	return r.deepWaterActive != nil && r.deepWaterActive[playerID]
}
