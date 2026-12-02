package oracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type Capture struct {
	observation
	script    Script
	pending   int
	shuffling bool
}

func NewCapture(turns int) *Capture {
	script := Script{Version: Version, Turns: turns}
	return &Capture{script: script, observation: newObservation(script)}
}

func (c *Capture) Player(base *mage.BasePlayer, choices mage.Player) *RecordingPlayer {
	return &RecordingPlayer{BasePlayer: base, choices: choices, capture: c}
}

// Start records the setup after the players finish their mulligans.
func (c *Capture) Start(g *mage.Game) {
	c.game = g
	for _, player := range g.AllPlayers() {
		id := player.Name()
		c.bind(id, player.PlayerID())
		seat := PlayerSetup{ID: id, Life: player.Life()}
		for _, card := range player.Hand() {
			seat.Hand = append(seat.Hand, c.setupCard(id, card))
		}
		for _, card := range player.Library() {
			seat.Library = append(seat.Library, c.setupCard(id, card))
		}
		c.script.Players = append(c.script.Players, seat)
	}
	for _, perm := range g.AllBattlefield() {
		if perm.ControllerID() != perm.Card.Owner() {
			c.stop(Unsupported, "initial control changes cannot be recorded")
			return
		}
		for i := range c.script.Players {
			seat := &c.script.Players[i]
			if c.objects[seat.ID] == perm.ControllerID() {
				seat.Battlefield = append(seat.Battlefield, c.setupCard(seat.ID, perm.Card))
			}
		}
	}

	g.SetAfterManaPayment(c.mana)
	g.SetOnRandom(func() {
		if !c.shuffling {
			c.stop(Unsupported, "T%d %s used randomness outside a library shuffle", g.CurrentTurn(), stepName(g.GetStep()))
		}
	})
	g.SetOnPriorityActionError(func(err error) {
		c.stop(Rejected, "T%d %s rejected an action: %v", g.CurrentTurn(), stepName(g.GetStep()), err)
	})
}

func (c *Capture) setupCard(seat string, card *mage.Card) SetupCard {
	id := fmt.Sprintf("%s-card-%d", seat, len(c.labels)+1)
	c.bind(id, card.ID())
	return SetupCard{ID: id, Name: card.Name()}
}

// Priority records the action given to the rules engine.
func (c *Capture) Priority(index int, action mage.PriorityAction) mage.PriorityAction {
	if c.trace.Status != Complete {
		return mage.PriorityAction{Type: mage.PriorityAbort}
	}
	p := c.game.PlayerAt(index).Name()
	c.record(len(c.script.Decisions), c.script.Turns, p, "")
	if c.trace.Status != Complete {
		return mage.PriorityAction{Type: mage.PriorityAbort}
	}
	d := Decision{Kind: "pass"}
	switch action.Type {
	case mage.PriorityPass:
	case mage.PriorityPlayLand:
		d.Kind, d.Source = "land", c.label(action.CardID)
	case mage.PriorityCastSpell:
		d.Kind, d.Source = "cast", c.label(action.CardID)
	case mage.PriorityActivateAbility:
		d.Kind, d.Source = "activate", c.label(action.PermanentID)
		index, ok := activationOrdinal(c.game.FindPermanent(action.PermanentID), action.AbilityIdx)
		if !ok {
			c.stop(Unsupported, "T%d %s used an unsupported activated ability", c.game.CurrentTurn(), stepName(c.game.GetStep()))
			return mage.PriorityAction{Type: mage.PriorityAbort}
		}
		d.Ability = index
	default:
		c.stop(Unsupported, "priority action %v cannot be recorded", action.Type)
		return mage.PriorityAction{Type: mage.PriorityAbort}
	}
	c.append(p, d)
	if d.Kind != "pass" {
		c.pending = len(c.script.Decisions)
	}
	return action
}

func activationOrdinal(perm *mage.Permanent, index int) (int, bool) {
	if perm == nil {
		return 0, false
	}
	ordinal := 0
	for i, ability := range perm.RuntimeAbilities {
		if mage.UnwrapAbility(ability).Type() != core.AbilityActivated {
			continue
		}
		if i == index {
			return ordinal, true
		}
		ordinal++
	}
	return 0, false
}

// AfterPriorityAction records the announcement that the engine accepted.
func (c *Capture) AfterPriorityAction() {
	if c.pending == 0 || c.trace.Status != Complete {
		return
	}
	index := c.pending - 1
	c.pending = 0
	d := &c.script.Decisions[index]
	if d.Kind == "land" {
		return
	}
	d.Stack = fmt.Sprintf("stack-%d", index+1)
	item := c.bindStack(d.Stack, c.objects[d.Source], d.Kind == "activate")
	if item == nil {
		c.stop(Unsupported, "%s produced no scriptable stack object", d)
		return
	}
	state := c.stack(item)
	d.Mode, d.Targets = state.Mode, state.Targets
	if state.X != 0 || item.Card != nil && item.Card.ManaCost().HasX {
		d.X = &state.X
	}
}

func (c *Capture) append(player string, d Decision) {
	if c.game == nil || c.trace.Status != Complete {
		return
	}
	d.Turn, d.Step, d.Player = c.game.CurrentTurn(), stepName(c.game.GetStep()), player
	c.script.Decisions = append(c.script.Decisions, d)
}

func (c *Capture) mana(payer uuid.UUID, taps []mage.ManaTap) {
	if c.trace.Status != Complete {
		return
	}
	payments := make([]Payment, 0, len(taps))
	for _, tap := range taps {
		if len(tap.Productions) != 1 || tap.Productions[0].Restriction != nil || len(tap.BonusColors) > 0 {
			c.stop(Unsupported, "variable, restricted, or bonus mana on %s cannot be recorded", c.label(tap.PermanentID))
			return
		}
		payments = append(payments, Payment{Source: c.label(tap.PermanentID), Color: tap.Productions[0].Color.String()})
	}
	player := c.label(payer)
	if c.pending > 0 && c.script.Decisions[c.pending-1].Player == player {
		cast := &c.script.Decisions[c.pending-1]
		if len(cast.Mana) == 0 {
			cast.Mana = payments
			return
		}
	}
	c.append(player, Decision{Kind: "mana", Mana: payments})
}

func (c *Capture) announcedBy(player string) bool {
	return c.pending > 0 && c.script.Decisions[c.pending-1].Player == player
}

func (c *Capture) Err() error {
	switch c.trace.Status {
	case Unsupported:
		return fmt.Errorf("%w: %s", ErrUnsupported, c.trace.Detail)
	case Complete:
		return nil
	default:
		return fmt.Errorf("capture %s: %s", c.trace.Status, c.trace.Detail)
	}
}

// ScriptJSON returns a script after it reproduces the recorded game.
func (c *Capture) ScriptJSON() ([]byte, error) {
	if err := c.Err(); err != nil {
		return nil, err
	}
	if c.pending > 0 {
		return nil, errors.New("the game stopped with an unfinished action")
	}
	if c.game == nil {
		return nil, errors.New("capture was not started")
	}
	checkpoints := c.trace.Checkpoints
	if len(checkpoints) == 0 || checkpoints[len(checkpoints)-1].Result == "" {
		c.recordFinal(len(c.script.Decisions), c.script.Turns)
	}
	if err := c.Err(); err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(c.script, "", "  ")
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')
	script, err := ParseScript(data)
	if err != nil {
		return nil, err
	}
	c.trace.Script = script.digest
	replay := Run(script)
	if err := Compare(script, replay, c.trace); err != nil {
		return nil, fmt.Errorf("capture self-check: %w", err)
	}
	return data, nil
}

type RecordingPlayer struct {
	*mage.BasePlayer
	choices mage.Player
	capture *Capture
}

func (p *RecordingPlayer) append(d Decision) {
	p.capture.append(p.Name(), d)
}

func (p *RecordingPlayer) DeclareAttackers(g *mage.Game) []uuid.UUID {
	picks := p.choices.DeclareAttackers(g)
	if len(picks) > 0 || slices.ContainsFunc(g.AllBattlefield(), func(perm *mage.Permanent) bool {
		return perm.ControllerID() == p.PlayerID() && perm.CanDeclareAsAttacker(g)
	}) {
		p.append(Decision{Kind: "attack", Cards: p.capture.objectLabels(picks)})
	}
	return picks
}

func (p *RecordingPlayer) DeclareBlockers(g *mage.Game) []mage.BlockAssignment {
	picks := p.choices.DeclareBlockers(g)
	if len(picks) > 0 || slices.ContainsFunc(g.AllBattlefield(), func(perm *mage.Permanent) bool {
		return perm.ControllerID() == p.PlayerID() && perm.CanDeclareAsBlocker(g)
	}) {
		blocks := make([]Block, 0, len(picks))
		for _, pick := range picks {
			blocks = append(blocks, Block{Blocker: p.capture.label(pick.BlockerID), Attacker: p.capture.label(pick.AttackerID)})
		}
		p.append(Decision{Kind: "block", Blocks: blocks})
	}
	return picks
}

func (p *RecordingPlayer) ChooseTargets(allowed []uuid.UUID, minimum, maximum int, g *mage.Game) []uuid.UUID {
	picks := p.choices.ChooseTargets(allowed, minimum, maximum, g)
	if !p.capture.announcedBy(p.Name()) {
		p.append(Decision{Kind: "select", Cards: p.capture.objectLabels(picks)})
	}
	return picks
}

func (p *RecordingPlayer) ChooseMayAbility(reason string) bool {
	yes := p.choices.ChooseMayAbility(reason)
	p.append(Decision{Kind: "may", Yes: &yes})
	return yes
}

func (p *RecordingPlayer) ChooseMode(modes []string, reason string) int {
	return p.mode(p.choices.ChooseMode(modes, reason))
}

func (p *RecordingPlayer) ChooseModeWithEffects(modes []mage.Mode, reason string, g *mage.Game) int {
	if chooser, ok := p.choices.(mage.EffectModeChooser); ok {
		return p.mode(chooser.ChooseModeWithEffects(modes, reason, g))
	}
	labels := make([]string, 0, len(modes))
	for _, mode := range modes {
		labels = append(labels, mode.Label)
	}
	return p.ChooseMode(labels, reason)
}

func (p *RecordingPlayer) mode(mode int) int {
	if !p.capture.announcedBy(p.Name()) {
		p.append(Decision{Kind: "mode", Mode: &mode})
	}
	return mode
}

func (p *RecordingPlayer) ChoosePermanent(allowed []*mage.Permanent, reason string, g mage.GameReader) *mage.Permanent {
	pick := p.choices.ChoosePermanent(allowed, reason, g)
	d := Decision{Kind: "select"}
	if pick != nil {
		d.Cards = []string{p.capture.label(pick.ID())}
	}
	p.append(d)
	return pick
}

func (p *RecordingPlayer) ChooseCardsFromHand(amount int, reason string, g mage.GameReader) []*mage.Card {
	return p.cards(p.choices.ChooseCardsFromHand(amount, reason, g))
}

func (p *RecordingPlayer) ChooseCardFromHand(allowed []*mage.Card, reason string, g mage.GameReader) *mage.Card {
	return p.card(p.choices.ChooseCardFromHand(allowed, reason, g))
}

func (p *RecordingPlayer) ChooseCardFromGraveyard(allowed []*mage.Card, reason string, g mage.GameReader) *mage.Card {
	return p.card(p.choices.ChooseCardFromGraveyard(allowed, reason, g))
}

func (p *RecordingPlayer) ChooseCardFromLibrary(allowed []*mage.Card, reason string, g mage.GameReader) *mage.Card {
	return p.card(p.choices.ChooseCardFromLibrary(allowed, reason, g))
}

func (p *RecordingPlayer) ChooseCardsFromLibrary(allowed []*mage.Card, maximum int, reason string, g mage.GameReader) []*mage.Card {
	return p.cards(p.choices.ChooseCardsFromLibrary(allowed, maximum, reason, g))
}

func (p *RecordingPlayer) card(pick *mage.Card) *mage.Card {
	d := Decision{Kind: "select"}
	if pick != nil {
		d.Cards = []string{p.capture.label(pick.ID())}
	}
	p.append(d)
	return pick
}

func (p *RecordingPlayer) cards(picks []*mage.Card) []*mage.Card {
	p.append(Decision{Kind: "select", Cards: p.capture.cardLabels(picks)})
	return picks
}

func (p *RecordingPlayer) ChooseNumber(minimum, maximum int, reason string) int {
	n := p.choices.ChooseNumber(minimum, maximum, reason)
	p.append(Decision{Kind: "number", Number: &n})
	return n
}

func (p *RecordingPlayer) ChooseManaColor(reason string) core.Color {
	color := p.choices.ChooseManaColor(reason)
	p.append(Decision{Kind: "color", Text: color.String()})
	return color
}

func (p *RecordingPlayer) ChooseString(options []string, reason string) string {
	pick := p.choices.ChooseString(options, reason)
	p.append(Decision{Kind: "text", Text: pick})
	return pick
}

func (p *RecordingPlayer) ChooseDamageDistribution(allowed []uuid.UUID, total int, reason string, g *mage.Game) map[uuid.UUID]int {
	p.capture.stop(Unsupported, "a divided damage choice cannot be recorded")
	return p.choices.ChooseDamageDistribution(allowed, total, reason, g)
}

func (p *RecordingPlayer) ChooseScryPlacement(top []*mage.Card, reason string, g mage.GameReader) (bottom, kept []uuid.UUID) {
	bottom, kept = p.choices.ChooseScryPlacement(top, reason, g)
	p.append(Decision{Kind: "scry", Cards: p.capture.objectLabels(kept), Bottom: p.capture.objectLabels(bottom)})
	return bottom, kept
}

func (p *RecordingPlayer) ChooseSurveilPlacement(top []*mage.Card, reason string, g mage.GameReader) (discarded, kept []uuid.UUID) {
	discarded, kept = p.choices.ChooseSurveilPlacement(top, reason, g)
	p.append(Decision{Kind: "surveil", Cards: p.capture.objectLabels(kept), Bottom: p.capture.objectLabels(discarded)})
	return discarded, kept
}

func (p *RecordingPlayer) ShuffleLibrary() {
	c := p.capture
	c.shuffling = true
	defer func() { c.shuffling = false }()
	p.choices.ShuffleLibrary()
	if c.game != nil {
		p.append(Decision{Kind: "shuffle", Cards: c.cardLabels(p.Library())})
	}
}
