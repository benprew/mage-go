package mage

import (
	"fmt"
	"slices"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// ---------------------------------------------------------------------------
// Attached effects (aura/equipment patterns)
// ---------------------------------------------------------------------------

// BoostAttached creates a continuous effect that boosts the attached creature's P/T.
func BoostAttached(power, toughness int, at AttachType) ContinuousEffect {
	return AttachedEffect(LayerPT, func(g *Game, source, target *Permanent) error {
		target.powerBonus += power
		target.toughBonus += toughness
		return nil
	})
}

// GrantAbilityToAttached creates a continuous effect granting a keyword to the attached creature.
func GrantAbilityToAttached(kw Keyword, at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		g.effects.GrantAttr(target.ID(), kw)
		return nil
	})
}

func appendGrantedAbility(g *Game, target *Permanent, ability Ability) {
	if attr := AbilityAttribute(ability); attr != 0 {
		g.effects.GrantAttr(target.ID(), attr)
		if _, isAttrOnly := UnwrapAbility(ability).(*AttributeAbility); isAttrOnly {
			return
		}
	}
	target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(ability))
}

// GrantGrantedAbilityToAttached grants an arbitrary compiled ability to the attached permanent.
func GrantGrantedAbilityToAttached(ability Ability, _ AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, _, target *Permanent) error {
		appendGrantedAbility(g, target, ability)
		return nil
	})
}

// GrantGrantedAbilityToMatchingPermanents grants an arbitrary compiled ability to each matching permanent.
func GrantGrantedAbilityToMatchingPermanents(ability Ability, filter ObjectFilter) ContinuousEffect {
	return matchingPermanentsEffect(LayerAbility, filter, func(g *Game, p *Permanent) {
		appendGrantedAbility(g, p, ability)
	})
}

type grantAbilityUntilEffect struct {
	ability  Ability
	selector ObjectSelector
	dur      Duration
}

// GrantAbilityUntil grants an ability to the selected permanents for the given duration.
func GrantAbilityUntil(ability Ability, selector ObjectSelector, dur Duration) Effect {
	return &grantAbilityUntilEffect{ability: ability, selector: selector, dur: dur}
}

func (e *grantAbilityUntilEffect) Text() string { return "gains ability" }
func (e *grantAbilityUntilEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *grantAbilityUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		ability := e.ability
		eff := TargetEffect(LayerAbility, e.dur, perm.ID(), func(g *Game, target *Permanent) error {
			appendGrantedAbility(g, target, ability)
			return nil
		})
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

type revokeAttrUntilEffect struct {
	attr     Attr
	selector ObjectSelector
	dur      Duration
}

// RevokeAttrUntil revokes an attribute from the selected permanents for the given duration.
func RevokeAttrUntil(attr Attr, selector ObjectSelector, dur Duration) Effect {
	return &revokeAttrUntilEffect{attr: attr, selector: selector, dur: dur}
}

func (e *revokeAttrUntilEffect) Text() string { return "loses " + e.attr.String() }
func (e *revokeAttrUntilEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}
func (e *revokeAttrUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		attr := e.attr
		eff := TargetEffect(LayerAbility, e.dur, perm.ID(), func(g *Game, target *Permanent) error {
			g.effects.RevokeAttr(target.ID(), attr)
			return nil
		})
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

// GrantProtectionToAttached creates a continuous effect granting protection from
// a color to the attached creature (e.g. Black Ward, Blue Ward). The protection
// never removes the Aura granting it, as every Ward's Oracle text requires.
func GrantProtectionToAttached(color Color, at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		protection := ProtectionFromColor(color)
		if source != nil {
			protection.ExemptCardID = source.ID()
		}
		// Wrapped so the reset before each layer pass drops it again. A bare
		// ability counts as printed: it would pile up on every pass and outlive
		// the Ward.
		target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(protection))
		return nil
	})
}

type grantProtectionTargetEffect struct {
	color Color
}

// GrantProtectionTarget grants target creature protection from the given color until end of turn.
func GrantProtectionTarget(color Color) Effect {
	return &grantProtectionTargetEffect{color: color}
}

func (e *grantProtectionTargetEffect) Text() string {
	return fmt.Sprintf("target creature gains protection from %s until end of turn", e.color)
}

func (e *grantProtectionTargetEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

func (e *grantProtectionTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.Targets) == 0 {
		return fmt.Errorf("no target for protection")
	}
	targetID := ctx.Targets[0]
	eff := TargetEffect(LayerAbility, EndOfTurn, targetID, func(g *Game, target *Permanent) error {
		// Wrapped for the same reason as GrantProtectionToAttached: unwrapped, it
		// would survive the end of the turn.
		target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(ProtectionFromColor(e.color)))
		return nil
	})
	ctx.Game.AddContinuousEffect(eff)
	return nil
}

// PreventAttachedFromActivatingNonManaAbilities creates a continuous effect that
// stops the attached permanent's non-mana activated abilities from being
// activated. CR 605 mana abilities are unaffected (they bypass priority and the
// stack, and aren't checked through SimpleActivatedAbility.CanActivate).
// Used by Lawmage's Binding and similar "and its activated abilities can't be
// activated" auras.
func PreventAttachedFromActivatingNonManaAbilities(at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		g.effects.GrantAttr(target.ID(), AttrCantActivateNonManaAbilities)
		return nil
	})
}

// AssignsDamageEqualToToughnessForCreaturesYouControl grants
// AttrAssignsDamageEqualToToughness to each creature controlled by the
// source's controller. Damage assignment in combat then uses the creature's
// toughness instead of power. Used by Assault Formation
// ("Each creature you control assigns combat damage equal to its toughness
// rather than its power"). Does not change the creature's power.
func AssignsDamageEqualToToughnessForCreaturesYouControl() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ControllerID() != src.ControllerID() {
				continue
			}
			g.effects.GrantAttr(p.ID(), AttrAssignsDamageEqualToToughness)
		}
		return nil
	})
}

// AssignsDamageEqualToToughnessSelf grants AttrAssignsDamageEqualToToughness
// to the source permanent itself. Used by Doran the Siege Tower-style cards
// where only the source assigns toughness instead of power.
func AssignsDamageEqualToToughnessSelf() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		g.effects.GrantAttr(sourceID, AttrAssignsDamageEqualToToughness)
		return nil
	})
}

// PreventActivationsOfMatching creates a continuous effect that stops non-mana
// activated abilities from being activated for permanents matching filter.
// Used by static effects like "Activated abilities of artifacts your opponents
// control can't be activated" — pass an opponent-scoped filter.
func PreventActivationsOfMatching(filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.GrantAttr(p.ID(), AttrCantActivateNonManaAbilities)
		}
		return nil
	})
}

// RemoveKeywordFromAttached creates a continuous effect removing a keyword from the attached creature.
func RemoveKeywordFromAttached(kw Keyword, at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		g.effects.RevokeAttr(target.ID(), kw)
		return nil
	})
}

// ChangeAttachedSubTypes replaces the subtypes of the attached permanent (e.g. Evil Presence
// makes enchanted land a Swamp, Phantasmal Terrain makes it a chosen type).
func ChangeAttachedSubTypes(newSubTypes []string) ContinuousEffect {
	validateBasicLandSubtypes("ChangeAttachedSubTypes", newSubTypes)
	return AttachedEffect(LayerType, func(g *Game, _, target *Permanent) error {
		applyBecomesBasicLand(g, target, newSubTypes)
		return nil
	})
}

// BecomesBasicLandAttachedEffect makes the permanent enchanted by the source
// into the listed basic land types in layer 4.
func BecomesBasicLandAttachedEffect(subtypes ...string) ContinuousEffect {
	validateBasicLandSubtypes("BecomesBasicLandAttachedEffect", subtypes)
	return AttachedEffect(LayerType, func(g *Game, _, target *Permanent) error {
		applyBecomesBasicLand(g, target, subtypes)
		return nil
	})
}

// ChangeAttachedSubTypesByChosenColor replaces the subtypes of the attached permanent
// based on the source permanent's ChosenColor (e.g. Phantasmal Terrain: "choose a
// basic land type, enchanted land is the chosen type").
func ChangeAttachedSubTypesByChosenColor() ContinuousEffect {
	return AttachedEffect(LayerType, func(g *Game, source, target *Permanent) error {
		landType := ColorToBasicLandType(source.ChosenColor)
		if landType != "" {
			applyBecomesBasicLand(g, target, []string{landType})
		}
		return nil
	})
}

// BecomesChosenBasicLandAttachedEffect makes the enchanted permanent the basic
// land type stored as the source permanent's chosen color.
func BecomesChosenBasicLandAttachedEffect() ContinuousEffect {
	return AttachedEffect(LayerType, func(g *Game, source, target *Permanent) error {
		landType := ColorToBasicLandType(source.ChosenColor)
		if landType != "" {
			applyBecomesBasicLand(g, target, []string{landType})
		}
		return nil
	})
}

// ColorToBasicLandType maps a Color to its corresponding basic land type name.
func ColorToBasicLandType(c Color) string {
	switch c {
	case White:
		return "Plains"
	case Blue:
		return "Island"
	case Black:
		return "Swamp"
	case Red:
		return "Mountain"
	case Green:
		return "Forest"
	default:
		return ""
	}
}

// GrantTriggeredAbilityToAttached grants a triggered ability to the permanent
// the source aura/equipment is attached to. The trigger fires from the
// attached permanent (its source/controller), not from the aura — so e.g.
// Curse of Bloodletting's "If a source would deal damage to enchanted player,
// it deals double that damage instead" is registered with the enchanted
// player's controller as the trigger source.
//
// Use this for auras like the Curse cycle and Stalwart Aven, where Oracle
// text grants an ability "to enchanted creature" or "to enchanted player".
func GrantTriggeredAbilityToAttached(eventType EventType, optional bool, cond TriggerConditionData, effects ...Effect) ContinuousEffect {
	trig := NewTriggered(eventType, optional, effects...)
	if cond != nil {
		trig.SetConditionData(cond)
	}
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(trig))
		return nil
	})
}

// GrantActivatedAbilityToAttached grants an activated ability to the attached creature.
// The shared specification keeps the same identity across layer applications.
func GrantActivatedAbilityToAttached(effect Effect, cost Cost, at AttachType, opts ...AbilityOption) ContinuousEffect {
	return &attachedActivatedAbilityEffect{
		layer:    LayerAbility,
		template: NewActivatedAbility(effect, cost, opts...),
	}
}

type attachedActivatedAbilityEffect struct {
	attachedEffect
	template *SimpleActivatedAbility
}

func (e *attachedActivatedAbilityEffect) Apply(ctx *EffectContext) error {
	source := ctx.Game.FindPermanent(ctx.SourceID)
	if source == nil || !source.IsAttached() {
		return nil
	}
	target := ctx.Game.MutablePermanent(source.AttachedTo)
	if target == nil {
		return nil
	}
	ability := e.template
	target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(ability))
	return nil
}

// PreventAttachedFromUntapping creates a continuous effect preventing the attached creature from untapping.
func PreventAttachedFromUntapping(at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		g.effects.GrantAttr(target.ID(), AttrDoesNotUntap)
		return nil
	})
}

// PreventAttachedFromAttacking creates a continuous effect preventing the attached creature from attacking.
func PreventAttachedFromAttacking(at AttachType) ContinuousEffect {
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		g.effects.RevokeAttr(target.ID(), AttrCanAttack)
		return nil
	})
}

// ControlChangeContinuous creates a continuous control change effect (e.g., Control Magic).
func ControlChangeContinuous() ContinuousEffect {
	return ControlAttached()
}

// BoostAttachedByCount boosts the attached creature based on the count of
// controlled permanents matching filter. powerFn and toughFn convert the count
// to P/T bonuses (e.g. for Aspect of Wolf: count/2 and (count+1)/2).
func BoostAttachedByCount(filter ObjectFilter, powerFn, toughFn func(int) int) ContinuousEffect {
	return AttachedEffect(LayerPT, func(g *Game, source, target *Permanent) error {
		ability := AbilityContext{SourceID: source.ID(), Controller: source.ControllerID()}
		count := g.CountBattlefield(And(ControlledBy(ability.Controller), filter), ability)
		target.powerBonus += powerFn(count)
		target.toughBonus += toughFn(count)
		return nil
	})
}

// ---------------------------------------------------------------------------
// Target effects (specific permanent by ID)
// ---------------------------------------------------------------------------

// TemporaryBoost creates a continuous effect that boosts a specific creature until end of turn.
func TemporaryBoost(targetID uuid.UUID, power, toughness int) ContinuousEffect {
	return TargetEffect(LayerPT, EndOfTurn, targetID, func(g *Game, target *Permanent) error {
		target.powerBonus += power
		target.toughBonus += toughness
		return nil
	})
}

// TemporaryKeyword creates a continuous effect granting a keyword to a creature until end of turn.
func TemporaryKeyword(targetID uuid.UUID, kw Keyword) ContinuousEffect {
	return TargetEffect(LayerAbility, EndOfTurn, targetID, func(g *Game, target *Permanent) error {
		g.effects.GrantAttr(target.ID(), kw)
		return nil
	})
}

// KeywordReplacement replaces one keyword with another on a target permanently
// (e.g. swampwalk -> forestwalk via Sleight of Mind / Magical Hack).
func KeywordReplacement(targetID uuid.UUID, from, to Keyword) ContinuousEffect {
	return TargetEffect(LayerText, Indefinite, targetID, func(g *Game, target *Permanent) error {
		if !target.HasKeyword(from) {
			return nil
		}
		g.effects.RevokeAttr(target.ID(), from)
		g.effects.GrantAttr(target.ID(), to)
		return nil
	})
}

// SetBasePT creates a continuous effect that sets a creature's base P/T until end of turn.
// Used by Sorceress Queen ({T}: target creature has base P/T 0/2 until EOT).
func SetBasePT(targetID uuid.UUID, power, toughness int) ContinuousEffect {
	return TargetEffect(LayerPT, EndOfTurn, targetID, func(g *Game, target *Permanent) error {
		target.BasePTOverride = &[2]int{power, toughness}
		return nil
	})
}

// SetBasePower creates a continuous effect that sets a creature's base power until end of turn,
// leaving toughness unchanged. Used by Singing Tree and Island of Wak-Wak.
func SetBasePower(targetID uuid.UUID, power int) ContinuousEffect {
	return TargetEffect(LayerPT, EndOfTurn, targetID, func(g *Game, target *Permanent) error {
		currentToughness := target.Card.Toughness()
		if target.BasePTOverride != nil {
			currentToughness = target.BasePTOverride[1]
		}
		target.BasePTOverride = &[2]int{power, currentToughness}
		return nil
	})
}

// ColorOverride permanently changes a target permanent's color (Lace cycle).
func ColorOverride(targetID uuid.UUID, color Color) ContinuousEffect {
	return TargetEffect(LayerColor, Indefinite, targetID, func(g *Game, target *Permanent) error {
		colors := []Color{color}
		target.ColorOverride = &colors
		return nil
	})
}

// temporaryAnimate creates a target effect that animates a permanent into a creature.
func temporaryAnimate(targetID uuid.UUID, power, toughness int, duration Duration) ContinuousEffect {
	return TargetEffect(LayerType, duration, targetID, func(g *Game, target *Permanent) error {
		g.effects.GrantAttr(target.ID(), AttrIsCreature)
		g.effects.GrantAttr(target.ID(), AttrCanAttack)
		g.effects.GrantAttr(target.ID(), AttrCanBlock)
		g.effects.GrantAttr(target.ID(), AttrHasPowerToughness)
		target.BasePTOverride = &[2]int{power, toughness}
		return nil
	})
}

// TemporaryAnimate creates an end-of-turn effect that animates a permanent.
func TemporaryAnimate(targetID uuid.UUID, power, toughness int) ContinuousEffect {
	return temporaryAnimate(targetID, power, toughness, EndOfTurn)
}

// TemporaryAnimateUntilEndOfCombat creates an end-of-combat effect that animates a permanent.
func TemporaryAnimateUntilEndOfCombat(targetID uuid.UUID, power, toughness int) ContinuousEffect {
	return temporaryAnimate(targetID, power, toughness, EndOfCombat)
}

// PreventAttackingUntilEndOfTurn creates an EndOfTurn-scoped continuous effect
// that revokes AttrCanAttack from a specific creature. Used for instant-speed
// "target creature can't attack this turn" effects (CR 506.4a). Per CR 506.4a,
// applying this effect to a creature that has already been declared as an
// attacker does not remove it from combat — the engine layer handles that
// because the AttrCanAttack check only runs at declaration time. The effect
// keeps the attribute revoked for the rest of the turn, so the creature can't
// be re-declared in any later combat phase this turn.
func PreventAttackingUntilEndOfTurn(permID uuid.UUID) ContinuousEffect {
	return TargetEffect(LayerAbility, EndOfTurn, permID, func(g *Game, target *Permanent) error {
		g.effects.RevokeAttr(target.ID(), AttrCanAttack)
		return nil
	})
}

// PreventBlockingUntilEndOfCombat creates an EndOfCombat-scoped continuous effect
// that revokes AttrCanBlock from a specific creature. Re-fires on each Apply() cycle
// (surviving grantedAttrs reset) and expires at EndCombat via RemoveEndOfCombat().
// Use this instead of the imperative preventBlock map so block-prevention goes through
// the attr system like every other capability restriction.
func PreventBlockingUntilEndOfCombat(permID uuid.UUID) ContinuousEffect {
	return TargetEffect(LayerAbility, EndOfCombat, permID, func(g *Game, target *Permanent) error {
		g.effects.RevokeAttr(target.ID(), AttrCanBlock)
		return nil
	})
}

// PreventBlockingUntilEndOfTurn is the EndOfTurn-scoped sibling of
// PreventBlockingUntilEndOfCombat: revokes AttrCanBlock from a specific
// creature and persists across all combat phases this turn (CR 514 cleanup).
// Use for "target creature can't block this turn" effects (Volcanic Hammer
// variants, Conduit of Storms, etc.) where the restriction must outlive a
// single combat phase.
func PreventBlockingUntilEndOfTurn(permID uuid.UUID) ContinuousEffect {
	return TargetEffect(LayerAbility, EndOfTurn, permID, func(g *Game, target *Permanent) error {
		g.effects.RevokeAttr(target.ID(), AttrCanBlock)
		return nil
	})
}

// ---------------------------------------------------------------------------
// FuncContinuousEffect-based effects (source on battlefield)
// ---------------------------------------------------------------------------

// GrantActivatedAbilityToAll grants an activated ability to all creatures matching filter.
func GrantActivatedAbilityToAll(effect Effect, cost Cost, filter ObjectFilter) ContinuousEffect {
	ab := NewActivatedAbility(effect, cost)
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) {
				continue
			}
			if p.ID() == sourceID {
				continue // typically "other" creatures
			}
			if !filter.Match(p, g, ability) {
				continue
			}

			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.RuntimeAbilities = append(p.RuntimeAbilities, WrapGrantedAbility(ab))
		}
		return nil
	})
}

// GrantTriggeredAbilityToAll grants a triggered ability to all permanents matching filter.
// Each permanent gets its own copy of the triggered ability, allowing individual trigger
// ordering (unlike a single batch trigger). The trigger is constructed from the provided
// event type, optional flag, condition, and effects. The source permanent itself is
// excluded (typical "other creatures you control" lord behavior); use
// GrantTriggeredAbilityToAllIncludingSource for "creatures you control" effects that
// include the source itself (e.g. Kira, Great Glass-Spinner).
func GrantTriggeredAbilityToAll(eventType EventType, optional bool, cond TriggerConditionData, filter ObjectFilter, effects ...Effect) ContinuousEffect {
	return grantTriggeredAbilityToAll(eventType, optional, cond, filter, false, effects...)
}

// GrantTriggeredAbilityToAllIncludingSource is like GrantTriggeredAbilityToAll but
// matches the source permanent as well, when filter accepts it. Used by
// "creatures you control" lord-style triggers where Oracle text clearly includes
// the source itself.
func GrantTriggeredAbilityToAllIncludingSource(eventType EventType, optional bool, cond TriggerConditionData, filter ObjectFilter, effects ...Effect) ContinuousEffect {
	return grantTriggeredAbilityToAll(eventType, optional, cond, filter, true, effects...)
}

func grantTriggeredAbilityToAll(eventType EventType, optional bool, cond TriggerConditionData, filter ObjectFilter, includeSource bool, effects ...Effect) ContinuousEffect {
	trig := NewTriggered(eventType, optional, effects...)
	if cond != nil {
		trig.SetConditionData(cond)
	}
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !includeSource && p.ID() == sourceID {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.RuntimeAbilities = append(p.RuntimeAbilities, WrapGrantedAbility(trig))
		}
		return nil
	})
}

// PreventFromAttackingIfDefendingPlayerControls creates a continuous effect preventing the creature from
// attacking if the defender controls a certain type of card.
// In a 2-player game the defending player is always the non-active player.
// Multiplayer will need a PlayerSelector parameter here.
func PreventFromAttackingIfDefendingPlayerControls(filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		who := g.NonActivePlayerObj()
		whoID := who.PlayerID()
		if g.AnyBattlefield(And(ControlledBy(whoID), filter), abilityContextForSource(g, sourceID)) {
			return nil
		}
		g.effects.RevokeAttr(sourceID, AttrCanAttack)
		return nil
	})
}

// BoostMatchingPermanents changes power and toughness for each matching permanent.
func BoostMatchingPermanents(power, toughness int, filter ObjectFilter) ContinuousEffect {
	return matchingPermanentsEffect(LayerPT, filter, func(g *Game, p *Permanent) {
		p = g.MutablePermanent(p.ID())
		if p != nil {
			p.powerBonus += power
			p.toughBonus += toughness
		}
	})
}

// GrantKeywordToMatchingPermanents gives a keyword to each matching permanent.
func GrantKeywordToMatchingPermanents(keyword Keyword, filter ObjectFilter) ContinuousEffect {
	return matchingPermanentsEffect(LayerAbility, filter, func(g *Game, p *Permanent) {
		g.effects.GrantAttr(p.ID(), keyword)
	})
}

// RevokeAttrFromMatchingPermanents removes an attribute from each matching permanent.
func RevokeAttrFromMatchingPermanents(attr Attr, filter ObjectFilter) ContinuousEffect {
	return matchingPermanentsEffect(LayerAbility, filter, func(g *Game, p *Permanent) {
		g.effects.RevokeAttr(p.ID(), attr)
	})
}

// BoostSelfDynamic continuously modifies the source permanent's power and toughness
// by dynamic value sources while on the battlefield.
func BoostSelfDynamic(power, toughness ValueSource) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		perm := g.MutablePermanent(sourceID)
		if perm == nil {
			return nil
		}
		ctx := NewEffectContext(g, sourceID, perm.ControllerID(), nil)
		perm.powerBonus += power.Resolve(ctx)
		perm.toughBonus += toughness.Resolve(ctx)
		return nil
	})
}

// GrantGrantedAbilityToSource continuously grants an ability to the source permanent.
func GrantGrantedAbilityToSource(ability Ability) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		perm := g.MutablePermanent(sourceID)
		if perm != nil {
			appendGrantedAbility(g, perm, ability)
		}
		return nil
	})
}

// SetSourceBasePower continuously sets the source permanent's base power in LayerPT.
func SetSourceBasePower(val ValueSource) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		perm := g.MutablePermanent(sourceID)
		if perm == nil {
			return nil
		}
		ctx := NewEffectContext(g, sourceID, perm.ControllerID(), nil)
		power := val.Resolve(ctx)
		toughness := perm.Card.Toughness()
		if perm.BasePTOverride != nil {
			toughness = perm.BasePTOverride[1]
		}
		perm.BasePTOverride = &[2]int{power, toughness}
		return nil
	})
}

// SetSourceBaseToughness continuously sets the source permanent's base toughness in LayerPT.
func SetSourceBaseToughness(val ValueSource) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		perm := g.MutablePermanent(sourceID)
		if perm == nil {
			return nil
		}
		ctx := NewEffectContext(g, sourceID, perm.ControllerID(), nil)
		toughness := val.Resolve(ctx)
		power := perm.Card.Power()
		if perm.BasePTOverride != nil {
			power = perm.BasePTOverride[0]
		}
		perm.BasePTOverride = &[2]int{power, toughness}
		return nil
	})
}

// MatchingPermanentsEnterTapped causes matching permanents to enter the battlefield tapped.
func MatchingPermanentsEnterTapped(filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		source := g.FindPermanent(sourceID)
		if source == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: source.ControllerID()}
		g.effects.Rules.AddEntersTappedRule(func(p *Permanent) bool {
			return filter.Match(p, g, ability)
		})
		return nil
	})
}

type setBasePTUntilEffect struct {
	power, toughness int
	selector         ObjectSelector
	dur              Duration
}

// SetBasePTUntil sets the base power and toughness of selected permanents for dur.
func SetBasePTUntil(power, toughness int, selector ObjectSelector, dur Duration) Effect {
	return &setBasePTUntilEffect{power: power, toughness: toughness, selector: selector, dur: dur}
}

func (*setBasePTUntilEffect) Text() string                 { return "has base power and toughness" }
func (*setBasePTUntilEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *setBasePTUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		p, t := e.power, e.toughness
		eff := TargetEffect(LayerPT, e.dur, perm.ID(), func(_ *Game, target *Permanent) error {
			target.BasePTOverride = &[2]int{p, t}
			return nil
		})
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

type addCardTypesUntilEffect struct {
	types    []CardType
	selector ObjectSelector
	dur      Duration
}

// AddCardTypesUntil adds card types to selected permanents for dur in LayerType.
func AddCardTypesUntil(types []CardType, selector ObjectSelector, dur Duration) Effect {
	return &addCardTypesUntilEffect{types: slices.Clone(types), selector: selector, dur: dur}
}

func (*addCardTypesUntilEffect) Text() string                 { return "becomes additional card types" }
func (*addCardTypesUntilEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *addCardTypesUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		types := slices.Clone(e.types)
		eff := TargetEffect(LayerType, e.dur, perm.ID(), func(g *Game, target *Permanent) error {
			for _, ct := range types {
				switch ct {
				case TypeCreature:
					g.effects.GrantAttr(target.ID(), AttrIsCreature)
					g.effects.GrantAttr(target.ID(), AttrCanAttack)
					g.effects.GrantAttr(target.ID(), AttrCanBlock)
					g.effects.GrantAttr(target.ID(), AttrHasPowerToughness)
				case TypeArtifact:
					g.effects.GrantAttr(target.ID(), AttrIsArtifact)
				case TypeLand:
					g.effects.GrantAttr(target.ID(), AttrIsLand)
				case TypeEnchantment:
					g.effects.GrantAttr(target.ID(), AttrIsEnchantment)
				}
			}
			return nil
		})
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

type creatureSubtypeUntilEffect struct {
	subtype  string
	replace  bool
	selector ObjectSelector
	dur      Duration
}

// SetCreatureTypeUntil sets the creature subtype of selected permanents for dur.
func SetCreatureTypeUntil(subtype string, selector ObjectSelector, dur Duration) Effect {
	return &creatureSubtypeUntilEffect{subtype: subtype, replace: true, selector: selector, dur: dur}
}

// AddCreatureTypeUntil adds a creature subtype to selected permanents for dur.
func AddCreatureTypeUntil(subtype string, selector ObjectSelector, dur Duration) Effect {
	return &creatureSubtypeUntilEffect{subtype: subtype, replace: false, selector: selector, dur: dur}
}

func (*creatureSubtypeUntilEffect) Text() string                 { return "changes creature type" }
func (*creatureSubtypeUntilEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *creatureSubtypeUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		var eff ContinuousEffect
		if e.replace {
			eff = SetSubtypes(perm.ID(), SubtypeCreature, e.dur, e.subtype)
		} else {
			eff = AddSubtypes(perm.ID(), SubtypeCreature, e.dur, e.subtype)
		}
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

type setColorsUntilEffect struct {
	colors   []Color
	selector ObjectSelector
	dur      Duration
}

// SetColorsUntil overrides the colors of selected permanents for dur in LayerColor.
func SetColorsUntil(colors []Color, selector ObjectSelector, dur Duration) Effect {
	return &setColorsUntilEffect{colors: slices.Clone(colors), selector: selector, dur: dur}
}

func (*setColorsUntilEffect) Text() string                 { return "changes color" }
func (*setColorsUntilEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *setColorsUntilEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		cols := slices.Clone(e.colors)
		eff := TargetEffect(LayerColor, e.dur, perm.ID(), func(_ *Game, target *Permanent) error {
			c := slices.Clone(cols)
			target.ColorOverride = &c
			return nil
		})
		ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

func matchingPermanentsEffect(layer Layer, filter ObjectFilter, apply func(*Game, *Permanent)) ContinuousEffect {
	return FuncContinuousEffect(layer, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		source := g.FindPermanent(sourceID)
		if source == nil {
			return nil
		}
		ctx := AbilityContext{SourceID: sourceID, Controller: source.ControllerID()}
		for _, permanent := range g.FilterBattlefield(filter, ctx) {
			apply(g, permanent)
		}
		return nil
	})
}

// BoostAllCreaturesIncludingSelf creates a continuous effect that boosts all
// matching creatures including the source.
func BoostAllCreaturesIncludingSelf(power, toughness int, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.powerBonus += power
			p.toughBonus += toughness
		}
		return nil
	})
}

// PTEqualsCount creates a continuous effect where the source creature gets
// +N/+N where N is the count of permanents matching countFilter (on whole battlefield).
// Used for Plague Rats, etc.
func PTEqualsCount(countFilter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.MutablePermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		count := g.CountBattlefield(countFilter, ability)
		src.powerBonus += count
		src.toughBonus += count
		return nil
	})
}

// PTEqualsControlledCount creates a continuous effect where the source creature gets
// +N/+N where N is the count of permanents matching countFilter that you control.
func PTEqualsControlledCount(countFilter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.MutablePermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		count := g.CountBattlefield(And(ControlledBy(ability.Controller), countFilter), ability)
		src.powerBonus += count
		src.toughBonus += count
		return nil
	})
}

// ToughnessEqualsControlledCount creates a continuous effect where the source creature gets
// +0/+N where N is the count of permanents matching countFilter that you control.
func ToughnessEqualsControlledCount(countFilter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.MutablePermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		count := g.CountBattlefield(And(ControlledBy(ability.Controller), countFilter), ability)
		src.toughBonus += count
		return nil
	})
}

// GrantKeywordToAll grants a keyword ability to all matching creatures (excluding source).
func GrantKeywordToAll(kw Keyword, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ID() == sourceID {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.GrantAttr(p.ID(), kw)
		}
		return nil
	})
}

// GrantKeywordToAllIncludingSource grants a keyword ability to all matching creatures (including source).
func GrantKeywordToAllIncludingSource(kw Keyword, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.GrantAttr(p.ID(), kw)
		}
		return nil
	})
}

// GrantKeywordToControlled grants a keyword ability to creatures controlled by
// the source's controller that match an optional filter (e.g. Goblin War Drums
// gives menace to your creatures).
func GrantKeywordToControlled(kw Keyword, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.GrantAttr(p.ID(), kw)
		}
		return nil
	})
}

// GrantKeywordToOtherControlled grants a keyword ability to OTHER creatures
// controlled by the source's controller that match an optional filter
// (e.g. Kobold Overlord gives first strike to other Kobolds you control).
func GrantKeywordToOtherControlled(kw Keyword, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ID() == sourceID || p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.GrantAttr(p.ID(), kw)
		}
		return nil
	})
}

// BoostOtherControlledCreatures boosts OTHER creatures controlled by the
// source's controller that match an optional filter
// (e.g. Kobold Taskmaster gives +1/+0 to other Kobolds you control).
func BoostOtherControlledCreatures(power, toughness int, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ID() == sourceID || p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.powerBonus += power
			p.toughBonus += toughness
		}
		return nil
	})
}

// RevokeKeywordFromAll revokes a keyword ability from all creatures matching
// the given filter (e.g. Gravity Sphere revokes Flying from all creatures).
func RevokeKeywordFromAll(kw Keyword, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		for _, p := range g.FilterBattlefield(And(IsCreature, filter), abilityContextForSource(g, sourceID)) {
			g.effects.RevokeAttr(p.ID(), kw)
		}
		return nil
	})
}

// RevokeAttrFromControlled revokes an attr from all creatures controlled by
// the source's controller that match the given filter (e.g. Akron Legionnaire
// revokes AttrCanAttack from non-artifact, non-self creatures you control).
func RevokeAttrFromControlled(attr Attr, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			g.effects.RevokeAttr(p.ID(), attr)
		}
		return nil
	})
}

// NullifyLandwalkEffect creates a continuous effect that nullifies a specific
// landwalk ability (e.g. Great Wall nullifies plainswalk). While the source is
// on the battlefield, creatures with the specified landwalk can be blocked as
// though they didn't have it.
func NullifyLandwalkEffect(kw Attr) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		g.effects.Rules.NullifyLandwalk(kw)
		return nil
	})
}

// BoostControlledCreatures boosts creatures controlled by the source's controller
// that match an optional filter.
func BoostControlledCreatures(power, toughness int, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeCreature) || p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.powerBonus += power
			p.toughBonus += toughness
		}
		return nil
	})
}

// PreventUntapForMatching prevents matching permanents from untapping during
// their controllers' untap steps. The filter uses current characteristics.
func PreventUntapForMatching(filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(layerPostPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		rule := untapRestriction{filter: filter, ability: abilityContextForSource(g, sourceID)}
		g.effects.Rules.untapRestrictions = append(g.effects.Rules.untapRestrictions, rule)
		return nil
	})
}

// IncreaseSpellCostForColor is a continuous effect that increases the cost of
// spells of a given color (e.g. Gloom makes white spells cost {3} more).
func IncreaseSpellCostForColor(color Color, amount int) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		g.effects.Rules.SpellCostIncreases[color] += amount
		return nil
	})
}

// ReduceSpellCostForColor is a continuous effect that reduces the cost of
// spells of a given color (e.g. "Blue spells cost {1} less to cast").
func ReduceSpellCostForColor(color Color, amount int) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		g.effects.Rules.SpellCostReductions[color] += amount
		return nil
	})
}

// ChangeSubTypesForAll changes subtypes of all permanents matching fromSubTypes
// to toSubTypes (e.g. Conversion: all Mountains become Plains).
func ChangeSubTypesForAll(fromSubTypes, toSubTypes []string) ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		for _, p := range g.zones.battlefield {
			if !slices.ContainsFunc(fromSubTypes, p.HasSubType) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			probe := fromSubTypes[0]
			if len(toSubTypes) > 0 {
				probe = toSubTypes[0]
			}
			family, ok := subtypeFamilyForCard(p.Card, probe)
			if ok {
				applySetSubtypes(g, p, family, toSubTypes)
			}
		}
		return nil
	})
}

// BecomesBasicLandTargetEffect replaces a target land's land subtypes and
// printed rules-text abilities with basic land types and their intrinsic mana
// abilities in layer 4. Abilities granted by other effects are preserved. The
// printed abilities and land subtypes return when the effect expires.
func BecomesBasicLandTargetEffect(targetID uuid.UUID, duration Duration, subtypes ...string) ContinuousEffect {
	validateBasicLandSubtypes("BecomesBasicLandTargetEffect", subtypes)
	return TargetEffect(LayerType, duration, targetID, func(g *Game, target *Permanent) error {
		applyBecomesBasicLand(g, target, subtypes)
		return nil
	})
}

// BecomesBasicLandsEffect applies a basic-land-type change to every permanent
// matching filter in layer 4.
func BecomesBasicLandsEffect(filter ObjectFilter, subtypes ...string) ContinuousEffect {
	validateBasicLandSubtypes("BecomesBasicLandsEffect", subtypes)
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		ability := abilityContextForSource(g, sourceID)
		for _, permanent := range g.zones.battlefield {
			if filter.Match(permanent, g, ability) {
				permanent = g.MutablePermanent(permanent.ID())
				if permanent != nil {
					applyBecomesBasicLand(g, permanent, subtypes)
				}
			}
		}
		return nil
	})
}

func validateBasicLandSubtypes(name string, subtypes []string) {
	if len(subtypes) == 0 {
		panic(name + ": at least one basic land type is required")
	}
	for _, subtype := range subtypes {
		if _, ok := basicLandTypeColor(subtype); !ok {
			panic(name + ": invalid basic land type " + subtype)
		}
	}
}

func applyBecomesBasicLand(g *Game, target *Permanent, subtypes []string) {
	applySetSubtypes(g, target, SubtypeLand, subtypes)
}

// BecomesBasicLandTargetUntilSourceLeaves applies a basic-land-type change
// until the effect's source changes zones. It remains active while the source
// is phased out because phasing is not a zone change.
func BecomesBasicLandTargetUntilSourceLeaves(targetID uuid.UUID, subtypes ...string) ContinuousEffect {
	validateBasicLandSubtypes("BecomesBasicLandTargetUntilSourceLeaves", subtypes)
	return TargetEffectWhen(LayerType, Indefinite, targetID, func(g *Game, target *Permanent) error {
		applyBecomesBasicLand(g, target, subtypes)
		return nil
	}, func(g *Game, sourceID uuid.UUID) bool {
		return g.FindPermanentIncludingPhased(sourceID) != nil
	})
}

func isLandSubtype(subtype string) bool {
	switch subtype {
	case "Cave", "Desert", "Forest", "Gate", "Island", "Lair", "Locus", "Mine", "Mountain", "Plains", "Planet", "Power-Plant", "Sphere", "Swamp", "Tower", "Town", "Urza's":
		return true
	default:
		return false
	}
}

func basicLandTypeColor(subtype string) (Color, bool) {
	switch subtype {
	case "Plains":
		return White, true
	case "Island":
		return Blue, true
	case "Swamp":
		return Black, true
	case "Mountain":
		return Red, true
	case "Forest":
		return Green, true
	default:
		return Colorless, false
	}
}

func isBasicLandSubtype(subtype string) bool {
	_, ok := basicLandTypeColor(subtype)
	return ok
}

var intrinsicBasicLandManaAbilities = map[Color]Ability{
	White: NewManaAbility(White),
	Blue:  NewManaAbility(Blue),
	Black: NewManaAbility(Black),
	Red:   NewManaAbility(Red),
	Green: NewManaAbility(Green),
}

func refreshIntrinsicBasicLandManaAbilities(target *Permanent) {
	retained := target.RuntimeAbilities[:0]
	for _, ability := range target.RuntimeAbilities {
		if granted, ok := ability.(*grantedByEffect); ok && granted.intrinsicBasicLandMana {
			continue
		}
		retained = append(retained, ability)
	}
	target.RuntimeAbilities = retained
	if !target.HasType(TypeLand) {
		return
	}
	for _, subtype := range target.computedSubtypes() {
		color, ok := basicLandTypeColor(subtype)
		if !ok || permanentHasManaAbilityColor(target, color) {
			continue
		}
		target.RuntimeAbilities = append(target.RuntimeAbilities, wrapIntrinsicBasicLandManaAbility(intrinsicBasicLandManaAbilities[color]))
	}
}

func permanentHasManaAbilityColor(target *Permanent, color Color) bool {
	for _, ability := range target.RuntimeAbilities {
		for _, production := range ManaProductionsForAbility(ability) {
			if production.Color == color && production.Amount > 0 {
				return true
			}
		}
	}
	return false
}

func removeAllAbilitiesAtCurrentLayer(g *Game, target *Permanent) {
	target.RuntimeAbilities = nil
	target.printedAbilitiesSuppressed = true
	for attr := Attr(1); attr < NumAttrs; attr++ {
		if IsAbilityAttr(attr) {
			g.effects.RevokeAttr(target.ID(), attr)
		}
	}
}

// RemoveAllAbilities makes the target permanent lose all abilities in layer 6
// for the requested duration. Later layer-6 effects can grant abilities back.
func RemoveAllAbilities(targetID uuid.UUID, duration Duration) ContinuousEffect {
	return TargetEffect(LayerAbility, duration, targetID, func(g *Game, target *Permanent) error {
		removeAllAbilitiesAtCurrentLayer(g, target)
		return nil
	})
}

// RemoveAllAbilitiesFromAll makes every matching permanent lose all abilities
// in layer 6 while the source remains on the battlefield.
func RemoveAllAbilitiesFromAll(filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		for _, permanent := range g.FilterBattlefield(filter, abilityContextForSource(g, sourceID)) {
			permanent = g.MutablePermanent(permanent.ID())
			if permanent != nil {
				removeAllAbilitiesAtCurrentLayer(g, permanent)
			}
		}
		return nil
	})
}

// CyclopeanTombEffect overrides subtypes of all permanents with Mire counters to Swamp.
func CyclopeanTombEffect() ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		for _, p := range g.zones.battlefield {
			if !p.HasType(TypeLand) || p.Counters[Mire] == 0 {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			applyBecomesBasicLand(g, p, []string{"Swamp"})
		}
		return nil
	})
}

// PreventAllUntaps prevents ALL permanents from untapping during untap steps (Stasis).
func PreventAllUntaps() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		for _, p := range g.zones.battlefield {
			g.effects.GrantAttr(p.ID(), AttrDoesNotUntap)
		}
		return nil
	})
}

// BoostSelf creates a ContinuousEffect that boosts the source P/T while the SourceCondition passes.
func BoostSelf(power, toughness int, condition SourceCondition) ContinuousEffect {
	var opts []ActiveCondition
	if condition != nil {
		opts = append(opts, WithSourceCondition(condition))
	}
	return FuncContinuousEffect(LayerPT, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.MutablePermanent(sourceID)
		if src == nil {
			return nil
		}
		src.powerBonus += power
		src.toughBonus += toughness
		return nil
	}, opts...)
}

// LimitLandUntaps creates a continuous effect that limits land untaps per turn
// (e.g. Winter Orb). Only active while the source permanent is untapped.
func LimitLandUntaps(limit int) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		if g.effects.Rules.LandUntapMax < 0 || limit < g.effects.Rules.LandUntapMax {
			g.effects.Rules.LandUntapMax = limit
		}
		return nil
	}, SourceUntapped)
}

// LimitCreatureUntaps creates a continuous effect that limits creature untaps per turn
// (e.g. Smoke). Unlike Winter Orb, Smoke does not have a "while untapped" condition.
func LimitCreatureUntaps(limit int) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		if g.effects.Rules.CreatureUntapMax < 0 || limit < g.effects.Rules.CreatureUntapMax {
			g.effects.Rules.CreatureUntapMax = limit
		}
		return nil
	})
}

// AnimateLands creates a continuous effect that turns matching lands into creatures.
// Used by Living Lands (Forests become 1/1 creatures).
func AnimateLands(filter ObjectFilter, power, toughness int) ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		for _, p := range g.FilterBattlefield(filter, abilityContextForSource(g, sourceID)) {
			g.effects.GrantAttr(p.ID(), AttrIsCreature)
			g.effects.GrantAttr(p.ID(), AttrCanAttack)
			g.effects.GrantAttr(p.ID(), AttrCanBlock)
			g.effects.GrantAttr(p.ID(), AttrHasPowerToughness)
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.BasePTOverride = &[2]int{power, toughness}
		}
		return nil
	})
}

// AnimateLandOptions configures a "becomes a creature" effect on a land.
// Per CR 305.7 / 614 layers, an animate effect makes the land also be a
// creature with the specified P/T while keeping its land types/abilities
// intact. SubTypes are added on top of existing subtypes (so a Forest that
// becomes an Elemental is still a Forest), Colors are added on top of
// existing colors, and Keywords are granted at LayerAbility.
type AnimateLandOptions struct {
	Power     int
	Toughness int
	SubTypes  []string
	Colors    []Color
	Keywords  []Attr
}

// applyAnimateLand applies the animate-land mutation to a single permanent.
// The caller is responsible for choosing the layer; this function performs
// the layer-4 (type), layer-5 (color), layer-6 (keyword), and layer-7b
// (P/T) mutations together. Each Apply() cycle resets BasePTOverride,
// subtype-family additions, ColorOverride, granted keyword attrs, and granted
// runtime abilities, so we recompute them from the card baseline here.
func applyAnimateLand(g *Game, target *Permanent, opts AnimateLandOptions) {
	g.effects.GrantAttr(target.ID(), AttrIsCreature)
	g.effects.GrantAttr(target.ID(), AttrCanAttack)
	g.effects.GrantAttr(target.ID(), AttrCanBlock)
	g.effects.GrantAttr(target.ID(), AttrHasPowerToughness)
	target.BasePTOverride = &[2]int{opts.Power, opts.Toughness}

	if len(opts.SubTypes) > 0 {
		target.addSubtypeFamily(SubtypeCreature, opts.SubTypes)
	}

	if len(opts.Colors) > 0 {
		var existing []Color
		if target.ColorOverride != nil {
			existing = *target.ColorOverride
		} else {
			existing = target.Card.Colors()
		}
		merged := make([]Color, 0, len(existing)+len(opts.Colors))
		seen := map[Color]bool{}
		for _, c := range existing {
			if !seen[c] {
				merged = append(merged, c)
				seen[c] = true
			}
		}
		for _, c := range opts.Colors {
			if !seen[c] {
				merged = append(merged, c)
				seen[c] = true
			}
		}
		target.ColorOverride = &merged
	}

	for _, kw := range opts.Keywords {
		g.effects.GrantAttr(target.ID(), kw)
	}
}

// AnimateTargetLand animates a specific land into a creature for the given
// duration (e.g. EndOfTurn for Elemental Uprising). The land remains a land
// (its land subtypes and mana abilities are preserved). Implemented at
// LayerType so type, subtype, color, keyword, and P/T mutations are all
// established in one effect-manager pass.
func AnimateTargetLand(targetID uuid.UUID, opts AnimateLandOptions, duration Duration) ContinuousEffect {
	return TargetEffect(LayerType, duration, targetID, func(g *Game, target *Permanent) error {
		applyAnimateLand(g, target, opts)
		return nil
	})
}

// AnimateLandWhileSourceOnBattlefield animates a specific land for as long as
// the source permanent (the registered source of the effect) remains on the
// battlefield. Used for Awakener Druid: "Target Forest becomes a 4/5 green
// Treefolk creature for as long as Awakener Druid remains on the battlefield."
//
// The source ID is supplied by the effect manager when the effect is
// registered; the target ID is the captured land ID at
// the time the ETB effect resolves.
func AnimateLandWhileSourceOnBattlefield(targetID uuid.UUID, opts AnimateLandOptions) ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		target := g.MutablePermanent(targetID)
		if target == nil {
			return nil
		}
		applyAnimateLand(g, target, opts)
		return nil
	})
}

// AnimateAttachedLand animates the permanent this aura is attached to into a
// creature for as long as the aura remains attached. Used by Vastwood
// Zendikon ("Enchant land. Enchanted land is a 6/4 green Elemental creature
// with trample. It's still a land."). The effect is gated by SourceAttached
// so that detaching/destroying the aura immediately reverts the land.
func AnimateAttachedLand(opts AnimateLandOptions) ContinuousEffect {
	return AttachedEffect(LayerType, func(g *Game, source, target *Permanent) error {
		applyAnimateLand(g, target, opts)
		return nil
	})
}

// GrantManaAbilityToAttached grants an additional mana ability to the
// permanent this aura is attached to. Used by New Horizons ("Enchanted land
// has '{T}: Add {G}' as additional mana ability."). The granted ability is
// wrapped via WrapGrantedAbility so it is cleared and re-installed on each
// Apply() cycle.
func GrantManaAbilityToAttached(productions ...ManaProduction) ContinuousEffect {
	ma := NewMultiManaAbility(productions...)
	return AttachedEffect(LayerAbility, func(g *Game, source, target *Permanent) error {
		target.RuntimeAbilities = append(target.RuntimeAbilities, WrapGrantedAbility(ma))
		return nil
	})
}

// SourceHasManaAbilitiesOpponentLandsCouldProduce grants the source one
// tap-for-mana ability for each color an opponent's land could produce.
func SourceHasManaAbilitiesOpponentLandsCouldProduce() ContinuousEffect {
	allColors := Colors()
	templates := make(map[Color]Ability, len(allColors))
	for _, color := range allColors {
		templates[color] = NewManaAbility(color)
	}
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		source := g.MutablePermanent(sourceID)
		if source == nil {
			return nil
		}
		colors := make(map[Color]bool)
		for _, land := range g.zones.battlefield {
			if land.ControllerID() == source.ControllerID() || !land.HasType(TypeLand) {
				continue
			}
			for _, ability := range land.RuntimeAbilities {
				for _, production := range abilityManaProductions(UnwrapAbility(ability), g, land.ID()) {
					if production.Color == AnyColor {
						for _, color := range allColors {
							colors[color] = true
						}
						continue
					}
					if production.Color != Colorless {
						colors[production.Color] = true
					}
				}
			}
		}
		for _, color := range allColors {
			if !colors[color] {
				continue
			}
			source.RuntimeAbilities = append(source.RuntimeAbilities, WrapGrantedAbility(templates[color]))
		}
		return nil
	})
}

// ---------------------------------------------------------------------------
// Animate artifact effects (P/T = mana value)
// ---------------------------------------------------------------------------

// AnimateArtifactScope controls which artifacts are animated and how.
type AnimateArtifactScope struct {
	mode     int // 0=attached, 1=all, 2=target
	targetID uuid.UUID
	duration Duration
}

// Attached is the scope for aura-based artifact animation (Animate Artifact).
var Attached = AnimateArtifactScope{mode: 0}

// ForAll returns a scope that animates all noncreature artifacts globally.
// Used by Titania's Song.
func ForAll(d Duration) AnimateArtifactScope {
	return AnimateArtifactScope{mode: 1, duration: d}
}

// ForTarget returns a scope that animates a specific artifact by ID.
// Used by Xenic Poltergeist.
func ForTarget(id uuid.UUID, d Duration) AnimateArtifactScope {
	return AnimateArtifactScope{mode: 2, targetID: id, duration: d}
}

// AnimateArtifact returns continuous effects that turn noncreature artifacts into
// artifact creatures with P/T equal to their mana value. Returns separate effects
// for LayerType and LayerPT so other effects (e.g. ability stripping) can layer
// between them correctly.
//
// Scope controls the targeting:
//
//	AnimateArtifact(Attached)                          // aura (Animate Artifact)
//	AnimateArtifact(ForAll(WhileOnBattlefield))        // global (Titania's Song)
//	AnimateArtifact(ForTarget(permID, UntilYourNextTurn)) // targeted (Xenic Poltergeist)
func AnimateArtifact(scope AnimateArtifactScope) []ContinuousEffect {
	switch scope.mode {
	case 0: // attached
		return []ContinuousEffect{
			AttachedEffect(LayerType, func(g *Game, source, target *Permanent) error {
				if target.Card.HasType(TypeCreature) {
					return nil
				}
				g.effects.GrantAttr(target.ID(), AttrIsCreature)
				g.effects.GrantAttr(target.ID(), AttrCanAttack)
				g.effects.GrantAttr(target.ID(), AttrCanBlock)
				g.effects.GrantAttr(target.ID(), AttrHasPowerToughness)
				return nil
			}),
			AttachedEffect(LayerPT, func(g *Game, source, target *Permanent) error {
				if target.Card.HasType(TypeCreature) {
					return nil
				}
				cmc := target.Card.ManaCost().CMC()
				target.BasePTOverride = &[2]int{cmc, cmc}
				return nil
			}),
		}
	case 1: // all
		isNoncreatureArtifactByPrint := func(perm *Permanent) bool {
			return perm.HasType(TypeArtifact) && !perm.Card.HasType(TypeCreature)
		}
		return []ContinuousEffect{
			FuncContinuousEffect(LayerType, scope.duration, func(g *Game, _ uuid.UUID) error {
				for _, perm := range g.AllBattlefield() {
					if isNoncreatureArtifactByPrint(perm) {
						g.GrantAttr(perm.ID(), AttrIsCreature)
						g.GrantAttr(perm.ID(), AttrCanAttack)
						g.GrantAttr(perm.ID(), AttrCanBlock)
						g.GrantAttr(perm.ID(), AttrHasPowerToughness)
					}
				}
				return nil
			}),
			FuncContinuousEffect(LayerPT, scope.duration, func(g *Game, _ uuid.UUID) error {
				for _, perm := range g.AllBattlefield() {
					if isNoncreatureArtifactByPrint(perm) {
						cmc := perm.Card.ManaCost().CMC()
						perm = g.MutablePermanent(perm.ID())
						if perm == nil {
							continue
						}
						perm.BasePTOverride = &[2]int{cmc, cmc}
					}
				}
				return nil
			}),
		}
	default: // target
		return []ContinuousEffect{
			TargetEffect(LayerType, scope.duration, scope.targetID, func(g *Game, target *Permanent) error {
				if target.Card.HasType(TypeCreature) {
					return nil
				}
				g.effects.GrantAttr(target.ID(), AttrIsCreature)
				g.effects.GrantAttr(target.ID(), AttrCanAttack)
				g.effects.GrantAttr(target.ID(), AttrCanBlock)
				g.effects.GrantAttr(target.ID(), AttrHasPowerToughness)
				return nil
			}),
			TargetEffect(LayerPT, scope.duration, scope.targetID, func(g *Game, target *Permanent) error {
				if target.Card.HasType(TypeCreature) {
					return nil
				}
				cmc := target.Card.ManaCost().CMC()
				target.BasePTOverride = &[2]int{cmc, cmc}
				return nil
			}),
		}
	}
}

// GrantColorToAll sets the color of all permanents matching the filter.
func GrantColorToAll(color Color, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerColor, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		colors := []Color{color}
		for _, p := range g.FilterBattlefield(filter, abilityContextForSource(g, sourceID)) {
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			p.ColorOverride = &colors
		}
		return nil
	})
}

// AllowUnlimitedLandPlays creates a continuous effect that removes the land play limit.
// Used by Fastbond.
func AllowUnlimitedLandPlays() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		g.effects.Rules.UnlimitedLandPlays = true
		return nil
	})
}

// WormsOfTheEarthEffect creates a continuous effect preventing players from playing lands and lands from entering the battlefield.
func WormsOfTheEarthEffect() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		g.effects.Rules.SetCantPlayLands(true)
		g.effects.Rules.SetLandsCantEnter(true)
		return nil
	})
}

// ManaConversion creates a continuous effect that allows spending one color as another
// (e.g. Sunglasses of Urza: red→white).
func ManaConversion(from, to Color) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, _ uuid.UUID) error {
		g.effects.Rules.SetManaConversion(from, to)
		return nil
	})
}

// BodyguardContinuous creates a continuous effect for Veteran Bodyguard.
// Only active while the source is untapped.
func BodyguardContinuous() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		g.effects.AddCycleReplacement(&playerToCreatureRedirectReplacement{
			sourceID:        sourceID,
			controllerID:    src.ControllerID(),
			redirectPermID:  src.ID(),
			combatOnly:      true,
			requireUntapped: true,
		})
		return nil
	}, SourceUntapped)
}

// PersonalIncarnationRedirect creates a continuous effect for Personal Incarnation.
// Redirects ALL damage from a player to Personal Incarnation (unlike Veteran Bodyguard
// which only redirects combat damage).
func PersonalIncarnationRedirect() ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		g.effects.AddCycleReplacement(&playerToCreatureRedirectReplacement{
			sourceID:       sourceID,
			controllerID:   src.ControllerID(),
			redirectPermID: src.ID(),
		})
		return nil
	})
}

// ---------------------------------------------------------------------------
// Source conditions (predicates for conditional continuous effects)
// ---------------------------------------------------------------------------

// SourceCondition is a predicate checked by continuous effects to
// decide whether the effect is active. It receives the source permanent and the game.
type SourceCondition func(source *Permanent, g *Game) bool

// WhileSourceAttacking is a SourceCondition that is true only while the source
// permanent is declared as an attacker.
func WhileSourceAttacking(source *Permanent, g *Game) bool {
	return g.combat != nil && g.combat.IsAttacking(source.ID())
}

// WhileSourceUntapped is a SourceCondition true only when the source permanent
// is untapped.
func WhileSourceUntapped(source *Permanent, g *Game) bool {
	return !source.Tapped
}

// WhileControlling is a SourceCondition factory, it creates a SourceCondition that
// ensures the source's controller controls a permanent that matches the filter.
func WhileControlling(filter ObjectFilter) SourceCondition {
	return func(source *Permanent, g *Game) bool {
		ability := AbilityContext{SourceID: source.ID(), Controller: source.ControllerID()}
		return g.AnyBattlefield(And(ControlledBy(ability.Controller), filter), ability)
	}
}

// WhileOpponentControls is a SourceCondition factory that ensures an opponent of
// the source's controller controls a permanent matching the filter.
func WhileOpponentControls(filter ObjectFilter) SourceCondition {
	return func(source *Permanent, g *Game) bool {
		opp := g.GetOpponent(source.ControllerID())
		if opp == nil {
			return false
		}
		ability := AbilityContext{SourceID: source.ID(), Controller: source.ControllerID()}
		return g.AnyBattlefield(And(ControlledBy(opp.PlayerID()), filter), ability)
	}
}

// ---------------------------------------------------------------------------
// Damage prevention continuous effect
// ---------------------------------------------------------------------------

// preventDamageRuleContinuous registers a damage prevention rule each Apply()
// cycle. The toFactory receives the source permanent's ID so filters can
// reference "self" dynamically.
type preventDamageRuleContinuous struct {
	from      ObjectFilter
	toFactory func(sourceID uuid.UUID) ObjectFilter
	condition SourceCondition // optional; nil means always active while on battlefield
}

// PreventDamageFromTo creates a continuous effect that prevents all damage
// from permanents matching `from` to permanents matching the filter produced
// by `toFactory(sourceID)`. The toFactory pattern lets filters like
// IsBandedWith reference the source permanent's ID. An optional SourceCondition
// controls when the rule is active (e.g. WhileSourceAttacking for Camel).
func PreventDamageFromTo(from ObjectFilter, toFactory func(uuid.UUID) ObjectFilter, condition ...SourceCondition) ContinuousEffect {
	var cond SourceCondition
	if len(condition) > 0 {
		cond = condition[0]
	}
	return &preventDamageRuleContinuous{
		from:      from,
		toFactory: toFactory,
		condition: cond,
	}
}

func (e *preventDamageRuleContinuous) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *preventDamageRuleContinuous) Text() string          { return "prevent damage from X to Y" }
func (e *preventDamageRuleContinuous) GetLayer() Layer       { return LayerAbility }
func (e *preventDamageRuleContinuous) GetDuration() Duration { return WhileOnBattlefield }

func (e *preventDamageRuleContinuous) Active(ctx *EffectContext) bool {
	g := ctx.Game
	src := g.FindPermanent(ctx.SourceID)
	if src == nil {
		return false
	}
	if e.condition != nil {
		return e.condition(src, g)
	}
	return true
}

func (e *preventDamageRuleContinuous) Apply(ctx *EffectContext) error {
	g := ctx.Game
	toFilter := e.toFactory(ctx.SourceID)
	g.effects.AddCycleReplacement(&damagePreventionRuleReplacement{
		sourceID: ctx.SourceID,
		from:     e.from,
		to:       toFilter,
	})
	return nil
}

// PreventDamageToSourceByRemovingCounters creates a static prevention effect
// that removes one counter from its source for each 1 damage prevented.
func PreventDamageToSourceByRemovingCounters(counterType CounterType) ContinuousEffect {
	return FuncContinuousEffect(LayerAbility, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		g.effects.AddCycleReplacement(&counterDamagePreventionReplacement{
			sourceID:    sourceID,
			counterType: counterType,
		})
		return nil
	})
}

// preventNoncombatDamageToControllerContinuous prevents all noncombat damage
// dealt to the source's controller and to creatures the controller controls.
// Used by Blessed Sanctuary.
type preventNoncombatDamageToControllerContinuous struct {
}

// PreventNoncombatDamageToControllerAndCreatures creates a continuous effect
// that prevents all noncombat damage that would be dealt to the source's
// controller and to creatures that controller controls.
func PreventNoncombatDamageToControllerAndCreatures() ContinuousEffect {
	return &preventNoncombatDamageToControllerContinuous{}
}

func (e *preventNoncombatDamageToControllerContinuous) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}
func (e *preventNoncombatDamageToControllerContinuous) Text() string {
	return "prevent all noncombat damage"
}
func (e *preventNoncombatDamageToControllerContinuous) GetLayer() Layer {
	return LayerAbility
}

func (e *preventNoncombatDamageToControllerContinuous) GetDuration() Duration {
	return WhileOnBattlefield
}

func (e *preventNoncombatDamageToControllerContinuous) Active(ctx *EffectContext) bool {
	g := ctx.Game
	return g.FindPermanent(ctx.SourceID) != nil
}

func (e *preventNoncombatDamageToControllerContinuous) Apply(ctx *EffectContext) error {
	g := ctx.Game
	src := g.FindPermanent(ctx.SourceID)
	if src == nil {
		return nil
	}
	controller := src.ControllerID()
	g.effects.AddCycleReplacement(&damagePreventionRuleReplacement{
		sourceID:      ctx.SourceID,
		to:            And(IsCreature, ControlledBy(controller)),
		noncombatOnly: true,
	})
	g.effects.AddCycleReplacement(&damagePreventionRuleReplacement{
		sourceID:      ctx.SourceID,
		toPlayerID:    controller,
		noncombatOnly: true,
	})
	return nil
}

// ---------------------------------------------------------------------------
// Doppelganger copy effect
// ---------------------------------------------------------------------------

// doppelgangerCopyEffect stores the values selected by a copy effect.
type doppelgangerCopyEffect struct {
	doppelgangerID uuid.UUID
	copiedName     string
	values         CopiableValues
	options        CopyOptions
}

func (e *doppelgangerCopyEffect) Properties() EffectProperties { return EffectProperties{} }
func (e *doppelgangerCopyEffect) Text() string                 { return "copy creature characteristics" }
func (e *doppelgangerCopyEffect) GetLayer() Layer              { return LayerCopy }
func (e *doppelgangerCopyEffect) GetDuration() Duration        { return Indefinite }
func (e *doppelgangerCopyEffect) Active(ctx *EffectContext) bool {
	g := ctx.Game
	return g.FindPermanent(e.doppelgangerID) != nil
}

func (e *doppelgangerCopyEffect) Apply(ctx *EffectContext) error {
	if ctx.continuous.applied {
		return nil
	}
	g := ctx.Game
	perm := g.MutablePermanent(e.doppelgangerID)
	if perm == nil {
		return nil
	}
	if !ctx.continuous.initialized {
		ctx.continuous.originalValues = perm.Card.CopiableValues()
		ctx.continuous.initialized = true
	}
	values := copyValuesWithOptions(e.values, perm.Card.Colors(), e.options)
	g.applyPermanentCopy(perm, values)
	ctx.continuous.applied = true
	return nil
}

// AddCopyEffect captures the target's copiable characteristics.
func (em *EffectManager) AddCopyEffect(permanentID uuid.UUID, target *Permanent, options ...CopyOptions) {
	values := target.CopiableValues()
	ce := &doppelgangerCopyEffect{doppelgangerID: permanentID, copiedName: values.Name(), values: values}
	if len(options) > 0 {
		ce.options = options[0]
	}
	em.Add(ce, permanentID)
}

// UpdateCopyEffect selects new copiable values and optional copy exceptions.
// If options are absent, the existing copy exceptions remain in effect.
func (em *EffectManager) UpdateCopyEffect(permanentID uuid.UUID, target *Permanent, options ...CopyOptions) {
	for _, effect := range em.effects {
		ce, ok := effect.ContinuousEffect.(*doppelgangerCopyEffect)
		if !ok || ce.doppelgangerID != permanentID {
			continue
		}
		updated := *ce
		ce = &updated
		effect.ContinuousEffect = ce
		ce.values = target.CopiableValues()
		ce.copiedName = ce.values.Name()
		if len(options) > 0 {
			ce.options = options[0]
		}
		effect.applied = false
		return
	}
	em.AddCopyEffect(permanentID, target, options...)
}

// CopyEffectCurrentName returns the name of the creature currently being copied
// by the doppelganger, or "" if no copy effect exists.
func (em *EffectManager) CopyEffectCurrentName(doppelgangerID uuid.UUID) string {
	for _, e := range em.effects {
		if ce, ok := e.ContinuousEffect.(*doppelgangerCopyEffect); ok && ce.doppelgangerID == doppelgangerID {
			return ce.copiedName
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Type-granting continuous effects (CR 614 layer 4) and color-changing
// continuous effects (CR 614 layer 5).
// ---------------------------------------------------------------------------

// addSubTypeAddition appends a subtype to a permanent's additive subtype slice
// without duplicating one already present (in either base subtypes, an
// override, or another addition).
func addSubTypeAddition(p *Permanent, subtype string) {
	p.addSubtypeFamily(SubtypeCreature, []string{subtype})
}

// GrantSubTypeToControlled grants a subtype to all permanents controlled by
// the source's controller that match the given filter (e.g. Allosaurus
// Shepherd's static "All creatures you control that are Elves are also
// Dinosaurs in addition to their other types"). Operates at LayerType.
func GrantSubTypeToControlled(subtype string, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		src := g.FindPermanent(sourceID)
		if src == nil {
			return nil
		}
		ability := AbilityContext{SourceID: sourceID, Controller: src.ControllerID()}
		for _, p := range g.zones.battlefield {
			if p.ControllerID() != src.ControllerID() {
				continue
			}
			if !filter.Match(p, g, ability) || !p.supportsSubtypeFamily(SubtypeCreature) {
				continue
			}
			p = g.MutablePermanent(p.ID())
			if p == nil {
				continue
			}
			addSubTypeAddition(p, subtype)
		}
		return nil
	})
}

// GrantSubTypeToAll grants a subtype to all permanents matching the filter
// (no controller restriction). Operates at LayerType.
func GrantSubTypeToAll(subtype string, filter ObjectFilter) ContinuousEffect {
	return FuncContinuousEffect(LayerType, WhileOnBattlefield, func(g *Game, sourceID uuid.UUID) error {
		for _, p := range g.FilterBattlefield(filter, abilityContextForSource(g, sourceID)) {
			p = g.MutablePermanent(p.ID())
			if p == nil || !p.supportsSubtypeFamily(SubtypeCreature) {
				continue
			}
			addSubTypeAddition(p, subtype)
		}
		return nil
	})
}

// GrantSubTypeToTarget grants a subtype to a specific permanent for the given
// duration ("in addition to its other types"). Operates at LayerType.
func GrantSubTypeToTarget(targetID uuid.UUID, subtype string, duration Duration) ContinuousEffect {
	return AddSubtypes(targetID, SubtypeCreature, duration, subtype)
}

// SetSubtypes replaces the target permanent's subtypes in one subtype family.
// Subtypes belonging to every other family are retained.
func SetSubtypes(targetID uuid.UUID, family SubtypeFamily, duration Duration, subtypes ...string) ContinuousEffect {
	validateSubtypeChange("SetSubtypes", family, subtypes)
	return TargetEffect(LayerType, duration, targetID, func(g *Game, target *Permanent) error {
		applySetSubtypes(g, target, family, subtypes)
		return nil
	})
}

func applySetSubtypes(g *Game, target *Permanent, family SubtypeFamily, subtypes []string) {
	if !target.supportsSubtypeFamily(family) {
		return
	}
	target.setSubtypeFamily(family, subtypes)
	if family == SubtypeLand && slices.ContainsFunc(subtypes, isBasicLandSubtype) {
		removeAllAbilitiesAtCurrentLayer(g, target)
	}
	refreshIntrinsicBasicLandManaAbilities(target)
}

// AddSubtypes adds subtypes in one subtype family without replacing existing
// subtypes in that family or any other family.
func AddSubtypes(targetID uuid.UUID, family SubtypeFamily, duration Duration, subtypes ...string) ContinuousEffect {
	validateSubtypeChange("AddSubtypes", family, subtypes)
	return TargetEffect(LayerType, duration, targetID, func(_ *Game, target *Permanent) error {
		if !target.supportsSubtypeFamily(family) {
			return nil
		}
		target.addSubtypeFamily(family, subtypes)
		refreshIntrinsicBasicLandManaAbilities(target)
		return nil
	})
}

func validateSubtypeChange(name string, family SubtypeFamily, subtypes []string) {
	if !family.valid() {
		panic(name + ": invalid subtype family")
	}
	for _, subtype := range subtypes {
		if subtype == "" {
			panic(name + ": subtype must not be empty")
		}
		if knownFamily, ok := knownSubtypeFamily(subtype); ok && knownFamily != family {
			panic(name + ": subtype belongs to a different subtype family: " + subtype)
		}
	}
}

// BecomesSubType replaces the (creature) subtypes of a specific permanent with
// the given subtype until the given duration expires (e.g. Wishful Merfolk
// "becomes a Human until end of turn"). The card retains all its types
// (creature/etc.) but its printed subtypes are overridden. Operates at
// LayerType.
func BecomesSubType(targetID uuid.UUID, subtype string, duration Duration) ContinuousEffect {
	return SetSubtypes(targetID, SubtypeCreature, duration, subtype)
}

// BecomesColor replaces the colors of a specific permanent with the given
// color until the given duration expires (e.g. Scuttlemutt "Target creature
// becomes the chosen color until end of turn"). Operates at LayerColor.
func BecomesColor(targetID uuid.UUID, color Color, duration Duration) ContinuousEffect {
	return TargetEffect(LayerColor, duration, targetID, func(g *Game, target *Permanent) error {
		colors := []Color{color}
		target.ColorOverride = &colors
		return nil
	})
}

// BecomesColors is the multi-color variant of BecomesColor.
func BecomesColors(targetID uuid.UUID, colors []Color, duration Duration) ContinuousEffect {
	cs := make([]Color, len(colors))
	copy(cs, colors)
	return TargetEffect(LayerColor, duration, targetID, func(g *Game, target *Permanent) error {
		out := make([]Color, len(cs))
		copy(out, cs)
		target.ColorOverride = &out
		return nil
	})
}
