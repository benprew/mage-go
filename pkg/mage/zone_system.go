package mage

import (
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage/core"
)

// ZoneSystem manages the battlefield, exile zone, Last-Known Information (LKI),
// and zone transition bookkeeping.
type ZoneSystem struct {
	battlefield              []*Permanent
	exile                    []ExiledCard
	enteringPermanent        *Permanent
	lki                      map[uuid.UUID]*PermanentLKI
	castFromExilePermissions []CastableFromExilePermission
	exileInsteadCards        map[uuid.UUID]uuid.UUID
	worldClock               uint64
}

// NewZoneSystem creates an initialized ZoneSystem.
func NewZoneSystem() ZoneSystem {
	return ZoneSystem{
		exileInsteadCards: make(map[uuid.UUID]uuid.UUID),
	}
}

// Clone creates an independent copy of the zone state.
func (zs *ZoneSystem) Clone() ZoneSystem {
	return zs.clone(newGameCloneContext())
}

func (zs *ZoneSystem) clone(ctx *gameCloneContext) ZoneSystem {
	clone := ZoneSystem{worldClock: zs.worldClock}
	if zs.battlefield != nil {
		clone.battlefield = make([]*Permanent, len(zs.battlefield))
		for i, permanent := range zs.battlefield {
			clone.battlefield[i] = ctx.permanent(permanent)
		}
	}

	// Deep copy exile zone.
	if len(zs.exile) > 0 {
		clone.exile = make([]ExiledCard, len(zs.exile))
		for i, ec := range zs.exile {
			clone.exile[i] = ExiledCard{
				Card:       ctx.card(ec.Card),
				ExiledBy:   ec.ExiledBy,
				FaceDown:   ec.FaceDown,
				RevealedTo: slices.Clone(ec.RevealedTo),
			}
		}
	}

	if zs.enteringPermanent != nil {
		clone.enteringPermanent = ctx.permanent(zs.enteringPermanent)
	}

	// Deep copy LKI snapshots.
	if len(zs.lki) > 0 {
		clone.lki = make(map[uuid.UUID]*PermanentLKI, len(zs.lki))
		for id, snapshot := range zs.lki {
			if snapshot == nil {
				continue
			}
			clone.lki[id] = ctx.cloneLKI(snapshot)
		}
	}

	if len(zs.castFromExilePermissions) > 0 {
		clone.castFromExilePermissions = slices.Clone(zs.castFromExilePermissions)
	}

	clone.exileInsteadCards = cloneNonNilMap(zs.exileInsteadCards)

	return clone
}

func (ctx *gameCloneContext) cloneLKI(snapshot *PermanentLKI) *PermanentLKI {
	if snapshot == nil {
		return nil
	}
	cloned := *snapshot
	cloned.Snapshot = ctx.permanent(snapshot.Snapshot)
	cloned.combatOpponents = slices.Clone(snapshot.combatOpponents)
	cloned.previous = ctx.cloneLKI(snapshot.previous)
	return &cloned
}

// Battlefield returns the raw battlefield permanents slice.
func (zs *ZoneSystem) Battlefield() []*Permanent {
	return zs.battlefield
}

// FindPermanent finds a permanent by ID on the battlefield.
// Phased-out permanents are invisible.
func (zs *ZoneSystem) FindPermanent(id uuid.UUID) *Permanent {
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if p.ID() == id {
			return p
		}
	}
	if zs.enteringPermanent != nil && zs.enteringPermanent.ID() == id {
		return zs.enteringPermanent
	}
	return nil
}

// FindPermanentIncludingPhased finds a permanent by ID even if phased out.
func (zs *ZoneSystem) FindPermanentIncludingPhased(id uuid.UUID) *Permanent {
	for _, p := range zs.battlefield {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

// FindPermanentByName finds a permanent by name on the battlefield (first match).
// Phased-out permanents are invisible.
func (zs *ZoneSystem) FindPermanentByName(name string, controller uuid.UUID) *Permanent {
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if p.Name() == name && p.ControllerID() == controller {
			return p
		}
	}
	return nil
}

// AnyBattlefield returns true if any permanent on the battlefield matches f.
// Phased-out permanents are invisible.
func (zs *ZoneSystem) AnyBattlefield(f ObjectFilter, g *Game, contexts ...AbilityContext) bool {
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if f.Match(p, g, contexts...) {
			return true
		}
	}
	return false
}

// FilterBattlefield returns all permanents on the battlefield matching f.
// Phased-out permanents are invisible.
func (zs *ZoneSystem) FilterBattlefield(f ObjectFilter, g *Game, contexts ...AbilityContext) []*Permanent {
	var result []*Permanent
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if f.Match(p, g, contexts...) {
			result = append(result, p)
		}
	}
	return result
}

// CountBattlefield returns the number of permanents on the battlefield matching f.
// Phased-out permanents are invisible.
func (zs *ZoneSystem) CountBattlefield(f ObjectFilter, g *Game, contexts ...AbilityContext) int {
	n := 0
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if f.Match(p, g, contexts...) {
			n++
		}
	}
	return n
}

// AllBattlefield returns all permanents on the battlefield.
func (zs *ZoneSystem) AllBattlefield() []*Permanent {
	return zs.battlefield
}

// MutablePermanent returns a permanent that can be changed.
// Phased-out permanents are not visible.
func (zs *ZoneSystem) MutablePermanent(id uuid.UUID) *Permanent {
	for _, p := range zs.battlefield {
		if p.PhasedOut {
			continue
		}
		if p.ID() == id {
			return p
		}
	}
	if zs.enteringPermanent != nil && zs.enteringPermanent.ID() == id {
		return zs.enteringPermanent
	}
	return nil
}

// MutablePermanentIncludingPhased is the mutable counterpart to
// FindPermanentIncludingPhased.
func (zs *ZoneSystem) MutablePermanentIncludingPhased(id uuid.UUID) *Permanent {
	for _, p := range zs.battlefield {
		if p.ID() == id {
			return p
		}
	}
	return nil
}

// AddToBattlefield appends permanents directly to the battlefield without ETB processing.
func (zs *ZoneSystem) AddToBattlefield(perms ...*Permanent) {
	var worldTime uint64
	for _, perm := range perms {
		if perm != nil && perm.Card != nil {
			zs.recordWorldType(perm, &worldTime)
		}
	}
	zs.battlefield = append(zs.battlefield, perms...)
}

// TruncateBattlefield truncates the battlefield to the given length (for undo snapshots).
func (zs *ZoneSystem) TruncateBattlefield(n int) {
	if n < len(zs.battlefield) {
		zs.battlefield = zs.battlefield[:n]
	}
}

// AddPermanent adds a permanent to the battlefield during ETB resolution.
func (zs *ZoneSystem) AddPermanent(perm *Permanent) {
	var worldTime uint64
	zs.addPermanent(perm, &worldTime)
}

func (zs *ZoneSystem) addPermanent(perm *Permanent, worldTime *uint64) {
	zs.recordWorldType(perm, worldTime)
	zs.battlefield = append(zs.battlefield, perm)
}

// recordWorldType gives permanents that acquire world in one event the same time.
func (zs *ZoneSystem) recordWorldType(perm *Permanent, worldTime *uint64) {
	if !perm.HasSuperType(core.SuperWorld) {
		perm.worldSince = 0
	} else if perm.worldSince == 0 {
		if *worldTime == 0 {
			zs.worldClock++
			*worldTime = zs.worldClock
		}
		perm.worldSince = *worldTime
	}
}

// RemovePermanent removes a permanent from the battlefield by ID.
func (zs *ZoneSystem) RemovePermanent(id uuid.UUID) (*Permanent, bool) {
	for i, p := range zs.battlefield {
		if p.ID() == id {
			zs.battlefield = append(zs.battlefield[:i], zs.battlefield[i+1:]...)
			return p, true
		}
	}
	return nil, false
}

// PhaseOut phases the permanent with the given ID out of the battlefield, along
// with any Auras and Equipment attached to it (CR 702.26f, "phasing out
// indirectly").
func (zs *ZoneSystem) PhaseOut(id uuid.UUID) []uuid.UUID {
	return zs.PhaseOutUntilLeaves(id, uuid.Nil())
}

// PhaseOutUntilLeaves phases the permanent out until sourceID leaves the
// battlefield. When sourceID is non-nil, the permanent does not phase in during
// its controller's untap step.
func (zs *ZoneSystem) PhaseOutUntilLeaves(id, sourceID uuid.UUID) []uuid.UUID {
	perm := zs.MutablePermanent(id)
	if perm == nil {
		return nil
	}
	perm.PhasedOut = true
	perm.PhasedOutIndirectly = false
	perm.PhasedOutUntilSourceLeaves = sourceID
	phased := []uuid.UUID{id}
	for _, p := range zs.battlefield {
		if p.PhasedOut || p.AttachedTo != id {
			continue
		}
		if !p.HasSubType("Aura") && !p.HasSubType("Equipment") {
			continue
		}
		att := zs.MutablePermanent(p.ID())
		if att == nil {
			continue
		}
		att.PhasedOut = true
		att.PhasedOutIndirectly = true
		att.PhasedOutUntilSourceLeaves = sourceID
		phased = append(phased, att.ID())
	}
	return phased
}

// PhaseIn phases the given permanents back onto the battlefield. IDs that are
// not currently phased out are skipped.
func (zs *ZoneSystem) PhaseIn(ids []uuid.UUID) {
	for _, id := range ids {
		perm := zs.MutablePermanentIncludingPhased(id)
		if perm != nil && perm.PhasedOut {
			perm.PhasedOut = false
			perm.PhasedOutIndirectly = false
			perm.PhasedOutUntilSourceLeaves = uuid.Nil()
		}
	}
}

// EnteringPermanent returns the permanent currently being put onto the battlefield.
func (zs *ZoneSystem) EnteringPermanent() *Permanent {
	return zs.enteringPermanent
}

// SetEnteringPermanent sets the permanent currently being put onto the battlefield.
func (zs *ZoneSystem) SetEnteringPermanent(p *Permanent) {
	zs.enteringPermanent = p
}

// ClearEnteringPermanent clears the entering permanent reference.
func (zs *ZoneSystem) ClearEnteringPermanent() {
	zs.enteringPermanent = nil
}

// Exile returns the full exile zone slice.
func (zs *ZoneSystem) Exile() []ExiledCard {
	return zs.exile
}

// ExileCard moves a card to the exile zone face up.
func (zs *ZoneSystem) ExileCard(card *Card, exiledBy uuid.UUID) {
	zs.exile = append(zs.exile, ExiledCard{Card: card, ExiledBy: exiledBy})
}

// ExileCardFaceDown moves a card to the exile zone face down.
func (zs *ZoneSystem) ExileCardFaceDown(card *Card, exiledBy uuid.UUID, revealedTo ...uuid.UUID) {
	rev := slices.Clone(revealedTo)
	zs.exile = append(zs.exile, ExiledCard{
		Card:       card,
		ExiledBy:   exiledBy,
		FaceDown:   true,
		RevealedTo: rev,
	})
}

// RevealExiledCardTo grants player permission to inspect a face-down exiled card.
func (zs *ZoneSystem) RevealExiledCardTo(cardID, playerID uuid.UUID) {
	for i := range zs.exile {
		if zs.exile[i].Card.ID() != cardID {
			continue
		}
		ec := &zs.exile[i]
		if !ec.FaceDown {
			return
		}
		if slices.Contains(ec.RevealedTo, playerID) {
			return
		}
		ec.RevealedTo = append(ec.RevealedTo, playerID)
		return
	}
}

// FindExiledCard finds an exiled card by its ID.
func (zs *ZoneSystem) FindExiledCard(cardID uuid.UUID) *ExiledCard {
	for i := range zs.exile {
		if zs.exile[i].Card.ID() == cardID {
			return &zs.exile[i]
		}
	}
	return nil
}

// RemoveFromExile removes a card from exile by ID and returns it.
func (zs *ZoneSystem) RemoveFromExile(cardID uuid.UUID) (*Card, bool) {
	for i, ec := range zs.exile {
		if ec.Card.ID() == cardID {
			zs.exile = append(zs.exile[:i], zs.exile[i+1:]...)
			return ec.Card, true
		}
	}
	return nil, false
}

// RemoveExiledCardBySource removes all exiled cards with the given ExiledBy ID and returns them.
func (zs *ZoneSystem) RemoveExiledCardBySource(exiledBy uuid.UUID) []ExiledCard {
	var found []ExiledCard
	remaining := zs.exile[:0]
	for _, ec := range zs.exile {
		if ec.ExiledBy == exiledBy {
			found = append(found, ec)
		} else {
			remaining = append(remaining, ec)
		}
	}
	zs.exile = remaining
	return found
}

// ReplaceExiledCard replaces an exiled card matching cardID with replacement.
func (zs *ZoneSystem) ReplaceExiledCard(cardID uuid.UUID, replacement *Card) bool {
	for i := range zs.exile {
		if zs.exile[i].Card.ID() == cardID {
			zs.exile = slices.Clone(zs.exile)
			zs.exile[i].Card = replacement
			return true
		}
	}
	return false
}

// GrantCastFromExile records permission for the given player to cast the given exiled card.
func (zs *ZoneSystem) GrantCastFromExile(playerID, cardID uuid.UUID, anyColorMana bool) {
	zs.castFromExilePermissions = append(zs.castFromExilePermissions, CastableFromExilePermission{
		CardID:       cardID,
		PlayerID:     playerID,
		AnyColorMana: anyColorMana,
	})
}

// CastFromExilePermissionFor returns the permission record for the player and card.
func (zs *ZoneSystem) CastFromExilePermissionFor(playerID, cardID uuid.UUID) *CastableFromExilePermission {
	for i := range zs.castFromExilePermissions {
		perm := &zs.castFromExilePermissions[i]
		if perm.PlayerID == playerID && perm.CardID == cardID {
			return perm
		}
	}
	return nil
}

// ClearCastFromExilePermission removes any permission tied to the card.
func (zs *ZoneSystem) ClearCastFromExilePermission(cardID uuid.UUID) {
	kept := zs.castFromExilePermissions[:0]
	for _, perm := range zs.castFromExilePermissions {
		if perm.CardID != cardID {
			kept = append(kept, perm)
		}
	}
	zs.castFromExilePermissions = kept
}

// CastFromExilePermissions returns all active permissions.
func (zs *ZoneSystem) CastFromExilePermissions() []CastableFromExilePermission {
	return zs.castFromExilePermissions
}

// AddExileInstead registers a card ID that should be exiled instead of put into graveyard.
func (zs *ZoneSystem) AddExileInstead(cardID, sourceID uuid.UUID) {
	if zs.exileInsteadCards == nil {
		zs.exileInsteadCards = make(map[uuid.UUID]uuid.UUID)
	}
	zs.exileInsteadCards[cardID] = sourceID
}

// IsExileInstead reports whether the card ID is marked to be exiled instead of going to graveyard.
func (zs *ZoneSystem) IsExileInstead(cardID uuid.UUID) bool {
	if zs.exileInsteadCards == nil {
		return false
	}
	_, ok := zs.exileInsteadCards[cardID]
	return ok
}

// ClearExileInstead clears all exile-instead markers.
func (zs *ZoneSystem) ClearExileInstead() {
	zs.exileInsteadCards = make(map[uuid.UUID]uuid.UUID)
}

// CaptureLKI records an LKI snapshot for a permanent about to leave the battlefield.
func (zs *ZoneSystem) CaptureLKI(p *Permanent, g GameReader) {
	if p == nil {
		return
	}
	if zs.lki == nil {
		zs.lki = make(map[uuid.UUID]*PermanentLKI)
	}
	isToken := p.IsToken
	owner := p.Card.Owner()
	if owner == uuid.Nil() {
		owner = p.ControllerID()
	}
	snap := newGameCloneContext().permanent(p)
	previous := zs.lki[p.ID()]
	if previous != nil && previous.Snapshot != nil && previous.Snapshot.incarnationID == p.incarnationID {
		previous = previous.previous
	}
	zs.lki[p.ID()] = &PermanentLKI{
		ID:        p.ID(),
		Name:      p.Name(),
		Owner:     owner,
		Power:     p.CurrentPower(g),
		Toughness: p.CurrentToughness(g),
		IsToken:   isToken,
		Snapshot:  snap,
		previous:  previous,
	}
}

// LKI returns the last-known-information snapshot for a permanent.
func (zs *ZoneSystem) LKI(id uuid.UUID) *PermanentLKI {
	if zs.lki == nil {
		return nil
	}
	return zs.lki[id]
}

func (zs *ZoneSystem) lkiForIncarnation(id, incarnation uuid.UUID) *PermanentLKI {
	for snapshot := zs.lki[id]; snapshot != nil; snapshot = snapshot.previous {
		if snapshot.Snapshot != nil && snapshot.Snapshot.incarnationID == incarnation {
			return snapshot
		}
	}
	return nil
}

// LKIAbilities returns the captured runtime-abilities of an object from LKI.
func (zs *ZoneSystem) LKIAbilities(id uuid.UUID) []Ability {
	if lki := zs.LKI(id); lki != nil {
		return lki.ViewAbilities()
	}
	return nil
}

// ClearLKI clears all LKI snapshots.
func (zs *ZoneSystem) ClearLKI() {
	zs.lki = nil
}

// LookupObject returns an LKIView for the given object ID, preferring live permanent.
func (zs *ZoneSystem) LookupObject(id uuid.UUID) LKIView {
	if p := zs.FindPermanent(id); p != nil {
		return livePermanentView{p: p}
	}
	if lki := zs.LKI(id); lki != nil {
		return lki
	}
	return nil
}

// ClearEndOfTurn clears turn-scoped zone state (LKI and exile-instead riders).
func (zs *ZoneSystem) ClearEndOfTurn() {
	zs.ClearExileInstead()
	zs.ClearLKI()
}
