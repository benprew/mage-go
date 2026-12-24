package interactive

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// HumanPlayer wraps BasePlayer for interactive TUI play. It channels all
// player decisions through the TUI rather than using silent defaults.
type HumanPlayer struct {
	phaseStops    phaseStopSettings
	snapshotCache snapshotMetadataCache
	*mage.BasePlayer
	toTUI       chan GameMsg
	fromTUI     chan PriorityAction
	gameLog     []string // kept in sync by RunGameLoop; used when building GameMsg
	choiceReqs  chan ChoiceRequest
	choiceResps chan ChoiceResponse
	done        <-chan struct{}

	combatDamageAssignments map[uuid.UUID]map[uuid.UUID]int
}

// NewHumanPlayer creates a new human player for the TUI.
func NewHumanPlayer(name string) *HumanPlayer {
	return &HumanPlayer{
		BasePlayer:              mage.NewBasePlayer(name),
		toTUI:                   make(chan GameMsg, 1),
		fromTUI:                 make(chan PriorityAction, 1),
		choiceReqs:              make(chan ChoiceRequest, 1),
		choiceResps:             make(chan ChoiceResponse, 1),
		combatDamageAssignments: make(map[uuid.UUID]map[uuid.UUID]int),
	}
}

// NewHumanPlayerWithChannels creates a HumanPlayer wired to pre-allocated channels.
// Used by the SSH lobby so the TUI model can be wired before the game starts.
func NewHumanPlayerWithChannels(name string, toTUI chan GameMsg, fromTUI chan PriorityAction, choiceReqs chan ChoiceRequest, choiceResps chan ChoiceResponse) *HumanPlayer {
	return &HumanPlayer{
		BasePlayer:              mage.NewBasePlayer(name),
		toTUI:                   toTUI,
		fromTUI:                 fromTUI,
		choiceReqs:              choiceReqs,
		choiceResps:             choiceResps,
		combatDamageAssignments: make(map[uuid.UUID]map[uuid.UUID]int),
	}
}

// ToTUI returns the read end of the game→TUI channel.
func (p *HumanPlayer) ToTUI() <-chan GameMsg { return p.toTUI }

// FromTUI returns the write end of the TUI→game channel.
func (p *HumanPlayer) FromTUI() chan<- PriorityAction { return p.fromTUI }

// DeclareAttackers implements the Player interface for human players by sending
// eligible attackers to the TUI and waiting for the player's selection.
func (p *HumanPlayer) DeclareAttackers(g *mage.Game) []uuid.UUID {
	eligible := getEligibleAttackers(g, p.PlayerID())
	if len(eligible) == 0 {
		return nil
	}
	idx := findPlayerIndex(g, p.PlayerID())
	state := SnapshotGameState(g, idx)
	if !p.sendGameMsg(GameMsg{
		State:   state,
		Prompt:  PromptDeclareAttackers,
		Options: attackerOptions(eligible),
		Log:     slices.Clone(p.gameLog),
	}) {
		return nil
	}
	action := p.receiveAction()
	if action.Type == ActionSelectAttackers {
		return action.Attackers
	}
	return nil
}

// DeclareBlockers implements the Player interface for human players by sending
// eligible blockers to the TUI and waiting for the player's assignments.
func (p *HumanPlayer) DeclareBlockers(g *mage.Game) []mage.BlockAssignment {
	eligible := getEligibleBlockers(g, p.PlayerID())
	if len(eligible) == 0 {
		return nil
	}
	if forced, allForced := forcedBlockerAssignments(g, p.PlayerID(), eligible); allForced {
		return forced
	}
	idx := findPlayerIndex(g, p.PlayerID())
	state := SnapshotGameState(g, idx)
	if !p.sendGameMsg(GameMsg{
		State:   state,
		Prompt:  PromptDeclareBlockers,
		Options: blockerOptions(g, p.PlayerID(), eligible),
		Log:     slices.Clone(p.gameLog),
	}) {
		return nil
	}
	action := p.receiveAction()
	if action.Type == ActionSelectBlockers {
		return action.Blockers
	}
	return nil
}

func (p *HumanPlayer) GetBlockerOrder(g *mage.Game, attacker *mage.Permanent, blockers []*mage.Permanent, totalPower int) []uuid.UUID {
	if attacker == nil || len(blockers) < 2 || totalPower <= 0 {
		return nil
	}
	idx := findPlayerIndex(g, p.PlayerID())
	state := SnapshotGameState(g, idx)
	if !p.sendGameMsg(GameMsg{
		State:   state,
		Prompt:  PromptAssignCombatDamage,
		Options: combatDamageOptions(g, attacker, blockers, totalPower),
		Log:     slices.Clone(p.gameLog),
	}) {
		return nil
	}
	action := p.receiveAction()
	if action.Type != ActionAssignCombatDamage {
		return nil
	}
	p.combatDamageAssignments[attacker.ID()] = action.Damage
	return action.DamageOrder
}

func (p *HumanPlayer) GetCombatDamageAssignment(g *mage.Game, attacker *mage.Permanent, blockers []*mage.Permanent, totalPower int) map[uuid.UUID]int {
	if attacker == nil || len(blockers) < 2 || totalPower <= 0 {
		return nil
	}
	if assignment, ok := p.combatDamageAssignments[attacker.ID()]; ok {
		delete(p.combatDamageAssignments, attacker.ID())
		return assignment
	}

	idx := findPlayerIndex(g, p.PlayerID())
	state := SnapshotGameState(g, idx)
	if !p.sendGameMsg(GameMsg{
		State:   state,
		Prompt:  PromptAssignCombatDamage,
		Options: combatDamageOptions(g, attacker, blockers, totalPower),
		Log:     slices.Clone(p.gameLog),
	}) {
		return nil
	}
	action := p.receiveAction()
	if action.Type != ActionAssignCombatDamage {
		return nil
	}
	return action.Damage
}

// ChooseDamageDistribution prompts the player to divide damage among multiple targets.
func (p *HumanPlayer) ChooseDamageDistribution(possible []uuid.UUID, total int, reason string, g *mage.Game) map[uuid.UUID]int {
	if total <= 0 || len(possible) == 0 {
		return nil
	}
	if len(possible) == 1 {
		return map[uuid.UUID]int{possible[0]: total}
	}
	if len(possible) == total {
		dist := make(map[uuid.UUID]int, len(possible))
		for _, id := range possible {
			dist[id] = 1
		}
		return dist
	}

	var state *GameState
	if g != nil {
		idx := findPlayerIndex(g, p.PlayerID())
		state = SnapshotGameState(g, idx)
	}
	opt := ActionOption{
		Type:         ActionAssignDamage,
		Label:        fmt.Sprintf("%s assigns %d damage", reason, total),
		CardName:     reason,
		MaxXValue:    total,
		ValidTargets: possible,
	}
	for _, id := range possible {
		label := id.String()
		if g != nil {
			if player := g.GetPlayer(id); player != nil {
				label = player.Name()
			} else if perm := g.FindPermanent(id); perm != nil {
				label = fmt.Sprintf("%s %d/%d", perm.Name(), perm.CurrentPower(g), perm.CurrentToughness(g))
			}
		}
		opt.ValidTargetLabels = append(opt.ValidTargetLabels, label)
	}

	if !p.sendGameMsg(GameMsg{
		State:   state,
		Prompt:  PromptAssignDamage,
		Options: []ActionOption{opt},
		Log:     slices.Clone(p.gameLog),
	}) {
		return p.BasePlayer.ChooseDamageDistribution(possible, total, reason, g)
	}

	action := p.receiveAction()
	if action.Type != ActionAssignDamage && action.Type != ActionAssignCombatDamage {
		return p.BasePlayer.ChooseDamageDistribution(possible, total, reason, g)
	}
	if len(action.Damage) > 0 {
		return action.Damage
	}
	return p.BasePlayer.ChooseDamageDistribution(possible, total, reason, g)
}

// ChoiceRequests returns a channel the TUI should read for incoming choice requests.
func (p *HumanPlayer) ChoiceRequests() <-chan ChoiceRequest {
	return p.choiceReqs
}

// ChoiceResponses returns a channel the TUI should write choice responses to.
func (p *HumanPlayer) ChoiceResponses() chan<- ChoiceResponse {
	return p.choiceResps
}

func (p *HumanPlayer) setDone(done <-chan struct{}) {
	p.done = done
}

func (p *HumanPlayer) sendGameMsg(msg GameMsg) bool {
	select {
	case p.toTUI <- msg:
		return true
	case <-p.done:
		return false
	}
}

func (p *HumanPlayer) receiveAction() PriorityAction {
	select {
	case action := <-p.fromTUI:
		return action
	case <-p.done:
		return PriorityAction{Type: ActionPass}
	}
}

func (p *HumanPlayer) requestChoice(req ChoiceRequest) ChoiceResponse {
	select {
	case p.choiceReqs <- req:
	case <-p.done:
		return ChoiceResponse{}
	}
	select {
	case resp := <-p.choiceResps:
		return resp
	case <-p.done:
		return ChoiceResponse{}
	}
}

func (p *HumanPlayer) ChooseMode(modes []string, reason string) int {
	opts := make([]ChoiceOption, len(modes))
	for i, m := range modes {
		opts[i] = ChoiceOption{Label: m}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceMode, Reason: reason, Options: opts})
	return resp.SelectedIndex
}

// ChooseTargets asks the player to select each target.
func (p *HumanPlayer) ChooseTargets(possible []uuid.UUID, minimum, maximum int, g *mage.Game) []uuid.UUID {
	if len(possible) < minimum || maximum <= 0 {
		return nil
	}
	opts := make([]ChoiceOption, len(possible))
	for i, id := range possible {
		label := id.String()
		if player := g.GetPlayer(id); player != nil {
			label = player.Name()
		} else if card := g.FindCardAnywhere(id); card != nil {
			label = card.Name()
		}
		opts[i] = ChoiceOption{ID: id, Label: label}
	}
	var selected []uuid.UUID
	for len(selected) < maximum && len(opts) > 0 {
		choices := slices.Clone(opts)
		if len(selected) >= minimum {
			choices = append(choices, ChoiceOption{Label: "Done"})
		}
		resp := p.requestChoice(ChoiceRequest{Type: ChoicePermanent, Reason: "Choose target", Options: choices})
		if len(resp.SelectedIDs) == 0 || resp.SelectedIDs[0] == uuid.Nil() {
			if len(selected) >= minimum {
				return selected
			}
			return nil
		}
		found := false
		for i, opt := range opts {
			if opt.ID == resp.SelectedIDs[0] {
				selected = append(selected, opt.ID)
				opts = append(opts[:i], opts[i+1:]...)
				found = true
				break
			}
		}
		if !found {
			return nil
		}
	}
	return selected
}

func (p *HumanPlayer) ChoosePermanent(candidates []*mage.Permanent, reason string, g mage.GameReader) *mage.Permanent {
	if len(candidates) == 0 {
		return nil
	}
	opts := make([]ChoiceOption, len(candidates))
	for i, c := range candidates {
		opts[i] = ChoiceOption{ID: c.ID(), Label: c.Name()}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoicePermanent, Reason: reason, Options: opts})
	if len(resp.SelectedIDs) > 0 {
		for _, c := range candidates {
			if c.ID() == resp.SelectedIDs[0] {
				return c
			}
		}
	}
	return candidates[0]
}

func (p *HumanPlayer) ChooseCardFromHand(candidates []*mage.Card, reason string, g mage.GameReader) *mage.Card {
	if len(candidates) == 0 {
		return nil
	}
	opts := make([]ChoiceOption, len(candidates))
	for i, c := range candidates {
		opts[i] = ChoiceOption{ID: c.ID(), Label: c.Name() + " " + c.ManaCost().String()}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceCardsFromHand, Reason: reason, Amount: 1, Options: opts})
	if len(resp.SelectedIDs) > 0 {
		for _, c := range candidates {
			if c.ID() == resp.SelectedIDs[0] {
				return c
			}
		}
	}
	return candidates[0]
}

func (p *HumanPlayer) ChooseCardsFromHand(amount int, reason string, g mage.GameReader) []*mage.Card {
	hand := p.Hand()
	if amount <= 0 || len(hand) == 0 {
		return nil
	}
	if amount > len(hand) {
		amount = len(hand)
	}
	opts := make([]ChoiceOption, len(hand))
	for i, c := range hand {
		opts[i] = ChoiceOption{ID: c.ID(), Label: c.Name() + " " + c.ManaCost().String()}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceCardsFromHand, Reason: reason, Amount: amount, Options: opts})
	idSet := make(map[uuid.UUID]bool, len(resp.SelectedIDs))
	for _, id := range resp.SelectedIDs {
		idSet[id] = true
	}
	var result []*mage.Card
	for _, c := range hand {
		if idSet[c.ID()] {
			result = append(result, c)
		}
	}
	if len(result) > amount {
		result = result[:amount]
	}
	return result
}

func (p *HumanPlayer) ChooseManaColor(reason string) core.Color {
	opts := []ChoiceOption{
		{Label: "White", Color: core.White},
		{Label: "Blue", Color: core.Blue},
		{Label: "Black", Color: core.Black},
		{Label: "Red", Color: core.Red},
		{Label: "Green", Color: core.Green},
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceManaColor, Reason: reason, Options: opts})
	return resp.SelectedColor
}

func (p *HumanPlayer) ChooseCardFromLibrary(candidates []*mage.Card, reason string, g mage.GameReader) *mage.Card {
	if len(candidates) == 0 {
		return nil
	}
	opts := make([]ChoiceOption, len(candidates))
	for i, c := range candidates {
		opts[i] = ChoiceOption{ID: c.ID(), Label: c.Name() + " " + c.ManaCost().String()}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceCardFromLibrary, Reason: reason, Options: opts})
	if len(resp.SelectedIDs) > 0 {
		for _, c := range candidates {
			if c.ID() == resp.SelectedIDs[0] {
				return c
			}
		}
	}
	return candidates[0]
}

// ChooseCardsFromLibrary asks for one card at a time and adds a "Done" option
// with a zero ID, so a frontend that lists options needs no change to let the
// player stop early. Cards of the same name are interchangeable in a library,
// so each name is offered once.
func (p *HumanPlayer) ChooseCardsFromLibrary(candidates []*mage.Card, maximum int, reason string, g mage.GameReader) []*mage.Card {
	remaining := slices.Clone(candidates)
	var chosen []*mage.Card
	for len(chosen) < maximum && len(remaining) > 0 {
		var opts []ChoiceOption
		offered := make(map[string]bool)
		for _, c := range remaining {
			if offered[c.Name()] {
				continue
			}
			offered[c.Name()] = true
			opts = append(opts, ChoiceOption{ID: c.ID(), Label: c.Name() + " " + c.ManaCost().String()})
		}
		opts = append(opts, ChoiceOption{Label: "Done"})
		resp := p.requestChoice(ChoiceRequest{Type: ChoiceCardFromLibrary, Reason: reason, Options: opts})
		i := -1
		if len(resp.SelectedIDs) > 0 {
			i = slices.IndexFunc(remaining, func(c *mage.Card) bool { return c.ID() == resp.SelectedIDs[0] })
		}
		if i < 0 {
			break
		}
		chosen = append(chosen, remaining[i])
		remaining = slices.Delete(remaining, i, i+1)
	}
	return chosen
}

func (p *HumanPlayer) ChooseMayAbility(description string) bool {
	resp := p.requestChoice(ChoiceRequest{
		Type:   ChoiceMay,
		Reason: description,
		Options: []ChoiceOption{
			{Label: "Yes"},
			{Label: "No"},
		},
	})
	return resp.Accepted
}

func (p *HumanPlayer) ChooseNumber(minimum, maximum int, reason string) int {
	opts := make([]ChoiceOption, maximum-minimum+1)
	for i := minimum; i <= maximum; i++ {
		opts[i-minimum] = ChoiceOption{Label: fmt.Sprintf("%d", i)}
	}
	resp := p.requestChoice(ChoiceRequest{Type: ChoiceNumber, Reason: reason, Options: opts})
	n := resp.SelectedIndex + minimum
	if n < minimum {
		return minimum
	}
	if n > maximum {
		return maximum
	}
	return n
}
