package mage

import (
	"fmt"
)

// ifPlayerPaysEffect is the resolution-time two-branch form of "a player may
// pay a cost" (CR 118.3). Declining, being unable to pay, or a failed payment
// selects the unpaid branch.
type ifPlayerPaysEffect struct {
	payer     PlayerSelector
	cost      Cost
	text      string
	prompt    string
	ifPaid    Effect
	ifNotPaid Effect
}

// IfPlayerPays asks exactly one selected player to pay cost, then resolves the
// corresponding branch in the same EffectContext. An empty prompt uses the
// effect of the unpaid branch to describe the choice.
func IfPlayerPays(payer PlayerSelector, cost Cost, prompt string, ifPaid, ifNotPaid Effect) Effect {
	return newIfPlayerPays(payer, cost, prompt, prompt, ifPaid, ifNotPaid)
}

func newIfPlayerPays(payer PlayerSelector, cost Cost, text, prompt string, ifPaid, ifNotPaid Effect) Effect {
	return &ifPlayerPaysEffect{
		payer:     payer,
		cost:      cost,
		text:      text,
		prompt:    prompt,
		ifPaid:    ifPaid,
		ifNotPaid: ifNotPaid,
	}
}

// EffectIfPaid creates an effect that prompts the controller to pay the given
// cost. If they accept and payment succeeds, effect resolves.
func EffectIfPaid(cost Cost, effect Effect) Effect {
	prompt := fmt.Sprintf("%s if you %s", effect.Text(), paymentActionText(cost))
	return newIfPlayerPays(SelectController(), cost, prompt, prompt, effect, nil)
}

func paymentActionText(cost Cost) string {
	payment := cost.Text()
	if _, ok := cost.(*ManaCostPayment); ok {
		return "pay " + payment
	}
	return payment
}

func (e *ifPlayerPaysEffect) Text() string { return e.text }

func (e *ifPlayerPaysEffect) Properties() EffectProperties {
	var props EffectProperties
	if e.ifPaid != nil {
		mergeEffectProperties(&props, e.ifPaid.Properties())
	}
	if e.ifNotPaid != nil {
		mergeEffectProperties(&props, e.ifNotPaid.Properties())
	}
	return props
}

func (e *ifPlayerPaysEffect) paymentPrompt(ctx *EffectContext) string {
	if e.prompt != "" || e.ifNotPaid == nil {
		return e.prompt
	}
	payment := paymentActionText(e.cost)
	if e.ifNotPaid.Properties().SacrificesSource {
		if source := ctx.Game.ResolvingSourcePermanent(ctx.SourceID); source != nil && source.ControllerID() == ctx.Controller {
			return payment + " to keep " + source.Name()
		}
	}
	return payment + " or " + e.ifNotPaid.Text()
}

func (e *ifPlayerPaysEffect) tryPay(ctx *EffectContext, player Player) bool {
	g, pid := ctx.Game, player.PlayerID()
	if mana, ok := e.cost.(*ManaCostPayment); ok {
		return g.CanAfford(pid, mana.MC, nil) && player.ChooseMayAbility(e.paymentPrompt(ctx)) && g.tryPayManaCost(pid, mana.MC)
	}
	return e.cost.CanPay(ctx.SourceID, pid, g) && player.ChooseMayAbility(e.paymentPrompt(ctx)) && e.cost.Pay(ctx.SourceID, pid, g) == nil
}

func (e *ifPlayerPaysEffect) Apply(ctx *EffectContext) error {
	g := ctx.Game
	payerIDs := e.payer.Select(ctx)
	if len(payerIDs) != 1 {
		return fmt.Errorf("expected exactly one payer, got %d", len(payerIDs))
	}
	pid := payerIDs[0]
	p := g.GetPlayer(pid)
	if p == nil {
		return ErrPlayerNotFound
	}
	if e.tryPay(ctx, p) {
		if e.ifPaid == nil {
			return nil
		}
		return e.ifPaid.Apply(ctx)
	}
	if e.ifNotPaid == nil {
		return nil
	}
	return e.ifNotPaid.Apply(ctx)
}
