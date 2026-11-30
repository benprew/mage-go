package mage

import (
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

type damageSourceReference struct {
	id          uuid.UUID
	incarnation uuid.UUID
	spell       uuid.UUID
}

func (g *Game) currentDamageSource(id uuid.UUID) (damageSourceReference, []Color) {
	resolution := &g.resolution
	if object := resolution.resolvingSpell; object != nil && object.SourceID == id {
		return g.stackDamageSource(object)
	}
	if incarnation := resolution.resolvingSourceIncarnation; resolution.resolvingSourceID == id && incarnation != uuid.Nil() {
		ref := damageSourceReference{id: id, incarnation: incarnation}
		return ref, g.abilityDamageSourceColors(ref, resolution.resolvingSourceCard)
	}
	return g.damageSourceInZones(id)
}

func (g *Game) damageSourceInZones(id uuid.UUID) (damageSourceReference, []Color) {
	if id == uuid.Nil() {
		return damageSourceReference{}, nil
	}
	if p := g.FindPermanentIncludingPhased(id); p != nil {
		return damageSourceReference{id: id, incarnation: p.incarnationID}, p.Colors()
	}
	if obj := g.stack.findSpellBySourceID(id); obj != nil {
		return g.stackDamageSource(obj)
	}
	if p := g.zones.LKI(id); p != nil && p.Snapshot != nil {
		return damageSourceReference{id: id, incarnation: p.Snapshot.incarnationID}, p.ViewColors()
	}
	if card := g.FindCardAnywhere(id); card != nil {
		return damageSourceReference{id: id}, card.Colors()
	}
	return damageSourceReference{}, nil
}

func (g *Game) stackDamageSource(obj *StackObject) (damageSourceReference, []Color) {
	ref := damageSourceReference{id: obj.SourceID, incarnation: obj.SourceIncarnation}
	if !obj.IsAbility {
		ref.spell = obj.ID
		if obj.ColorOverride != nil {
			return ref, *obj.ColorOverride
		}
		return ref, cardColors(obj.Card)
	}
	return ref, g.abilityDamageSourceColors(ref, obj.TargetSource)
}

func (g *Game) abilityDamageSourceColors(ref damageSourceReference, card *Card) []Color {
	if p := g.FindPermanentIncludingPhased(ref.id); p != nil && p.incarnationID == ref.incarnation {
		return p.Colors()
	}
	if p := g.zones.LKI(ref.id); p != nil && p.Snapshot != nil && p.Snapshot.incarnationID == ref.incarnation {
		return p.ViewColors()
	}
	if card == nil {
		card = g.FindCardAnywhere(ref.id)
	}
	return cardColors(card)
}

func (g *Game) chooseDamageSource(playerID uuid.UUID, color Color) damageSourceReference {
	player := g.GetPlayer(playerID)
	if player == nil {
		return damageSourceReference{}
	}
	choices := make(map[uuid.UUID]damageSourceReference)
	seen := make(map[damageSourceReference]bool)
	var possible []uuid.UUID
	add := func(key uuid.UUID, source damageSourceReference, colors []Color) {
		if source.id == uuid.Nil() || choices[key].id != uuid.Nil() || seen[source] || color != AnyColor && !slices.Contains(colors, color) {
			return
		}
		seen[source] = true
		choices[key] = source
		possible = append(possible, key)
	}
	addInZone := func(id uuid.UUID) {
		ref, colors := g.damageSourceInZones(id)
		add(id, ref, colors)
	}
	for _, p := range g.AllBattlefield() {
		if !p.PhasedOut {
			add(p.ID(), damageSourceReference{id: p.ID(), incarnation: p.incarnationID}, p.Colors())
		}
	}
	for _, obj := range g.stack.Objects() {
		ref, colors := g.stackDamageSource(obj)
		key := ref.id
		if existing := choices[key]; existing.id != uuid.Nil() && existing != ref {
			key = obj.ID
		}
		add(key, ref, colors)
		for _, id := range obj.Targets {
			addInZone(id)
		}
		for _, id := range obj.RememberedObjects {
			addInZone(id)
		}
		addInZone(obj.EventSourceID)
	}
	for _, trigger := range g.DelayedTriggers() {
		addInZone(trigger.SourceID)
		addInZone(trigger.TargetID)
	}
	for _, replacement := range g.effects.replacements {
		if !replacement.IsActive(g) {
			continue
		}
		addInZone(replacement.SourceID())
		switch rule := replacement.(type) {
		case *sourcePreventionReplacement:
			addInZone(rule.source.id)
		case *sourcePreventionShieldReplacement:
			addInZone(rule.dmgSource)
		case *reverseDamageReplacement:
			addInZone(rule.dmgSource)
		}
	}
	if len(possible) == 0 {
		return damageSourceReference{}
	}
	chosen := player.ChooseTargets(possible, 1, 1, g)
	if len(chosen) != 1 {
		return damageSourceReference{}
	}
	return choices[chosen[0]]
}

func (g *Game) bindDamageSourceSpell(spell, incarnation uuid.UUID) {
	if spell == uuid.Nil() {
		return
	}
	for _, replacement := range g.effects.replacements {
		if rule, ok := replacement.(*sourcePreventionReplacement); ok && rule.source.spell == spell {
			rule.source.spell = uuid.Nil()
			rule.source.incarnation = incarnation
		}
	}
}

type preventChosenColorSource struct{ color Color }

// PreventNextDamageFromChosenSourceOfColor prevents the next damage to the
// controller this turn from a source they choose at resolution.
func PreventNextDamageFromChosenSourceOfColor(color Color) Effect {
	return preventChosenColorSource{color: color}
}

func (e preventChosenColorSource) Text() string {
	return "prevent the next damage to you from a chosen " + e.color.String() + " source this turn"
}

func (preventChosenColorSource) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

func (e preventChosenColorSource) Apply(ctx *EffectContext) error {
	ref := ctx.Game.chooseDamageSource(ctx.Controller, e.color)
	if ref.id != uuid.Nil() {
		ctx.Game.effects.AddReplacement(&sourcePreventionReplacement{
			duration: EndOfTurn, playerID: ctx.Controller, source: ref, color: e.color,
		})
	}
	return nil
}
