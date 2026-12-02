package oracle

import (
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type scriptPlayer struct {
	*mage.BasePlayer
	run *runner
}

func (p *scriptPlayer) next(kind string) *Decision {
	return p.run.choose(p.Name(), kind)
}

func (p *scriptPlayer) DeclareAttackers(g *mage.Game) []uuid.UUID {
	r := p.run
	if !r.matches(r.peek(), p.Name(), "attack") {
		available := slices.ContainsFunc(g.AllBattlefield(), func(perm *mage.Permanent) bool {
			return perm.ControllerID() == p.PlayerID() && perm.CanDeclareAsAttacker(g)
		})
		if !available {
			return nil
		}
	}
	d := p.next("attack")
	if d == nil {
		return nil
	}
	attackers := r.ids(d.Cards)
	for _, id := range attackers {
		perm := g.FindPermanent(id)
		if perm == nil || perm.ControllerID() != p.PlayerID() || !perm.CanDeclareAsAttacker(g) {
			r.stop(Rejected, "%s: %q cannot attack", d, r.labels[id])
			return nil
		}
	}
	return attackers
}

func (p *scriptPlayer) DeclareBlockers(g *mage.Game) []mage.BlockAssignment {
	r := p.run
	if !r.matches(r.peek(), p.Name(), "block") {
		available := slices.ContainsFunc(g.AllBattlefield(), func(perm *mage.Permanent) bool {
			return perm.ControllerID() == p.PlayerID() && perm.CanDeclareAsBlocker(g)
		})
		if !available {
			return nil
		}
	}
	d := p.next("block")
	if d == nil {
		return nil
	}
	blockers := make([]mage.BlockAssignment, 0, len(d.Blocks))
	for _, pair := range d.Blocks {
		blocker, attacker := r.objects[pair.Blocker], r.objects[pair.Attacker]
		perm := g.FindPermanent(blocker)
		if perm == nil || perm.ControllerID() != p.PlayerID() || !perm.CanDeclareAsBlocker(g) || !g.IsAttackingInCombat(attacker) {
			r.stop(Rejected, "%s: invalid block %s on %s", d, pair.Blocker, pair.Attacker)
			return nil
		}
		blockers = append(blockers, mage.BlockAssignment{BlockerID: blocker, AttackerID: attacker})
	}
	return blockers
}

func (p *scriptPlayer) ChooseTargets(allowed []uuid.UUID, minimum, maximum int, _ *mage.Game) []uuid.UUID {
	d := p.next("select")
	if d == nil {
		return nil
	}
	ids := p.run.ids(d.Cards)
	if len(ids) < minimum || len(ids) > maximum || !validSelection(ids, allowed) {
		p.run.stop(Rejected, "%s: invalid targets %v", d, d.Cards)
		return nil
	}
	return ids
}

func (p *scriptPlayer) ChooseMayAbility(_ string) bool {
	d := p.next("may")
	if d == nil {
		return false
	}
	if d.Yes == nil {
		p.run.stop(Rejected, "%s needs a yes value", d)
		return false
	}
	return *d.Yes
}

func (p *scriptPlayer) ChooseMode(modes []string, _ string) int {
	r := p.run
	var d *Decision
	if r.pending != nil && r.pending.Kind == "activate" && r.pending.Player == p.Name() && !r.modeUsed {
		r.modeUsed = true
		d = r.pending
	} else {
		d = p.next("mode")
	}
	if d == nil {
		return 0
	}
	if d.Mode == nil || *d.Mode < 0 || *d.Mode >= len(modes) {
		r.stop(Rejected, "%s needs a legal mode", d)
		return 0
	}
	return *d.Mode
}

func (p *scriptPlayer) ChoosePermanent(candidates []*mage.Permanent, _ string, _ mage.GameReader) *mage.Permanent {
	d := p.next("select")
	if d == nil || len(d.Cards) == 0 {
		return nil
	}
	if len(d.Cards) == 1 {
		id := p.run.objects[d.Cards[0]]
		for _, candidate := range candidates {
			if candidate.ID() == id {
				return candidate
			}
		}
	}
	p.run.stop(Rejected, "%s: invalid permanent selection %v", d, d.Cards)
	return nil
}

func (p *scriptPlayer) ChooseCardsFromHand(amount int, _ string, _ mage.GameReader) []*mage.Card {
	return p.selectCards(p.Hand(), min(amount, len(p.Hand())), amount)
}

func (p *scriptPlayer) ChooseCardFromHand(allowed []*mage.Card, _ string, _ mage.GameReader) *mage.Card {
	return p.oneCard(allowed)
}

func (p *scriptPlayer) ChooseCardFromGraveyard(allowed []*mage.Card, _ string, _ mage.GameReader) *mage.Card {
	return p.oneCard(allowed)
}

func (p *scriptPlayer) ChooseCardFromLibrary(allowed []*mage.Card, _ string, _ mage.GameReader) *mage.Card {
	return p.oneCard(allowed)
}

func (p *scriptPlayer) ChooseCardsFromLibrary(allowed []*mage.Card, maximum int, _ string, _ mage.GameReader) []*mage.Card {
	return p.selectCards(allowed, 0, maximum)
}

func (p *scriptPlayer) oneCard(allowed []*mage.Card) *mage.Card {
	cards := p.selectCards(allowed, 0, 1)
	if len(cards) > 0 {
		return cards[0]
	}
	return nil
}

func (p *scriptPlayer) selectCards(allowed []*mage.Card, minimum, maximum int) []*mage.Card {
	d := p.next("select")
	if d == nil {
		return nil
	}
	return p.cards(d.Cards, allowed, minimum, maximum)
}

func (p *scriptPlayer) cards(labels []string, allowed []*mage.Card, minimum, maximum int) []*mage.Card {
	byID := make(map[uuid.UUID]*mage.Card, len(allowed))
	for _, card := range allowed {
		byID[card.ID()] = card
	}
	cards := make([]*mage.Card, 0, len(labels))
	for _, label := range labels {
		id := p.run.objects[label]
		card := byID[id]
		if card == nil {
			p.run.stop(Rejected, "%s selected invalid or repeated card %q", p.Name(), label)
			return nil
		}
		cards = append(cards, card)
		delete(byID, id)
	}
	if len(cards) < minimum || len(cards) > maximum {
		p.run.stop(Rejected, "%s selected %d cards, expected %d to %d", p.Name(), len(cards), minimum, maximum)
		return nil
	}
	return cards
}

func (p *scriptPlayer) ShuffleLibrary() {
	d := p.next("shuffle")
	if d == nil {
		return
	}
	library := p.Library()
	if cards := p.cards(d.Cards, library, len(library), len(library)); cards != nil {
		p.SetLibrary(cards)
	}
}

func (p *scriptPlayer) ChooseManaColor(_ string) core.Color {
	d := p.next("color")
	if d != nil {
		if color, err := core.ColorString(d.Text); err == nil && color != core.AnyColor {
			return color
		}
		p.run.stop(Rejected, "%s: invalid color %q", d, d.Text)
	}
	return core.Colorless
}

func (p *scriptPlayer) ChooseNumber(minimum, maximum int, _ string) int {
	d := p.next("number")
	if d != nil {
		if d.Number != nil && *d.Number >= minimum && *d.Number <= maximum {
			return *d.Number
		}
		p.run.stop(Rejected, "%s needs a number in [%d, %d]", d, minimum, maximum)
	}
	return minimum
}

func (p *scriptPlayer) ChooseString(options []string, _ string) string {
	d := p.next("text")
	if d != nil && slices.Contains(options, d.Text) {
		return d.Text
	}
	if d != nil {
		p.run.stop(Rejected, "%s: invalid choice %q", d, d.Text)
	}
	return ""
}

func (p *scriptPlayer) ChooseDamageDistribution(_ []uuid.UUID, _ int, _ string, _ *mage.Game) map[uuid.UUID]int {
	p.run.stop(Unsupported, "%s requires an explicit damage distribution", p.Name())
	return nil
}

func (p *scriptPlayer) ChooseScryPlacement(top []*mage.Card, _ string, _ mage.GameReader) (bottom, kept []uuid.UUID) {
	return p.reorder(top, "scry")
}

func (p *scriptPlayer) ChooseSurveilPlacement(top []*mage.Card, _ string, _ mage.GameReader) (discard, kept []uuid.UUID) {
	return p.reorder(top, "surveil")
}

func (p *scriptPlayer) reorder(top []*mage.Card, kind string) (removed, kept []uuid.UUID) {
	d := p.next(kind)
	if d == nil {
		return nil, nil
	}
	bottom, keep := p.run.ids(d.Bottom), p.run.ids(d.Cards)
	allowed := make([]uuid.UUID, 0, len(top))
	for _, card := range top {
		allowed = append(allowed, card.ID())
	}
	order := append(slices.Clone(bottom), keep...)
	if len(order) != len(allowed) || !validSelection(order, allowed) {
		p.run.stop(Rejected, "%s must order exactly the offered cards", d)
		return nil, nil
	}
	return bottom, keep
}

func validSelection(ids, allowed []uuid.UUID) bool {
	used := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if used[id] || !slices.Contains(allowed, id) {
			return false
		}
		used[id] = true
	}
	return true
}
