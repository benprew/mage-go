package mage

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// counterSpellEffect counters selected spells on the stack that satisfy an optional predicate.
type counterSpellEffect struct {
	selector ObjectSelector
	match    func(*StackObject, *EffectContext) bool
	text     string
}

// CounterSpell creates an effect that counters a target spell on the stack.
func CounterSpell() Effect {
	return CounterSelectedSpell(legacyFirstReference{})
}

// CounterSelectedSpell counters the selected spell on the stack.
func CounterSelectedSpell(selector ObjectSelector) Effect {
	if selector == nil {
		selector = legacyFirstReference{}
	}
	return &counterSpellEffect{selector: selector}
}

func (e *counterSpellEffect) Text() string {
	if e.text != "" {
		return e.text
	}
	if isEventSpellSelector(e.selector) {
		return "counter that spell"
	}
	return "counter target spell"
}
func (e *counterSpellEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeDetriment}
}

// CounterSpellIfColor creates an effect that counters a target spell only if it matches the given color.
func CounterSpellIfColor(c Color) Effect {
	return &counterSpellEffect{
		selector: legacyFirstReference{},
		text:     fmt.Sprintf("Counter target %s spell", c),
		match: func(obj *StackObject, ctx *EffectContext) bool {
			return obj.Card != nil && slices.Contains(ctx.Game.EffectiveColors(obj.SourceID), c)
		},
	}
}

// CounterSpellIfXMeetsCMC counters a target spell if X is at least its mana value.
func CounterSpellIfXMeetsCMC() Effect {
	return &counterSpellEffect{
		selector: legacyFirstReference{},
		text:     "Counter target spell if X >= its mana value",
		match: func(obj *StackObject, ctx *EffectContext) bool {
			return obj.Card != nil && ctx.XValue >= obj.ManaValue()
		},
	}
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

// addManaChoiceEffect lets the controller choose one mana production bundle.
type addManaChoiceEffect struct {
	options [][]ManaProduction
}

// AddManaChoice creates an effect that adds one player-chosen mana bundle to the controller's pool.
func AddManaChoice(options ...[]ManaProduction) Effect {
	cloned := make([][]ManaProduction, len(options))
	for i, option := range options {
		cloned[i] = append([]ManaProduction(nil), option...)
	}
	return &addManaChoiceEffect{options: cloned}
}

func manaColorSymbol(c Color) string {
	switch c {
	case White:
		return "{W}"
	case Blue:
		return "{U}"
	case Black:
		return "{B}"
	case Red:
		return "{R}"
	case Green:
		return "{G}"
	default:
		return "{C}"
	}
}

func (e *addManaChoiceEffect) optionLabels() []string {
	labels := make([]string, len(e.options))
	for i, option := range e.options {
		var b strings.Builder
		for _, prod := range option {
			sym := manaColorSymbol(prod.Color)
			for range max(prod.Amount, 0) {
				b.WriteString(sym)
			}
		}
		labels[i] = b.String()
	}
	return labels
}

func (e *addManaChoiceEffect) Text() string {
	return "add " + strings.Join(e.optionLabels(), " or ")
}
func (e *addManaChoiceEffect) Properties() EffectProperties { return EffectProperties{} }

type addChosenColorManaEffect struct{}

// AddChosenColorMana adds one mana of the source permanent's ChosenColor.
func AddChosenColorMana() Effect { return &addChosenColorManaEffect{} }

func (*addChosenColorManaEffect) Text() string                 { return "add one mana of the chosen color" }
func (*addChosenColorManaEffect) Properties() EffectProperties { return EffectProperties{} }
func (*addChosenColorManaEffect) Apply(ctx *EffectContext) error {
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	for _, prod := range ChosenColorManaProductions(ctx.Game, ctx.SourceID) {
		p.ManaPool().Add(prod.Color, prod.Amount)
	}
	return nil
}

type tokenEntryMode int

const (
	tokenEntryNormal tokenEntryMode = iota
	tokenEntryAttacking
	tokenEntryBlocking
)

// createTokenEffect creates one or more tokens on the battlefield.
type createTokenEffect struct {
	name        string
	power       int
	toughness   int
	types       []CardType
	subTypes    []string
	keywords    []Keyword
	colors      []Color
	abilities   []Ability
	count       int
	countSource ValueSource
	entryMode   tokenEntryMode
	predefined  bool
}

// CreateToken creates an effect that puts a token creature onto the battlefield.
func CreateToken(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return CreateColoredTokens(1, name, power, toughness, nil, types, subTypes, keywords...)
}

// CreateTokens creates an effect that puts N token creatures onto the battlefield.
func CreateTokens(count int, name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return CreateColoredTokens(max(1, count), name, power, toughness, nil, types, subTypes, keywords...)
}

// TokenWithAbilities decorates a token-creation effect with extra abilities on each token.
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

// CreateColoredTokensCount creates a dynamic number of tokens with the supplied characteristics.
func CreateColoredTokensCount(count ValueSource, name string, power, toughness int, colors []Color, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenEffect{
		name:        name,
		power:       power,
		toughness:   toughness,
		types:       slices.Clone(types),
		subTypes:    slices.Clone(subTypes),
		keywords:    slices.Clone(keywords),
		colors:      slices.Clone(colors),
		countSource: count,
	}
}

// CreateTokenAttacking creates a token creature that enters attacking the defending player.
func CreateTokenAttacking(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenEffect{
		name:      name,
		power:     power,
		toughness: toughness,
		types:     slices.Clone(types),
		subTypes:  slices.Clone(subTypes),
		keywords:  slices.Clone(keywords),
		count:     1,
		entryMode: tokenEntryAttacking,
	}
}

// CreateTokenBlocking creates a token creature that enters blocking a target attacking creature.
func CreateTokenBlocking(name string, power, toughness int, types []CardType, subTypes []string, keywords ...Keyword) Effect {
	return &createTokenEffect{
		name:      name,
		power:     power,
		toughness: toughness,
		types:     slices.Clone(types),
		subTypes:  slices.Clone(subTypes),
		keywords:  slices.Clone(keywords),
		count:     1,
		entryMode: tokenEntryBlocking,
	}
}

func (e *createTokenEffect) Text() string {
	if e.predefined {
		if e.count <= 1 {
			return fmt.Sprintf("create a %s token", e.name)
		}
		return fmt.Sprintf("create %d %s tokens", e.count, e.name)
	}
	if e.entryMode == tokenEntryAttacking {
		return fmt.Sprintf("create a %d/%d %s token attacking defending player", e.power, e.toughness, e.name)
	}
	if e.entryMode == tokenEntryBlocking {
		return fmt.Sprintf("create a %d/%d %s token blocking target attacker", e.power, e.toughness, e.name)
	}
	name := strings.TrimSuffix(e.name, " Token")
	if e.count == 1 {
		return fmt.Sprintf("create a %d/%d %s token", e.power, e.toughness, name)
	}
	return fmt.Sprintf("create %d %d/%d %s tokens", e.count, e.power, e.toughness, name)
}

func (e *createTokenEffect) Properties() EffectProperties {
	return EffectProperties{Outcome: OutcomeBenefit, TokenPower: e.power, TokenToughness: e.toughness}
}

func (e *createTokenEffect) buildToken() *Card {
	token := NewToken(e.name, e.power, e.toughness, e.types, e.subTypes, e.colors, e.keywords...)
	for _, a := range e.abilities {
		token.AddAbility(a)
	}
	return token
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

// extraTurnEffect gives a player an extra turn.
type extraTurnEffect struct {
	player PlayerSelector
}

// ExtraTurn creates an effect that gives the controller an extra turn (e.g. Time Walk).
func ExtraTurn() Effect {
	return &extraTurnEffect{}
}

// ExtraTurnForPlayer creates an effect that gives the selected player an extra turn.
func ExtraTurnForPlayer(player PlayerSelector) Effect {
	return &extraTurnEffect{player: player}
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

// CounterUnlessPay creates an effect that counters a target spell unless its
// controller pays the specified mana cost.
func CounterUnlessPay(cost string) Effect {
	text := fmt.Sprintf("Counter target spell unless its controller pays %s", cost)
	return newIfPlayerPays(SpellController(legacyFirstReference{}), ManaCostOf(cost), text, "", nil, CounterSpell())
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
	for _, id := range e.selector.Select(ctx) {
		if e.match != nil {
			obj := ctx.Game.findStackSpell(id)
			if obj == nil || !e.match(obj, ctx) {
				continue
			}
		}
		ctx.Game.CounterSpellOnStack(id)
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

func (e *addManaChoiceEffect) Apply(ctx *EffectContext) error {
	if len(e.options) == 0 {
		return nil
	}
	p := ctx.Game.GetPlayer(ctx.Controller)
	if p == nil {
		return ErrPlayerNotFound
	}
	choice := p.ChooseMode(e.optionLabels(), "choose mana to add")
	if choice < 0 || choice >= len(e.options) {
		choice = 0
	}
	for _, prod := range e.options[choice] {
		p.ManaPool().Add(prod.Color, prod.Amount)
	}
	return nil
}

func (e *createTokenEffect) Apply(ctx *EffectContext) error {
	switch e.entryMode {
	case tokenEntryAttacking:
		token := e.buildToken()
		token.SetOwner(ctx.Controller)
		var defenderID uuid.UUID
		for _, p := range ctx.Game.AllPlayers() {
			if p.PlayerID() != ctx.Controller {
				defenderID = p.PlayerID()
				break
			}
		}
		ctx.Game.PutTokenOnBattlefieldAttacking(token, ctx.Controller, defenderID)
	case tokenEntryBlocking:
		token := e.buildToken()
		token.SetOwner(ctx.Controller)
		var attackerID uuid.UUID
		if len(ctx.legacyTargets()) > 0 {
			attackerID = ctx.legacyTargets()[0]
		}
		ctx.Game.PutTokenOnBattlefieldBlocking(token, ctx.Controller, attackerID)
	default:
		count := max(1, e.count)
		if e.countSource != nil {
			count = e.countSource.Resolve(ctx)
			if count <= 0 {
				return nil
			}
		}
		ctx.Game.putTokensOnBattlefield(count, e.buildToken, ctx.Controller)
	}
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

func (e *extraTurnEffect) Apply(ctx *EffectContext) error {
	if e.player == nil {
		ctx.Game.GrantExtraTurn(ctx.Controller)
		return nil
	}
	for _, pid := range e.player.Select(ctx) {
		ctx.Game.GrantExtraTurn(pid)
	}
	return nil
}

func (e *changeColorEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	ctx.Game.ChangeObjectColor(ctx.legacyTargets()[0], e.color)
	return nil
}

func (*forcefieldEffect) Apply(ctx *EffectContext) error {
	if len(ctx.legacyTargets()) == 0 {
		return nil
	}
	ctx.Game.AddForcefieldShield(ctx.Controller, ctx.legacyTargets()[0])
	return nil
}
