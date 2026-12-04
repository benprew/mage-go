package mage

import (
	"fmt"
	"uuid"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

// --- Add counters ---

// addCountersEffect is a composable effect that adds counters to a permanent.
// Defaults to targeting targets[0]; use .Targeting() to override.
type addCountersEffect struct {
	ct       CounterType
	amount   ValueSource
	selector ObjectSelector
	maxTotal int // 0 = no cap
}

// AddCounters creates an effect that adds counters to a permanent.
// Defaults to targeting targets[0]. Use .Targeting() to override.
func AddCounters(ct CounterType, amount ValueSource) *addCountersEffect {
	return &addCountersEffect{ct: ct, amount: amount, selector: ToTarget()}
}

// AddCountersTo creates an effect that adds counters to the selected object(s).
func AddCountersTo(target ObjectSelector, ct CounterType, amount ValueSource) *addCountersEffect {
	return &addCountersEffect{ct: ct, amount: amount, selector: target}
}

func (e *addCountersEffect) Targeting(sel ObjectSelector) *addCountersEffect {
	e.selector = sel
	return e
}

// Max caps the total counters of this type on the permanent.
func (e *addCountersEffect) Max(n int) *addCountersEffect {
	e.maxTotal = n
	return e
}

// Effect interface
func (e *addCountersEffect) Text() string {
	if _, ok := e.amount.(xValue); ok {
		if e.maxTotal > 0 {
			return fmt.Sprintf("put up to X %s counters on it (max %d total)", e.ct, e.maxTotal)
		}
		return fmt.Sprintf("put X %s counters on it", e.ct)
	}
	n := e.amount.Text()
	switch {
	case isSourceSelector(e.selector):
		return fmt.Sprintf("put %s %s counter(s) on it", n, e.ct)
	case isMassSelector(e.selector):
		return fmt.Sprintf("put %s %s counter(s) on each matching permanent", n, e.ct)
	case isAttachedSelector(e.selector):
		return "add counter to enchanted permanent"
	default:
		return fmt.Sprintf("put %s %s counter(s) on target", n, e.ct)
	}
}

func (e *addCountersEffect) Properties() EffectProperties {
	if e.maxTotal > 0 {
		return EffectProperties{Outcome: OutcomeBenefit}
	}
	return EffectProperties{}
}

func (e *addCountersEffect) Apply(ctx *EffectContext) error {
	for _, perm := range resolvePermanents(ctx, e.selector) {
		perm = ctx.Game.MutablePermanent(perm.ID())
		if perm == nil {
			continue
		}
		amount := e.amount.Resolve(ctx)
		if e.maxTotal > 0 {
			current := int(perm.Counters[e.ct])
			room := max(e.maxTotal-current, 0)
			amount = min(amount, room)
		}
		if amount > 0 {
			ctx.Game.AddCountersWithReplacement(perm, e.ct, amount, ctx.SourceID, false)
		}
	}
	return nil
}

// --- Remove counters ---

// removeCountersEffect is a composable effect that removes counters from a
// permanent. Defaults to targeting the source; use .Targeting() to override.
type removeCountersEffect struct {
	ct       CounterType
	amount   ValueSource
	selector ObjectSelector
}

// RemoveCounters creates an effect that removes counters from a permanent.
// Defaults to targeting the source. Use .Targeting() to override.
func RemoveCounters(ct CounterType, amount int) *removeCountersEffect {
	return &removeCountersEffect{ct: ct, amount: Fixed(amount), selector: ToSource()}
}

// RemoveCountersFrom creates an effect that removes counters from the selected object(s).
func RemoveCountersFrom(target ObjectSelector, ct CounterType, amount ValueSource) *removeCountersEffect {
	return &removeCountersEffect{ct: ct, amount: amount, selector: target}
}

func (e *removeCountersEffect) Targeting(sel ObjectSelector) *removeCountersEffect {
	e.selector = sel
	return e
}

// Effect interface
func (e *removeCountersEffect) Text() string {
	if isSourceSelector(e.selector) {
		return fmt.Sprintf("remove %s %s counter(s) from it", e.amount.Text(), e.ct)
	}
	return fmt.Sprintf("remove %s %s counter(s) from target", e.amount.Text(), e.ct)
}
func (e *removeCountersEffect) Properties() EffectProperties { return EffectProperties{} }

func (e *removeCountersEffect) Apply(ctx *EffectContext) error {
	for _, p := range resolvePermanents(ctx, e.selector) {
		p = ctx.Game.MutablePermanent(p.ID())
		if p == nil {
			continue
		}
		p.RemoveCounter(e.ct, min(max(e.amount.Resolve(ctx), 0), int(p.Counters[e.ct])))
	}
	return nil
}

// MoveCountersFromSourceToTarget creates an effect that prompts the
// controller to move up to N counters of the given type from the source
// permanent to the resolving target permanent. N is capped at the
// number of counters currently on the source. Used by Scrounging
// Bandar / Power Conduit / Crystalline Crawler-shape upkeep triggers
// ("you may move any number of +1/+1 counters from this creature onto
// another target creature"). The choice is delegated to
// Player.ChooseNumber(0, available, reason) so AI/TUI can override.
func MoveCountersFromSourceToTarget(ct CounterType) Effect {
	return FuncEffect(
		"move any number of counters from source to target",
		EffectProperties{Outcome: OutcomeBenefit},
		func(g *Game, sourceID, controllerID uuid.UUID, targets []uuid.UUID) error {
			if len(targets) == 0 {
				return nil
			}
			source := g.FindPermanent(sourceID)
			target := g.FindPermanent(targets[0])
			if source == nil || target == nil {
				return nil
			}
			available := int(source.Counters[ct])
			if available <= 0 {
				return nil
			}
			player := g.GetPlayer(controllerID)
			if player == nil {
				return nil
			}
			n := player.ChooseNumber(0, available, fmt.Sprintf("Move how many %s counters?", ct))
			if n <= 0 {
				return nil
			}
			if n > available {
				n = available
			}
			source = g.MutablePermanent(sourceID)
			target = g.MutablePermanent(targets[0])
			if source == nil || target == nil {
				return nil
			}
			source.RemoveCounter(ct, n)
			g.AddCountersWithReplacement(target, ct, n, sourceID, false)
			g.ApplyContinuousEffects()
			return nil
		},
	)
}

// --- Snapshot source counter (pipeline) ---

// SnapshotSourceCounterData reads a counter value from the source permanent.
type SnapshotSourceCounterData struct {
	CounterType CounterType
	StoreAs     string
}

// SnapshotSourceCounter reads a counter count from the source permanent.
func SnapshotSourceCounter(ct CounterType, storeAs string) Effect {
	return &SnapshotSourceCounterData{CounterType: ct, StoreAs: storeAs}
}

func (e *SnapshotSourceCounterData) Text() string                 { return "" }
func (e *SnapshotSourceCounterData) Properties() EffectProperties { return EffectProperties{} }

func (e *SnapshotSourceCounterData) Apply(ctx *EffectContext) error {
	perm := ctx.Game.FindPermanent(ctx.SourceID)
	if perm == nil {
		ctx.SetInt(e.StoreAs, 0)
		return nil
	}
	ctx.SetInt(e.StoreAs, int(perm.Counters[e.CounterType]))
	return nil
}

// --- Source has counter condition ---

// SourceHasCounterCond checks if the source permanent has at least MinCount of a counter type.
type SourceHasCounterCond struct {
	CounterType CounterType
	MinCount    int
}

func (c SourceHasCounterCond) CheckTriggerCond(_ *GameEvent, g GameReader, sourceID, _ uuid.UUID) bool {
	perm := g.FindPermanent(sourceID)
	if perm == nil {
		return false
	}
	return int(perm.Counters[c.CounterType]) >= c.MinCount
}
