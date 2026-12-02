package mage

import (
	"fmt"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

type tapObjectsEffect struct {
	selector ObjectSelector
	untap    bool
	text     string
}

// TapObjects creates an effect that taps the selected permanents.
func TapObjects(selector ObjectSelector) Effect {
	if selector == nil {
		selector = legacyFirstReference{}
	}
	return &tapObjectsEffect{selector: selector}
}

// UntapObjects creates an effect that untaps the selected permanents.
func UntapObjects(selector ObjectSelector) Effect {
	if selector == nil {
		selector = legacyFirstReference{}
	}
	return &tapObjectsEffect{selector: selector, untap: true}
}

func (e *tapObjectsEffect) Text() string {
	if e.text != "" {
		return e.text
	}
	if e.untap {
		if isSourceSelector(e.selector) {
			return "Untap this permanent"
		}
		return "untap target permanent"
	}
	if isAttachedSelector(e.selector) {
		return "Tap enchanted creature"
	}
	if isMassSelector(e.selector) {
		return "tap matching permanents"
	}
	return "tap target permanent"
}

func (e *tapObjectsEffect) Properties() EffectProperties {
	if e.untap {
		if isSourceSelector(e.selector) {
			return EffectProperties{}
		}
		return EffectProperties{Outcome: OutcomeBenefit}
	}
	return EffectProperties{Outcome: OutcomeDetriment, Taps: true, Mass: isMassSelector(e.selector)}
}

func (e *tapObjectsEffect) Apply(ctx *EffectContext) error {
	for _, perm := range resolvePermanents(ctx, e.selector) {
		if e.untap {
			ctx.Game.UntapPermanent(perm)
		} else {
			ctx.Game.TapPermanent(perm)
		}
	}
	return nil
}

// UntapTarget creates an effect that untaps a target permanent.
func UntapTarget() Effect {
	return UntapObjects(legacyFirstReference{})
}

// UntapTargetStep returns the Effect for use as a pipeline/ForEach inner step.
func UntapTargetStep() Effect { return UntapTarget() }

// UntapSource creates an effect that untaps the source permanent.
func UntapSource() Effect {
	return UntapObjects(SourceObject())
}

// TapAttachedCreature creates an effect that taps the creature the source aura is attached to.
func TapAttachedCreature() Effect {
	return TapObjects(ToAttached())
}

// tapOrUntapTargetEffect lets you tap or untap a target permanent.
type tapOrUntapTargetEffect struct{}

// TapOrUntapTarget creates an effect that toggles a target permanent's tapped state (e.g. Twiddle).
func TapOrUntapTarget() Effect {
	return &tapOrUntapTargetEffect{}
}

func (e *tapOrUntapTargetEffect) Text() string {
	return "Tap or untap target permanent"
}
func (e *tapOrUntapTargetEffect) Properties() EffectProperties { return EffectProperties{} }

type controlledBattlefieldObjects struct {
	player PlayerSelector
	filter ObjectFilter
}

func (controlledBattlefieldObjects) Text() string { return "matching permanents" }
func (s controlledBattlefieldObjects) Select(ctx *EffectContext) []uuid.UUID {
	ability := ctx.abilityContext()
	var ids []uuid.UUID
	for _, pid := range s.player.Select(ctx) {
		for _, p := range ctx.Game.FilterBattlefield(And(ControlledBy(pid), s.filter), ability) {
			ids = append(ids, p.ID())
		}
	}
	return ids
}

// TapAllLands creates an effect that taps all lands a target player controls.
func TapAllLands() Effect {
	return &tapObjectsEffect{
		selector: controlledBattlefieldObjects{player: legacyFirstReference{}, filter: IsLand},
		text:     "Tap all lands target player controls",
	}
}

// removeFromCombatEffect removes a target creature from combat.
type removeFromCombatEffect struct{ unblock bool }

// RemoveFromCombat creates an effect that removes a target creature from combat.
func RemoveFromCombat() Effect { return &removeFromCombatEffect{} }

// RemoveFromCombatAndUnblock removes the target from combat and unblocks each attacker it blocked alone.
func RemoveFromCombatAndUnblock() Effect { return &removeFromCombatEffect{unblock: true} }

func (e *removeFromCombatEffect) Text() string {
	if e.unblock {
		return "Remove target creature from combat. Unblock each attacker it blocked alone."
	}
	return "Remove target creature from combat"
}
func (e *removeFromCombatEffect) Properties() EffectProperties { return EffectProperties{} }

// makeUnblockableUntilEndOfTurnEffect makes a target creature unblockable until end of turn.
type makeUnblockableUntilEndOfTurnEffect struct{}

// MakeUnblockableUntilEndOfTurn creates an effect that makes a target creature unblockable until end of turn.
func MakeUnblockableUntilEndOfTurn() Effect {
	return &makeUnblockableUntilEndOfTurnEffect{}
}

func (e *makeUnblockableUntilEndOfTurnEffect) Text() string {
	return "Target creature can't be blocked this turn"
}
func (e *makeUnblockableUntilEndOfTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// preventAttackingUntilEndOfTurnEffect makes a target creature unable to attack
// for the rest of this turn. Used for instant-speed "target creature can't
// attack this turn" cards. Per CR 506.4a, if applied after the target has
// already been declared as an attacker, the creature stays in combat — the
// effect only prevents future declarations this turn.
type preventAttackingUntilEndOfTurnEffect struct{}

// PreventAttackingTargetUntilEndOfTurn creates an effect that prevents a target
// creature from attacking this turn (CR 506.4a).
func PreventAttackingTargetUntilEndOfTurn() Effect {
	return &preventAttackingUntilEndOfTurnEffect{}
}

func (*preventAttackingUntilEndOfTurnEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	eff := PreventAttackingUntilEndOfTurn(perm.ID())
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}

func (e *preventAttackingUntilEndOfTurnEffect) Text() string {
	return "Target creature can't attack this turn"
}
func (e *preventAttackingUntilEndOfTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// doubleSourcePowerEffect doubles the source creature's power until end of turn.
type doubleSourcePowerEffect struct{}

// DoubleTargetPower creates an effect that doubles a target creature's power until end of turn (e.g. Berserk).
func DoubleTargetPower() Effect {
	return &doubleSourcePowerEffect{}
}

func (e *doubleSourcePowerEffect) Text() string {
	return "Target creature's power is doubled until end of turn"
}
func (e *doubleSourcePowerEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// replaceKeywordEffect replaces one keyword with another on a target permanent.
type replaceKeywordEffect struct {
	from Keyword
	to   Keyword
}

// ReplaceKeywordEffect creates an effect that replaces one keyword with another on a target permanent
// as a continuous effect (e.g. replacing Flying with a different evasion).
func ReplaceKeywordEffect(from, to Keyword) Effect {
	return &replaceKeywordEffect{from: from, to: to}
}

func (e *replaceKeywordEffect) Text() string {
	return fmt.Sprintf("Replace %s with %s", e.from, e.to)
}
func (e *replaceKeywordEffect) Properties() EffectProperties { return EffectProperties{} }

// regenerateSourceEffect sets a regeneration shield on the source.
type regenerateSourceEffect struct{}

// RegenerateSource creates an effect that sets a regeneration shield on the source permanent.
func RegenerateSource() Effect {
	return &regenerateSourceEffect{}
}

func (e *regenerateSourceEffect) Text() string { return "Regenerate ~" }
func (e *regenerateSourceEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, Regenerates: true}
}

// regenerateTargetEffect sets a regeneration shield on the target.
type regenerateTargetEffect struct{}

// RegenerateTarget creates an effect that sets a regeneration shield on a target creature.
func RegenerateTarget() Effect {
	return &regenerateTargetEffect{}
}

func (e *regenerateTargetEffect) Text() string { return "Regenerate target creature" }
func (e *regenerateTargetEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, Regenerates: true}
}

type regenerateObjectsEffect struct {
	selector ObjectSelector
}

// RegenerateObjects adds a regeneration shield to each selected permanent.
func RegenerateObjects(selector ObjectSelector) Effect {
	return &regenerateObjectsEffect{selector: selector}
}

func (e *regenerateObjectsEffect) Text() string { return "Regenerate " + e.selector.Text() }
func (e *regenerateObjectsEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, Regenerates: true}
}
func (e *regenerateObjectsEffect) Apply(ctx *EffectContext) error {
	for _, perm := range resolvePermanents(ctx, e.selector) {
		ctx.Game.AddRegenerationShield(perm.ID())
	}
	return nil
}

type tapOrUntapObjectsEffect struct {
	selector ObjectSelector
}

// TapOrUntapObjects lets the controller tap or untap each selected permanent.
func TapOrUntapObjects(selector ObjectSelector) Effect {
	return &tapOrUntapObjectsEffect{selector: selector}
}

func (e *tapOrUntapObjectsEffect) Text() string { return "Tap or untap " + e.selector.Text() }
func (e *tapOrUntapObjectsEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (e *tapOrUntapObjectsEffect) Apply(ctx *EffectContext) error {
	player := ctx.Game.GetPlayer(ctx.Controller)
	if player == nil {
		return ErrPlayerNotFound
	}
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		choice := player.ChooseMode([]string{"Tap", "Untap"}, "tap or untap "+perm.Name())
		if choice == 1 {
			ctx.Game.UntapPermanent(perm)
		} else {
			ctx.Game.TapPermanent(perm)
		}
	}
	return nil
}

type phaseOutObjectsEffect struct {
	selector ObjectSelector
}

// PhaseOutObjects phases out each selected permanent (CR 702.26).
func PhaseOutObjects(selector ObjectSelector) Effect {
	return &phaseOutObjectsEffect{selector: selector}
}

func (e *phaseOutObjectsEffect) Text() string { return "Phase out " + e.selector.Text() }
func (e *phaseOutObjectsEffect) Properties() EffectProperties {
	return EffectProperties{}
}
func (e *phaseOutObjectsEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	for _, perm := range perms {
		ctx.Game.PhaseOut(perm.ID())
	}
	if len(perms) > 0 {
		ctx.Game.ApplyContinuousEffects()
	}
	return nil
}

// markDestroyAtEOTAfterNActivationsEffect tracks pump activations using Charge
// counters. When the count reaches the threshold, sets DestroyAtEndOfTurn.
type markDestroyAtEOTAfterNActivationsEffect struct {
	threshold int
}

// MarkDestroyAtEOTAfterNActivations creates an effect that tracks activations via Charge counters.
// When the count reaches the threshold, the source is destroyed at end of turn (e.g. Basalt Monolith variant).
func MarkDestroyAtEOTAfterNActivations(threshold int) Effect {
	return &markDestroyAtEOTAfterNActivationsEffect{threshold: threshold}
}

func (e *markDestroyAtEOTAfterNActivationsEffect) Text() string {
	return fmt.Sprintf("if activated %d+ times, destroy at end of turn", e.threshold)
}
func (e *markDestroyAtEOTAfterNActivationsEffect) Properties() EffectProperties {
	return EffectProperties{}
}

// stunEffect causes the selected permanent to skip its next untap attempt
// during its then-controller's untap step. No counter is placed.
type stunEffect struct {
	selector ObjectSelector
}

// StunCreature creates an effect that causes the targeted permanent to skip its
// next untap step. Defaults to targeting the resolved target; chain
// .Targeting(...) to apply to the source.
func StunCreature() *stunEffect {
	return &stunEffect{selector: ToTarget()}
}

// SkipNextUntapTarget creates the explicit one-shot untap-skipping effect.
// StunCreature is retained as its compatibility name.
func SkipNextUntapTarget() *stunEffect {
	return StunCreature()
}

// Targeting sets which permanent the stun applies to.
func (e *stunEffect) Targeting(sel ObjectSelector) *stunEffect {
	e.selector = sel
	return e
}

func (e *stunEffect) Text() string { return "stun" }
func (e *stunEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// destroyTargetAtEndOfTurnEffect marks a creature for destruction at end of turn.
type destroyTargetAtEndOfTurnEffect struct{}

// DestroyTargetAtEndOfTurn creates an effect that registers a delayed trigger to destroy
// the target creature at the next end step.
func DestroyTargetAtEndOfTurn() Effect {
	return &destroyTargetAtEndOfTurnEffect{}
}

func (e *destroyTargetAtEndOfTurnEffect) Text() string {
	return "Destroy target creature at end of turn"
}
func (e *destroyTargetAtEndOfTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// setBasePTUntilEndOfTurnEffect sets a target creature's base P/T until end of turn.
type setBasePTUntilEndOfTurnEffect struct {
	power     int
	toughness int
}

// SetPTUntilEndOfTurn creates an effect that sets the target creature's base P/T
// until end of turn (e.g. Sorceress Queen: 0/2).
func SetPTUntilEndOfTurn(power, toughness int, target PermanentSelector) Effect {
	return &setBasePTUntilEndOfTurnEffect{power: power, toughness: toughness}
}

func (e *setBasePTUntilEndOfTurnEffect) Text() string {
	return fmt.Sprintf("target creature has base power and toughness %d/%d until end of turn", e.power, e.toughness)
}
func (e *setBasePTUntilEndOfTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// setBasePowerUntilEndOfTurnEffect sets a target creature's base power until end of turn.
type setBasePowerUntilEndOfTurnEffect struct {
	power int
}

// SetPowerUntilEndOfTurn creates an effect that sets the target creature's base power
// until end of turn (e.g. Singing Tree, Island of Wak-Wak: power becomes 0).
func SetPowerUntilEndOfTurn(power int, target PermanentSelector) Effect {
	return &setBasePowerUntilEndOfTurnEffect{power: power}
}

func (e *setBasePowerUntilEndOfTurnEffect) Text() string {
	return fmt.Sprintf("target creature has base power %d until end of turn", e.power)
}
func (e *setBasePowerUntilEndOfTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// --- Combat effect executors ---

func (*tap) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for tap")
	}
	return TapObjects(legacyFirstReference{}).Apply(ctx)
}

func (*tapOrUntapTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	caster := ctx.Game.GetPlayer(ctx.Controller)
	if caster == nil {
		return nil
	}
	mode := caster.ChooseMode([]string{"Tap", "Untap"}, "Twiddle")
	if mode == 0 {
		ctx.Game.TapPermanent(perm)
	} else {
		ctx.Game.UntapPermanent(perm)
	}
	return nil
}

func (e *removeFromCombatEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	ctx.Game.combat.removeFromCombat(perm.ID(), e.unblock)
	return nil
}

func (*makeUnblockableUntilEndOfTurnEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	eff := TemporaryKeyword(perm.ID(), UnblockableKW)
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}

func (*doubleSourcePowerEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	currentPower := perm.CurrentPower(ctx.Game)
	eff := TemporaryBoost(perm.ID(), currentPower, 0)
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}

func (e *replaceKeywordEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	eff := KeywordReplacement(perm.ID(), e.from, e.to)
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}

func (*regenerateSourceEffect) Apply(ctx *EffectContext) error {
	if ctx.Game.ResolvingSourcePermanent(ctx.SourceID) == nil {
		return nil
	}
	ctx.Game.AddRegenerationShield(ctx.SourceID)
	return nil
}

func (*regenerateTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	ctx.Game.AddRegenerationShield(perm.ID())
	return nil
}

func (e *markDestroyAtEOTAfterNActivationsEffect) Apply(ctx *EffectContext) error {
	perm := ctx.Game.FindPermanent(ctx.SourceID)
	if perm == nil {
		return nil
	}
	perm.AddCounter(Charge, 1)
	if int(perm.Counters[Charge]) >= e.threshold {
		ctx.Game.RegisterDelayedTrigger(&DelayedTrigger{
			EventType:  EvtEndStep,
			TargetID:   perm.ID(),
			Effects:    []Effect{DestroyTarget()},
			SourceID:   ctx.SourceID,
			Controller: ctx.Controller,
		})
	}
	return nil
}

func (e *stunEffect) Apply(ctx *EffectContext) error {
	perms := resolvePermanents(ctx, e.selector)
	if len(perms) == 0 {
		return nil
	}
	for _, perm := range perms {
		ctx.Game.SkipNextUntap(perm.ID())
	}
	return nil
}

func (*destroyTargetAtEndOfTurnEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	ctx.Game.RegisterDelayedTrigger(&DelayedTrigger{
		EventType:  EvtEndStep,
		TargetID:   perm.ID(),
		Effects:    []Effect{DestroyTarget()},
		SourceID:   ctx.SourceID,
		Controller: ctx.Controller,
	})
	return nil
}

func (e *setBasePTUntilEndOfTurnEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for set P/T")
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	eff := SetBasePT(perm.ID(), e.power, e.toughness)
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}

func (e *setBasePowerUntilEndOfTurnEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for set power")
	}
	perm := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if perm == nil {
		return nil
	}
	eff := SetBasePower(perm.ID(), e.power)
	ctx.Game.AddContinuousEffect(eff, ctx.SourceID)
	ctx.Game.ApplyContinuousEffects()
	return nil
}
