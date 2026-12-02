package mage

import (
	"slices"
	"strings"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Ability is the base interface for all abilities.
type Ability interface {
	AbilityID() uuid.UUID
	Type() AbilityType
}

// AbilityContext supplies the source and controller for one evaluation.
type AbilityContext struct {
	SourceID, Controller uuid.UUID
	AbilityIndex         int
	sourceIncarnation    uuid.UUID
	targetGroups         [][]uuid.UUID
	triggerEvent         *GameEvent
}

// BaseAbility provides common ability fields.
type BaseAbility struct {
	id          uuid.UUID
	abilityType AbilityType
}

func (a *BaseAbility) AbilityID() uuid.UUID { return a.id }
func (a *BaseAbility) Type() AbilityType    { return a.abilityType }

// AttributeAbility is a static ability whose behavior uses an attribute.
type AttributeAbility struct {
	BaseAbility
	attribute Attr
	amount    int
}

// NewAttributeAbility creates a static ability for an ability attribute.
func NewAttributeAbility(attribute Attr) *AttributeAbility {
	if !IsAbilityAttr(attribute) {
		panic("mage: attribute does not represent an ability")
	}
	return &AttributeAbility{
		id: uuid.New(), abilityType: AbilityStatic,
		attribute: attribute,
		amount:    1,
	}
}

// Attribute returns the attribute that this ability supplies.
func (a *AttributeAbility) Attribute() Attr { return a.attribute }

// AbilityAttribute returns the attribute of an ability, or zero if it has none.
func AbilityAttribute(a Ability) Attr {
	if provider, ok := UnwrapAbility(a).(interface{ Attribute() Attr }); ok {
		return provider.Attribute()
	}
	return 0
}

// ProtectionAbility grants protection from specific qualities.
type ProtectionAbility struct {
	BaseAbility
	FromColors []Color
	Filter     ObjectFilter
	// ExemptCardID names one card this protection never stops: the Ward that
	// grants it ("This effect doesn't remove this Aura").
	ExemptCardID uuid.UUID
}

// ProtectionFromColor creates a static ability granting protection from a single color.
func ProtectionFromColor(c Color) *ProtectionAbility {
	return &ProtectionAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		FromColors:  []Color{c},
		Filter:      ObjectHasColor(c),
	}
}

// ProtectionFromColors creates a static ability granting protection from multiple colors.
func ProtectionFromColors(cs ...Color) *ProtectionAbility {
	colorSet := make(map[Color]bool, len(cs))
	labels := make([]string, len(cs))
	for i, c := range cs {
		colorSet[c] = true
		labels[i] = c.String()
	}
	return &ProtectionAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		FromColors:  cs,
		Filter: CharacteristicFilter(strings.Join(labels, " and "), func(o ObjectView, _ GameReader) bool {
			for _, col := range o.ViewColors() {
				if colorSet[col] {
					return true
				}
			}
			return false
		}),
	}
}

// ProtectionFromCardType creates a static ability granting protection from a card type
// (e.g. "protection from creatures", "protection from artifacts").
func ProtectionFromCardType(ct CardType) *ProtectionAbility {
	return &ProtectionAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Filter:      ObjectHasType(ct),
	}
}

// ProtectionFromSubType creates a static ability granting protection from a subtype
// (e.g. "protection from Goblins", "protection from Zombies").
func ProtectionFromSubType(subtype string) *ProtectionAbility {
	return &ProtectionAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Filter:      ObjectHasSubtype(subtype),
	}
}

// ProtectionFromAll creates a static ability granting protection from everything
// (e.g. Progenitus). Matches all objects.
func ProtectionFromAll() *ProtectionAbility {
	return &ProtectionAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Filter: CharacteristicFilter("everything", func(ObjectView, GameReader) bool {
			return true
		}),
	}
}

// Blocks returns true if this protection prevents interaction with the given card.
func (pa *ProtectionAbility) Blocks(card *Card) bool {
	if pa.exempts(card) {
		return false
	}
	return pa.Filter.Match(card, nil)
}

func (pa *ProtectionAbility) exempts(card *Card) bool {
	return card != nil && pa.ExemptCardID != uuid.Nil() && card.ID() == pa.ExemptCardID
}

// AppliesToSource reports whether this protection applies to the source.
// The game supplies the source's current or last known characteristics.
func (pa *ProtectionAbility) AppliesToSource(source *Card, g *Game) bool {
	if source == nil || pa.exempts(source) {
		return false
	}
	if g == nil {
		return pa.Blocks(source)
	}
	sourceID := source.ID()
	if len(pa.FromColors) > 0 {
		for _, sourceColor := range g.EffectiveColors(sourceID) {
			if slices.Contains(pa.FromColors, sourceColor) {
				return true
			}
		}
		return false
	}
	if permanent := g.FindPermanent(sourceID); permanent != nil {
		return pa.Filter.Match(permanent, g)
	}
	spell := g.resolution.resolvingSpell
	if spell == nil || spell.SourceID != sourceID {
		spell = g.stack.findSpellBySourceID(sourceID)
	}
	if spell != nil {
		return pa.Filter.Match(stackObjectView{Card: spell.Card, object: spell}, g)
	}
	if snapshot := g.LKI(sourceID); snapshot != nil {
		return pa.Filter.Match(snapshot, g)
	}
	return pa.Filter.Match(source, g)
}

// StaticAbilityHolder holds continuous effects as a static ability.
type StaticAbilityHolder struct {
	BaseAbility
	Effects []ContinuousEffect
}

// StaticAbility creates a static ability that applies continuous effects while the source is on the battlefield.
func StaticAbility(effects ...ContinuousEffect) *StaticAbilityHolder {
	return &StaticAbilityHolder{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Effects:     effects,
	}
}

// UnwrapAbility returns the inner ability if wrapped by a grantedByEffect, otherwise returns a itself.
func UnwrapAbility(a Ability) Ability {
	if ge, ok := a.(*grantedByEffect); ok {
		return ge.Ability
	}
	return a
}

// SacrificeUnlessLandAbility requires the controller to control a land of a
// specific subtype or the permanent is sacrificed as a state-based action.
type SacrificeUnlessLandAbility struct {
	BaseAbility
	LandSubtype string
}

// SacrificeUnlessLand creates a static ability that sacrifices the source as a state-based action
// if the controller doesn't control a land of the given subtype (e.g. "Island" for Dandân).
func SacrificeUnlessLand(subtype string) *SacrificeUnlessLandAbility {
	return &SacrificeUnlessLandAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		LandSubtype: subtype,
	}
}

// SacrificeIfControlsAbility requires the controller to sacrifice the permanent
// as a state-based action if they control another permanent of a specific subtype (e.g. Dwarf).
type SacrificeIfControlsAbility struct {
	BaseAbility
	Subtype string
}

// SacrificeIfControls creates a static ability that sacrifices the source as a state-based action
// if the controller controls a permanent of the given subtype (e.g. "Dwarf" for Goblins of the Flarg).
func SacrificeIfControls(subtype string) *SacrificeIfControlsAbility {
	return &SacrificeIfControlsAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Subtype:     subtype,
	}
}

// EntersWithXCountersAbility is a replacement effect that adds X counters when
// the permanent enters the battlefield.
type EntersWithXCountersAbility struct {
	BaseAbility
	CounterType CounterType
}

// EntersWithXCounters creates a replacement effect that puts X counters of the given
// type on the permanent as it enters the battlefield (e.g. Rock Hydra).
func EntersWithXCounters(ct CounterType) *EntersWithXCountersAbility {
	return &EntersWithXCountersAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		CounterType: ct,
	}
}

// EntersWithNCountersAbility is a replacement effect that adds a fixed number
// of counters when the permanent enters the battlefield.
type EntersWithNCountersAbility struct {
	BaseAbility
	CounterType CounterType
	Count       int
}

// EntersWithNCounters creates a replacement effect that puts N counters of the given
// type on the permanent as it enters the battlefield (e.g. Clockwork Avian).
func EntersWithNCounters(ct CounterType, n int) *EntersWithNCountersAbility {
	return &EntersWithNCountersAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		CounterType: ct,
		Count:       n,
	}
}

// EntersWithComputedCountersAbility is a replacement effect that adds a
// dynamically-computed number of counters when the permanent enters the
// battlefield. The Compute closure is evaluated at ETB resolution time, after
// the entering permanent has been transiently exposed to FindPermanent so the
// closure can inspect the entering permanent itself (its ID and controller)
// and the rest of the battlefield. Routed through AddCountersWithReplacement
// so doublers (Branching Evolution) and ETB-additional counter effects
// (Oona's Blackguard) compose correctly. Used for cards like Towering Titan
// whose ETB count depends on board state.
type EntersWithComputedCountersAbility struct {
	BaseAbility
	CounterType CounterType
	Compute     func(g *Game, perm *Permanent) int
}

// EntersWithComputedCounters creates a replacement effect that puts a
// computed number of counters of the given type on the permanent as it
// enters the battlefield. The compute closure receives the game and the
// entering permanent and returns the count.
func EntersWithComputedCounters(ct CounterType, compute func(g *Game, perm *Permanent) int) *EntersWithComputedCountersAbility {
	return &EntersWithComputedCountersAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		CounterType: ct,
		Compute:     compute,
	}
}

// CopyOptions defines exceptions that become part of a copy's copiable values.
// AdditionalAbility must return a new ability and capture only immutable data.
type CopyOptions struct {
	KeepColor         bool
	AdditionalAbility func() Ability
}

// CopyCreatureOnETBAbility permits an optional creature choice before entry.
type CopyCreatureOnETBAbility struct {
	BaseAbility
	Options CopyOptions
}

// CopyCreatureOnETB copies a creature chosen without targeting as this enters.
func CopyCreatureOnETB(options ...CopyOptions) *CopyCreatureOnETBAbility {
	ability := &CopyCreatureOnETBAbility{id: uuid.New(), abilityType: AbilityStatic}
	if len(options) > 0 {
		ability.Options = options[0]
	}
	return ability
}

// ETBWithTargetsAbility runs an effect inline during PutOnBattlefield,
// receiving the spell's targets (g.ResolvingTargets). Used for permanents
// that need to act on their spell targets when they enter (e.g. Oubliette).
type ETBWithTargetsAbility struct {
	BaseAbility
	Effect Effect
}

// ETBWithTargets creates an ability that runs the given effect when this
// permanent enters the battlefield, passing the spell's resolving targets.
func ETBWithTargets(effect Effect) *ETBWithTargetsAbility {
	return &ETBWithTargetsAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Effect:      effect,
	}
}

// ETBEffectAbility runs an effect inline during PutOnBattlefield without
// requiring targets. Used for replacement effects like Primal Clay's form choice.
type ETBEffectAbility struct {
	BaseAbility
	Effect Effect
}

// ETBEffect creates an ability that runs the given effect unconditionally when
// this permanent enters the battlefield.
func ETBEffect(effect Effect) *ETBEffectAbility {
	return &ETBEffectAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
		Effect:      effect,
	}
}

// AsEntersBattlefieldAbility is an interface for abilities that modify how a permanent enters the battlefield
// or replace its entry entirely (e.g. Frankenstein's Monster, Nameless Race).
// If OnEnter returns false, the permanent is put into its owner's graveyard instead of the battlefield.
type AsEntersBattlefieldAbility interface {
	Ability
	OnEnter(g *Game, perm *Permanent) bool
}

type frankensteinsMonsterAbility struct {
	BaseAbility
}

// FrankensteinsMonsterAbility creates the ETB replacement ability for Frankenstein's Monster.
func FrankensteinsMonsterAbility() *frankensteinsMonsterAbility {
	return &frankensteinsMonsterAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
	}
}

func (a *frankensteinsMonsterAbility) OnEnter(g *Game, perm *Permanent) bool {
	x := g.resolution.X()
	p := g.GetPlayer(perm.ControllerID())
	if p == nil {
		return false
	}
	var creatureCards []*Card
	for _, c := range p.Graveyard() {
		if c.HasType(TypeCreature) {
			creatureCards = append(creatureCards, c)
		}
	}
	if len(creatureCards) < x {
		return false
	}
	toExile := creatureCards[:x]
	for _, c := range toExile {
		removed, ok := g.MoveFromGraveyard(perm.ControllerID(), c.ID(), ZoneExile)
		if ok && removed != nil {
			g.ExileCard(removed, perm.ID())
		}
		choice := p.ChooseString([]string{"+1/+1", "+2/+0", "+0/+2"}, "Choose counter for Frankenstein's Monster")
		ct := P1P1
		switch choice {
		case "+2/+0":
			ct = P2P0
		case "+0/+2":
			ct = P0P2
		}
		g.AddCountersWithReplacement(perm, ct, 1, perm.ID(), true)
	}
	return true
}

type namelessRaceAbility struct {
	BaseAbility
}

// NamelessRaceAbility creates the ETB life-payment ability for Nameless Race.
func NamelessRaceAbility() *namelessRaceAbility {
	return &namelessRaceAbility{
		id:          uuid.New(),
		abilityType: AbilityStatic,
	}
}

func (a *namelessRaceAbility) OnEnter(g *Game, perm *Permanent) bool {
	p := g.GetPlayer(perm.ControllerID())
	if p == nil {
		return false
	}
	maxPay := 0
	for _, opp := range g.AllPlayers() {
		if opp.PlayerID() == perm.ControllerID() {
			continue
		}
		for _, battlefieldPerm := range g.zones.battlefield {
			if battlefieldPerm.ControllerID() == opp.PlayerID() && !battlefieldPerm.IsToken && slices.Contains(battlefieldPerm.Colors(), White) {
				maxPay++
			}
		}
		for _, c := range opp.Graveyard() {
			if slices.Contains(c.Colors(), White) {
				maxPay++
			}
		}
	}

	amount := max(min(g.resolution.X(), maxPay), 0)
	p.LoseLife(amount)
	g.FireEvent(GameEvent{
		Type:     EvtLifeLost,
		PlayerID: p.PlayerID(),
		Amount:   amount,
	})
	perm.StoredValue = amount
	return true
}

// StaticKeyword creates a printed keyword ability.
func StaticKeyword(attribute Attr) Ability { return NewAttributeAbility(attribute) }

// StaticCapability creates a printed capability with the supplied count.
func StaticCapability(attribute Attr, amount int) Ability {
	if attribute <= 0 || int(attribute) >= NumAttrs || IsAbilityAttr(attribute) || amount < 0 {
		panic("mage: invalid capability")
	}
	return &AttributeAbility{id: uuid.New(), abilityType: AbilityStatic, attribute: attribute, amount: amount}
}
