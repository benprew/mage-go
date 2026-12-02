package mage

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// counterSpellEffect counters a target spell on the stack.
type counterSpellEffect struct{ selector ObjectSelector }

// CounterSpell creates an effect that counters a target spell on the stack.
func CounterSpell() Effect {
	return &counterSpellEffect{}
}

// CounterSelectedSpell counters the selected spell on the stack.
func CounterSelectedSpell(selector ObjectSelector) Effect {
	return &counterSpellEffect{selector: selector}
}

func (e *counterSpellEffect) Text() string {
	if ref, ok := e.selector.(objectReference); ok && ref.kind == "event spell" {
		return "counter that spell"
	}
	return "counter target spell"
}
func (e *counterSpellEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// counterSpellIfColorEffect counters a target spell only if it matches a specific color.
type counterSpellIfColorEffect struct {
	color Color
}

// CounterSpellIfColor creates an effect that counters a target spell only if it matches the given color
// (e.g. Blue Elemental Blast, Red Elemental Blast).
func CounterSpellIfColor(c Color) Effect {
	return &counterSpellIfColorEffect{color: c}
}

func (e *counterSpellIfColorEffect) Text() string {
	return fmt.Sprintf("Counter target %s spell", e.color)
}
func (e *counterSpellIfColorEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// counterSpellIfXMeetsOrExceedsCMCEffect counters a spell only if X >= its CMC.
type counterSpellIfXMeetsOrExceedsCMCEffect struct{}

// CounterSpellIfXMeetsCMC counters a target spell if X is at least its mana value.
// Use a target filter when X must equal the mana value.
func CounterSpellIfXMeetsCMC() Effect {
	return &counterSpellIfXMeetsOrExceedsCMCEffect{}
}

func (e *counterSpellIfXMeetsOrExceedsCMCEffect) Text() string {
	return "Counter target spell if X >= its mana value"
}
func (e *counterSpellIfXMeetsOrExceedsCMCEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// powerSinkEffect counters a spell unless its controller pays X mana.
type powerSinkEffect struct{}

// PowerSinkEffect creates an effect that counters a spell unless its controller pays X mana;
// a controller who doesn't pay also taps all lands with mana abilities and loses all unspent
// mana (Power Sink).
func PowerSinkEffect() Effect {
	return &powerSinkEffect{}
}

func (e *powerSinkEffect) Text() string {
	return "Counter target spell unless its controller pays {X}"
}
func (e *powerSinkEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// addManaEffect adds mana to the controller's pool.
type addManaEffect struct {
	color  Color
	amount int
}

// AddMana creates an effect that adds mana of the given color to the controller's pool.
func AddMana(color Color, amount int) Effect {
	return &addManaEffect{color: color, amount: amount}
}

func (e *addManaEffect) Text() string {
	return fmt.Sprintf("add %d %s mana", e.amount, e.color)
}
func (e *addManaEffect) Properties() EffectProperties { return EffectProperties{} }

// addAnyManaEffect adds mana of any one color to the controller's pool.
type addAnyManaEffect struct {
	amount int
}

// AddAnyMana creates an effect that adds mana of any one color (player chooses) to the controller's pool.
func AddAnyMana(amount int, _ Color) Effect {
	return &addAnyManaEffect{amount: amount}
}

func (e *addAnyManaEffect) Text() string {
	return fmt.Sprintf("add %d mana of any one color", e.amount)
}
func (e *addAnyManaEffect) Properties() EffectProperties { return EffectProperties{} }

// createTokenEffect creates a token creature on the battlefield.
type createTokenEffect struct {
	name      string
	power     int
	toughness int
	types     []CardType
	subTypes  []string
	keywords  []Keyword
	colors    []Color
	abilities []Ability
	count     int
}

// CreateToken creates an effect that puts a token creature onto the battlefield.
func CreateToken(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return CreateColoredTokens(1, name, power, toughness, nil, types, subTypes, keywords...)
}

// CreateTokens creates an effect that puts N token creatures onto the battlefield.
func CreateTokens(count int, name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return CreateColoredTokens(max(1, count), name, power, toughness, nil, types, subTypes, keywords...)
}

// TokenWithAbilities decorates a token-creation effect (CreateToken /
// CreateTokens / CreateColoredToken) with extra abilities that each created
// token instance carries. Used by spells whose Oracle text grants the token
// itself a triggered or static ability — e.g. Dance with Devils' "When this
// token dies, it deals 1 damage to any target." Per CR 111.10 / 113.3, those
// abilities exist on the token object (not on the creating spell), and they
// continue to work after the spell that made the token has resolved.
//
// Decomposition rationale: keeps the four base CreateToken* constructors
// minimal (no abilities slot in their signatures) and treats "abilities on
// the token" as an orthogonal concern attached after construction.
func TokenWithAbilities(base Effect, abilities ...Ability) Effect {
	t, ok := base.(*createTokenEffect)
	if !ok {
		return base
	}
	clone := *t
	clone.abilities = append([]Ability(nil), t.abilities...)
	clone.abilities = append(clone.abilities, abilities...)
	return &clone
}

// CreateColoredToken creates an effect that puts a colored token creature onto the battlefield.
func CreateColoredToken(name string, power, toughness int, colors []Color, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return CreateColoredTokens(1, name, power, toughness, colors, types, subTypes, keywords...)
}

// CreateColoredTokens creates count tokens with the supplied characteristics in one event.
func CreateColoredTokens(count int, name string, power, toughness int, colors []Color, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenEffect{
		name:      name,
		power:     power,
		toughness: toughness,
		types:     slices.Clone(types),
		subTypes:  slices.Clone(subTypes),
		keywords:  slices.Clone(keywords),
		colors:    slices.Clone(colors),
		count:     count,
	}
}

func (e *createTokenEffect) Text() string {
	name := strings.TrimSuffix(e.name, " Token")
	if e.count == 1 {
		return fmt.Sprintf("create a %d/%d %s token", e.power, e.toughness, name)
	}
	return fmt.Sprintf("create %d %d/%d %s tokens", e.count, e.power, e.toughness, name)
}
func (e *createTokenEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, TokenPower: e.power, TokenToughness: e.toughness}
}

// createTokenAttackingEffect creates a token creature that enters the
// battlefield attacking the defending player (CR 508.4). AttacksTrigger does
// not fire for such tokens (CR 508.3a).
type createTokenAttackingEffect struct {
	name      string
	power     int
	toughness int
	types     []CardType
	subTypes  []string
	keywords  []Keyword
}

// CreateTokenAttacking creates an effect that puts a creature token onto the
// battlefield attacking the defending player (the controller's opponent in a
// 2-player game). Per CR 508.4, such a creature is "attacking" but never
// "attacked"; AttacksTrigger abilities do not fire.
func CreateTokenAttacking(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenAttackingEffect{
		name:      name,
		power:     power,
		toughness: toughness,
		types:     types,
		subTypes:  subTypes,
		keywords:  keywords,
	}
}

func (e *createTokenAttackingEffect) Apply(ctx *EffectContext) error {
	token := NewToken(e.name, e.power, e.toughness, e.types, e.subTypes, nil, e.keywords...)
	token.SetOwner(ctx.Controller)
	var defenderID uuid.UUID
	for _, p := range ctx.Game.AllPlayers() {
		if p.PlayerID() != ctx.Controller {
			defenderID = p.PlayerID()
			break
		}
	}
	ctx.Game.PutTokenOnBattlefieldAttacking(token, ctx.Controller, defenderID)
	return nil
}

func (e *createTokenAttackingEffect) Text() string {
	return fmt.Sprintf("create a %d/%d %s token attacking defending player", e.power, e.toughness, e.name)
}
func (e *createTokenAttackingEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, TokenPower: e.power, TokenToughness: e.toughness}
}

// createTokenBlockingEffect creates a token creature that enters the
// battlefield blocking a target attacking creature (CR 509.4). The single
// target is the attacker the token will block.
type createTokenBlockingEffect struct {
	name      string
	power     int
	toughness int
	types     []CardType
	subTypes  []string
	keywords  []Keyword
}

// CreateTokenBlocking creates an effect that puts a creature token onto the
// battlefield blocking a target attacking creature. Per CR 509.4 the token is
// "blocking" but never "blocked"; BlocksTrigger abilities do not fire.
func CreateTokenBlocking(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenBlockingEffect{
		name:      name,
		power:     power,
		toughness: toughness,
		types:     types,
		subTypes:  subTypes,
		keywords:  keywords,
	}
}

func (e *createTokenBlockingEffect) Apply(ctx *EffectContext) error {
	token := NewToken(e.name, e.power, e.toughness, e.types, e.subTypes, nil, e.keywords...)
	token.SetOwner(ctx.Controller)
	var attackerID uuid.UUID
	if len(ctx.legacyTargets()) > 0 {
		attackerID = ctx.legacyTargets()[0]
	}
	ctx.Game.PutTokenOnBattlefieldBlocking(token, ctx.Controller, attackerID)
	return nil
}

func (e *createTokenBlockingEffect) Text() string {
	return fmt.Sprintf("create a %d/%d %s token blocking target attacker", e.power, e.toughness, e.name)
}
func (e *createTokenBlockingEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, TokenPower: e.power, TokenToughness: e.toughness}
}

// cloneTargetEffect copies target permanent's characteristics onto the source
// card. If additionalTypes are provided, they are added after cloning (e.g.
// Copy Artifact adds TypeEnchantment). Target filtering is handled by the
// Target passed to NewTargetedSpell, not by this effect.
type cloneTargetEffect struct {
	additionalTypes []CardType
}

// CloneTarget creates an effect that copies a target permanent's characteristics onto the source.
// Additional types (e.g. TypeEnchantment for Copy Artifact) are added after cloning.
func CloneTarget(additionalTypes ...CardType) Effect {
	return &cloneTargetEffect{additionalTypes: additionalTypes}
}

func (e *cloneTargetEffect) Text() string {
	return "enters the battlefield as a copy of target permanent"
}
func (e *cloneTargetEffect) Properties() EffectProperties { return EffectProperties{} }

// copySpellOnStackEffect copies the top spell on the stack. Used by Fork.
type copySpellOnStackEffect struct{}

// CopySpellOnStack creates an effect that copies the target spell on the stack.
func CopySpellOnStack() Effect {
	return &copySpellOnStackEffect{}
}

func (e *copySpellOnStackEffect) Text() string {
	return "copy target instant or sorcery spell"
}
func (e *copySpellOnStackEffect) Properties() EffectProperties { return EffectProperties{} }

type copySpellAndMayChooseNewTargetsEffect struct {
	effects []Effect
}

// CopySpellAndMayChooseNewTargetsWithEffects copies the target spell and lets
// its controller choose new targets. The supplied effects then target the copy.
func CopySpellAndMayChooseNewTargetsWithEffects(effects ...Effect) Effect {
	return &copySpellAndMayChooseNewTargetsEffect{effects: append([]Effect(nil), effects...)}
}

func (e *copySpellAndMayChooseNewTargetsEffect) Text() string {
	var text strings.Builder
	text.WriteString("copy target instant or sorcery spell. You may choose new targets for the copy")
	for _, effect := range e.effects {
		text.WriteString("; " + effect.Text())
	}
	return text.String()
}

func (e *copySpellAndMayChooseNewTargetsEffect) Properties() EffectProperties {
	return EffectProperties{}
}

func (e *copySpellAndMayChooseNewTargetsEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	cp := ctx.Game.CopySpellOnStack(ctx.legacyTargets()[0], ctx.Controller, true)
	if cp == nil {
		return nil
	}
	copyCtx := *ctx
	copyCtx.Targets = []uuid.UUID{cp.SourceID}
	copyCtx.TargetGroups = [][]uuid.UUID{copyCtx.Targets}
	copyCtx.declaredTargets = true
	for _, effect := range e.effects {
		if err := effect.Apply(&copyCtx); err != nil {
			return err
		}
	}
	return nil
}

// attachToTargetEffect attaches the source (aura/equipment) to the target.
type attachToTargetEffect struct{}

// AttachToTarget creates an effect that attaches the source (aura or equipment) to the target permanent.
func AttachToTarget() Effect {
	return &attachToTargetEffect{}
}

func (e *attachToTargetEffect) Text() string                 { return "attach to target" }
func (e *attachToTargetEffect) Properties() EffectProperties { return EffectProperties{} }

// ControlChangeTarget creates an effect that gives the controller permanent control of a target (e.g. Control Magic).
func ControlChangeTarget() Effect {
	return GainControl()
}

// extraTurnEffect gives the controller an extra turn.
type extraTurnEffect struct{}

// ExtraTurn creates an effect that gives the controller an extra turn (e.g. Time Walk).
func ExtraTurn() Effect {
	return &extraTurnEffect{}
}

func (e *extraTurnEffect) Text() string { return "take an extra turn after this one" }
func (e *extraTurnEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// changeColorEffect changes a target spell or permanent's color.
type changeColorEffect struct {
	color Color
}

// ChangeColorEffect creates an effect that changes a target spell or permanent's color.
func ChangeColorEffect(color Color) Effect {
	return &changeColorEffect{color: color}
}

func (e *changeColorEffect) Text() string {
	return fmt.Sprintf("Target spell or permanent becomes %s", e.color)
}
func (e *changeColorEffect) Properties() EffectProperties { return EffectProperties{} }

// counterUnlessPayEffect counters a target spell unless its controller pays a cost.
type counterUnlessPayEffect struct {
	cost string
}

// CounterUnlessPay creates an effect that counters a target spell unless its
// controller pays the specified mana cost (e.g. Force Spike, Mana Leak).
func CounterUnlessPay(cost string) Effect {
	return &counterUnlessPayEffect{cost: cost}
}

func (e *counterUnlessPayEffect) Text() string {
	return fmt.Sprintf("Counter target spell unless its controller pays %s", e.cost)
}
func (e *counterUnlessPayEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// forcefieldEffect activates a Forcefield shield on the controller for this turn.
type forcefieldEffect struct{}

// ForcefieldEffect creates an effect that reduces all unblocked combat damage to the controller
// to 1 for this turn (Forcefield).
func ForcefieldEffect() Effect {
	return &forcefieldEffect{}
}

func (e *forcefieldEffect) Text() string {
	return "prevent all but 1 combat damage from each unblocked creature this turn"
}
func (e *forcefieldEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit}
}

// --- exec functions ---

func (e *counterSpellEffect) Apply(ctx *EffectContext) error {
	if e.selector != nil {
		for _, id := range e.selector.Select(ctx) {
			ctx.Game.CounterSpellOnStack(id)
		}
		return nil
	}
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target spell to counter")
	}
	ctx.Game.CounterSpellOnStack(ctx.legacyTargets()[0])
	return nil
}

func (e *counterSpellIfColorEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	// Find the spell on the stack
	obj := ctx.Game.FindStackObject(ctx.legacyTargets()[0])
	if obj == nil || obj.Card == nil {
		return nil
	}
	// Check if the spell has the required color
	if slices.Contains(obj.Card.Colors(), e.color) {
		ctx.Game.CounterSpellOnStack(ctx.legacyTargets()[0])
		return nil
	}
	// Color doesn't match, spell is NOT countered
	return nil
}

func (*counterSpellIfXMeetsOrExceedsCMCEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	obj := ctx.Game.FindStackObject(ctx.legacyTargets()[0])
	if obj == nil || obj.Card == nil {
		return nil
	}
	cmc := obj.Card.ManaCost().CMC()
	if ctx.XValue >= cmc {
		ctx.Game.CounterSpellOnStack(ctx.legacyTargets()[0])
	}
	return nil
}

func (*powerSinkEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	obj := ctx.Game.FindStackObject(ctx.legacyTargets()[0])
	if obj == nil {
		return nil
	}
	// Check if the spell's controller can pay X mana
	spellController := ctx.Game.GetPlayer(obj.Controller)
	if spellController == nil {
		return nil
	}
	// Paying goes through the regular payment path so the controller may tap
	// untapped mana sources, not only spend mana already floating in the pool.
	if ctx.Game.TryPayMana(obj.Controller, fmt.Sprintf("{%d}", ctx.XValue)) {
		return nil
	}
	for _, land := range ctx.Game.FilterBattlefield(And(ControlledBy(obj.Controller), IsLand)) {
		for _, a := range land.RuntimeAbilities {
			if UnwrapAbility(a).Type() == AbilityMana {
				ctx.Game.TapPermanent(land)
				break
			}
		}
	}
	spellController.ManaPool().Clear()
	ctx.Game.CounterSpellOnStack(ctx.legacyTargets()[0])
	return nil
}

func (e *addManaEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	p.ManaPool().Add(e.color, e.amount)
	return nil
}

func (e *addAnyManaEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	color := p.ChooseManaColor("add mana")
	p.ManaPool().Add(color, e.amount)
	return nil
}

func (e *createTokenEffect) Apply(ctx *EffectContext) error {
	ctx.Game.putTokensOnBattlefield(e.count, func() *Card {
		token := NewToken(e.name, e.power, e.toughness, e.types, e.subTypes, e.colors, e.keywords...)
		for _, a := range e.abilities {
			token.AddAbility(a)
		}
		return token
	}, ctx.Controller)
	return nil
}

func (e *cloneTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 || ctx.Game.GetResolvingCard() == nil {
		return nil
	}
	target := ctx.Game.FindPermanent(ctx.legacyTargets()[0])
	if target == nil {
		return nil
	}
	ctx.Game.GetResolvingCard().ApplyCopiableValues(target.CopiableValues())
	for _, t := range e.additionalTypes {
		ctx.Game.GetResolvingCard().AddType(t)
	}
	return nil
}

func (*copySpellOnStackEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	ctx.Game.CopyStackObjectDirect(ctx.Game.FindStackObject(ctx.legacyTargets()[0]), ctx.Controller, false)
	return nil
}

func (*attachToTargetEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return fmt.Errorf("no target for attach")
	}
	ctx.Game.Attach(ctx.SourceID, ctx.legacyTargets()[0])
	return nil
}

func (*extraTurnEffect) Apply(ctx *EffectContext) error {
	ctx.Game.GrantExtraTurn(ctx.Controller)
	return nil
}

func (e *changeColorEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	ctx.Game.ChangeObjectColor(ctx.legacyTargets()[0], e.color)
	return nil
}

func (e *counterUnlessPayEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	obj := ctx.Game.FindStackObject(ctx.legacyTargets()[0])
	if obj == nil {
		return nil
	}
	spellController := ctx.Game.GetPlayer(obj.Controller)
	if spellController == nil {
		return nil
	}
	if ctx.Game.TryPayMana(obj.Controller, e.cost) {
		return nil // paid, spell resolves
	}
	ctx.Game.CounterSpellOnStack(ctx.legacyTargets()[0])
	return nil
}

func (*forcefieldEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	ctx.Game.AddForcefieldShield(ctx.Controller, ctx.legacyTargets()[0])
	return nil
}
