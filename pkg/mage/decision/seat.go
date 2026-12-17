package decision

import (
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

// maxRejections bounds how often a seat re-asks one decision, so a decider
// that keeps giving illegal answers ends the game instead of hanging it.
const maxRejections = 100

// Seat is a player whose every decision goes to a Decider as a Decision.
// Illegal answers are refused and asked again with the reason. Call Attach
// after creating the game so the seat also receives priority.
//
// XXX: banding (BandFormer, BandingDamageDistributor) is not offered to the
// decider; the engine's defaults apply.
type Seat struct {
	*mage.BasePlayer
	decider    Decider
	game       *mage.Game
	quit       bool
	err        error
	rejection  error
	rejections int
	damage     map[uuid.UUID]map[uuid.UUID]int
}

// NewSeat creates a seat named name that asks d for its decisions.
func NewSeat(name string, d Decider) *Seat {
	return &Seat{
		BasePlayer: mage.NewBasePlayer(name),
		decider:    d,
		damage:     make(map[uuid.UUID]map[uuid.UUID]int),
	}
}

// Quitting reports whether the seat has stopped answering, because the
// decider quit or gave too many illegal answers.
func (s *Seat) Quitting() bool { return s.quit }

// Err returns why the seat gave up, or nil if it is playing or quit by request.
func (s *Seat) Err() error { return s.err }

// Attach routes priority to each Seat in g and lets a seat whose action is
// rejected keep priority to try again (CR 732.2). Other players get priority
// from fallback, or pass when fallback is nil.
func Attach(g *mage.Game, fallback mage.PriorityHandler) {
	for _, p := range g.AllPlayers() {
		if s, ok := p.(*Seat); ok {
			s.game = g
		}
	}
	g.SetOnPriority(func(g *mage.Game, idx int, mainPhase bool) mage.PriorityAction {
		mainPhase = mainPhase && idx == g.ActivePlayerIndex()
		if s, ok := g.PlayerAt(idx).(*Seat); ok {
			return s.priority(g, mainPhase)
		}
		if fallback != nil {
			return fallback(g, idx, mainPhase)
		}
		return mage.PriorityAction{Type: mage.PriorityPass}
	})
	g.SetOnPriorityActionRejected(func(g *mage.Game, idx int, _ mage.PriorityAction, err error) bool {
		s, ok := g.PlayerAt(idx).(*Seat)
		if !ok {
			return false
		}
		s.rejection = err
		s.rejections++
		if s.rejections >= maxRejections {
			s.giveUp(fmt.Errorf("priority: %d rejected actions, last: %w", s.rejections, err))
		}
		return true
	})
}

// AutoPriority is a fallback for Attach that asks players implementing
// interactive.AutoPlayer, such as the AI players, for their actions. Attach
// passes mainPhase only during the player's own main phase.
func AutoPriority(g *mage.Game, idx int, mainPhase bool) mage.PriorityAction {
	if p, ok := g.PlayerAt(idx).(interactive.AutoPlayer); ok {
		return interactive.EngineAction(p.GetPriorityAction(g, g.GetLandsPlayedThisTurn(), mainPhase))
	}
	return mage.PriorityAction{Type: mage.PriorityPass}
}

func (s *Seat) giveUp(err error) {
	s.quit = true
	s.err = err
}

func (s *Seat) priority(g *mage.Game, mainPhase bool) mage.PriorityAction {
	problem := s.rejection
	s.rejection = nil
	if problem == nil {
		s.rejections = 0
	}
	d := Priority{MainPhase: mainPhase, Options: interactive.GetAvailableActions(g, s.PlayerID())}
	a, ok := s.askAgain(d, problem, func(a Answer) error {
		switch a.Action.Type {
		case mage.PriorityPass, mage.PriorityPlayLand, mage.PriorityCastSpell, mage.PriorityActivateAbility:
			return nil
		}
		return fmt.Errorf("unknown priority action %d", a.Action.Type)
	})
	if !ok {
		return mage.PriorityAction{Type: mage.PriorityAbort}
	}
	return a.Action
}

func (s *Seat) ask(d Decision, check func(Answer) error) (Answer, bool) {
	return s.askAgain(d, nil, check)
}

func (s *Seat) askAgain(d Decision, problem error, check func(Answer) error) (Answer, bool) {
	if s.quit {
		return Answer{}, false
	}
	for range maxRejections {
		a := s.decider.Decide(Request{Game: s.game, Seat: s, Decision: d, Problem: problem})
		if a.Quit {
			s.quit = true
			return Answer{}, false
		}
		if problem = check(a); problem == nil {
			return a, true
		}
	}
	s.giveUp(fmt.Errorf("%T: %d invalid answers, last: %w", d, maxRejections, problem))
	return Answer{}, false
}

// DeclareAttackers asks for attackers among the creatures that can attack.
func (s *Seat) DeclareAttackers(g *mage.Game) []uuid.UUID {
	var eligible []*mage.Permanent
	for _, perm := range g.AllBattlefield() {
		if perm.ControllerID() == s.PlayerID() && perm.CanDeclareAsAttacker(g) {
			eligible = append(eligible, perm)
		}
	}
	if len(eligible) == 0 {
		return nil
	}
	a, ok := s.ask(DeclareAttackers{Eligible: eligible}, func(a Answer) error {
		return checkSelection(a.IDs, permanentIDs(eligible), 0, len(eligible), "attacker")
	})
	if !ok {
		return nil
	}
	return a.IDs
}

// DeclareBlockers asks how the creatures that can block will block.
func (s *Seat) DeclareBlockers(g *mage.Game) []mage.BlockAssignment {
	var eligible, attackers []*mage.Permanent
	for _, perm := range g.AllBattlefield() {
		if perm.ControllerID() == s.PlayerID() && perm.CanDeclareAsBlocker(g) {
			eligible = append(eligible, perm)
		}
	}
	for _, group := range g.CombatGroups() {
		if attacker := g.FindPermanent(group.AttackerID); attacker != nil {
			attackers = append(attackers, attacker)
		}
	}
	if len(eligible) == 0 || len(attackers) == 0 {
		return nil
	}
	a, ok := s.ask(DeclareBlockers{Eligible: eligible, Attackers: attackers}, func(a Answer) error {
		return s.checkBlocks(g, a.Blocks, eligible, attackers)
	})
	if !ok {
		return nil
	}
	return a.Blocks
}

func (s *Seat) checkBlocks(g *mage.Game, blocks []mage.BlockAssignment, eligible, attackers []*mage.Permanent) error {
	seen := make(map[mage.BlockAssignment]bool, len(blocks))
	for _, block := range blocks {
		blocker := findPermanent(eligible, block.BlockerID)
		if blocker == nil {
			return fmt.Errorf("%s can't block", objectName(g, block.BlockerID))
		}
		attacker := findPermanent(attackers, block.AttackerID)
		if attacker == nil {
			return fmt.Errorf("%s isn't attacking", objectName(g, block.AttackerID))
		}
		if !mage.CanBlock(blocker, attacker, g) || mage.HasLandwalkEvasion(attacker, s.PlayerID(), g) {
			return fmt.Errorf("%s can't block %s", blocker.Name(), attacker.Name())
		}
		if seen[block] {
			return fmt.Errorf("%s already blocks %s", blocker.Name(), attacker.Name())
		}
		seen[block] = true
	}
	return nil
}

// GetBlockerOrder asks the attacking player to order an attacker's blockers
// and divide its damage; the division is kept for GetCombatDamageAssignment.
func (s *Seat) GetBlockerOrder(g *mage.Game, attacker *mage.Permanent, blockers []*mage.Permanent, totalPower int) []uuid.UUID {
	a, ok := s.askCombatDamage(g, attacker, blockers, totalPower)
	if !ok {
		return nil
	}
	s.damage[attacker.ID()] = a.Damage
	return a.IDs
}

// GetCombatDamageAssignment returns the division chosen with the blocker
// order, or asks for one if the engine did not ask for an order.
func (s *Seat) GetCombatDamageAssignment(g *mage.Game, attacker *mage.Permanent, blockers []*mage.Permanent, totalPower int) map[uuid.UUID]int {
	if attacker == nil {
		return nil
	}
	if damage, ok := s.damage[attacker.ID()]; ok {
		delete(s.damage, attacker.ID())
		return damage
	}
	a, ok := s.askCombatDamage(g, attacker, blockers, totalPower)
	if !ok {
		return nil
	}
	return a.Damage
}

func (s *Seat) askCombatDamage(g *mage.Game, attacker *mage.Permanent, blockers []*mage.Permanent, totalPower int) (Answer, bool) {
	if attacker == nil || len(blockers) < 2 || totalPower <= 0 {
		return Answer{}, false
	}
	ids := permanentIDs(blockers)
	return s.ask(AssignCombatDamage{Attacker: attacker, Blockers: blockers, Power: totalPower}, func(a Answer) error {
		if err := checkSelection(a.IDs, ids, len(ids), len(ids), "blocker"); err != nil {
			return fmt.Errorf("order every blocker once: %w", err)
		}
		return checkDivision(g, a.Damage, ids, totalPower)
	})
}

// ChooseTargets asks for targets among possible.
func (s *Seat) ChooseTargets(possible []uuid.UUID, minimum, maximum int, _ *mage.Game) []uuid.UUID {
	a, ok := s.ask(ChooseTargets{Possible: possible, Min: minimum, Max: maximum}, func(a Answer) error {
		return checkSelection(a.IDs, possible, minimum, maximum, "target")
	})
	if !ok {
		return nil
	}
	return a.IDs
}

// ChooseMode asks for one of modes.
func (s *Seat) ChooseMode(modes []string, reason string) int {
	a, ok := s.ask(ChooseMode{Modes: modes, Reason: reason}, func(a Answer) error {
		if a.Index < 0 || a.Index >= len(modes) {
			return fmt.Errorf("choose a mode from 1 to %d", len(modes))
		}
		return nil
	})
	if !ok {
		return 0
	}
	return a.Index
}

// ChoosePermanent asks for one of candidates.
func (s *Seat) ChoosePermanent(candidates []*mage.Permanent, reason string, _ mage.GameReader) *mage.Permanent {
	if len(candidates) == 0 {
		return nil
	}
	ids := permanentIDs(candidates)
	a, ok := s.ask(ChoosePermanent{Candidates: candidates, Reason: reason}, func(a Answer) error {
		return checkSelection(a.IDs, ids, 1, 1, "permanent")
	})
	if !ok {
		return nil
	}
	return findPermanent(candidates, a.IDs[0])
}

// ChooseCardsFromHand asks for amount cards from the hand, or all of them if
// the hand is smaller.
func (s *Seat) ChooseCardsFromHand(amount int, reason string, _ mage.GameReader) []*mage.Card {
	n := min(amount, len(s.Hand()))
	return s.chooseCards(core.ZoneHand, s.Hand(), n, n, reason)
}

// ChooseCardFromHand asks for one of candidates from the hand.
func (s *Seat) ChooseCardFromHand(candidates []*mage.Card, reason string, _ mage.GameReader) *mage.Card {
	return first(s.chooseCards(core.ZoneHand, candidates, 1, 1, reason))
}

// ChooseCardFromGraveyard asks for one of candidates from a graveyard.
func (s *Seat) ChooseCardFromGraveyard(candidates []*mage.Card, reason string, _ mage.GameReader) *mage.Card {
	return first(s.chooseCards(core.ZoneGraveyard, candidates, 1, 1, reason))
}

// ChooseCardFromLibrary asks for up to one of candidates from a library; a
// search may fail to find a card (CR 701.19b).
func (s *Seat) ChooseCardFromLibrary(candidates []*mage.Card, reason string, _ mage.GameReader) *mage.Card {
	return first(s.chooseCards(core.ZoneLibrary, candidates, 0, 1, reason))
}

// ChooseCardsFromLibrary asks for up to maximum of candidates from a library.
func (s *Seat) ChooseCardsFromLibrary(candidates []*mage.Card, maximum int, reason string, _ mage.GameReader) []*mage.Card {
	return s.chooseCards(core.ZoneLibrary, candidates, 0, maximum, reason)
}

func (s *Seat) chooseCards(from core.Zone, candidates []*mage.Card, minimum, maximum int, reason string) []*mage.Card {
	minimum = min(minimum, len(candidates))
	if maximum <= 0 || len(candidates) == 0 {
		return nil
	}
	ids := cardIDs(candidates)
	d := ChooseCards{From: from, Candidates: candidates, Min: minimum, Max: maximum, Reason: reason}
	a, ok := s.ask(d, func(a Answer) error {
		return checkSelection(a.IDs, ids, minimum, maximum, "card")
	})
	if !ok {
		return nil
	}
	cards := make([]*mage.Card, len(a.IDs))
	for i, id := range a.IDs {
		cards[i] = candidates[slices.Index(ids, id)]
	}
	return cards
}

// ChooseManaColor asks for one of the five colors.
func (s *Seat) ChooseManaColor(reason string) core.Color {
	a, ok := s.ask(ChooseColor{Reason: reason}, func(a Answer) error {
		if a.Color < core.White || a.Color > core.Green {
			return errors.New("choose white, blue, black, red, or green")
		}
		return nil
	})
	if !ok {
		return core.White
	}
	return a.Color
}

// ChooseNumber asks for a number from minimum to maximum.
func (s *Seat) ChooseNumber(minimum, maximum int, reason string) int {
	a, ok := s.ask(ChooseNumber{Min: minimum, Max: maximum, Reason: reason}, func(a Answer) error {
		if a.Number < minimum || a.Number > maximum {
			return fmt.Errorf("choose a number from %d to %d", minimum, maximum)
		}
		return nil
	})
	if !ok {
		return minimum
	}
	return a.Number
}

// ChooseString asks for one of options.
func (s *Seat) ChooseString(options []string, reason string) string {
	if len(options) == 0 {
		return ""
	}
	a, ok := s.ask(ChooseString{Options: options, Reason: reason}, func(a Answer) error {
		if !slices.Contains(options, a.Text) {
			return fmt.Errorf("%q isn't one of the choices", a.Text)
		}
		return nil
	})
	if !ok {
		return options[0]
	}
	return a.Text
}

// ChooseMayAbility asks whether to use an optional ability.
func (s *Seat) ChooseMayAbility(description string) bool {
	a, ok := s.ask(May{Description: description}, func(Answer) error { return nil })
	return ok && a.Yes
}

// ChooseDamageDistribution asks how to divide total damage among possible.
func (s *Seat) ChooseDamageDistribution(possible []uuid.UUID, total int, reason string, g *mage.Game) map[uuid.UUID]int {
	if total <= 0 || len(possible) == 0 {
		return nil
	}
	a, ok := s.ask(DistributeDamage{Possible: possible, Total: total, Reason: reason}, func(a Answer) error {
		return checkDivision(g, a.Damage, possible, total)
	})
	if !ok {
		return nil
	}
	return a.Damage
}

// ChooseScryPlacement asks which scried cards go to the bottom and the order
// of the rest.
func (s *Seat) ChooseScryPlacement(top []*mage.Card, reason string, _ mage.GameReader) (bottom, topOrder []uuid.UUID) {
	return s.arrange(top, false, reason)
}

// ChooseSurveilPlacement asks which surveilled cards go to the graveyard and
// the order of the rest.
func (s *Seat) ChooseSurveilPlacement(top []*mage.Card, reason string, _ mage.GameReader) (graveyard, topOrder []uuid.UUID) {
	return s.arrange(top, true, reason)
}

func (s *Seat) arrange(top []*mage.Card, surveil bool, reason string) (moved, kept []uuid.UUID) {
	if len(top) == 0 {
		return nil, nil
	}
	ids := cardIDs(top)
	a, ok := s.ask(ArrangeTop{Cards: top, Surveil: surveil, Reason: reason}, func(a Answer) error {
		all := slices.Concat(a.Moved, a.IDs)
		return checkSelection(all, ids, len(ids), len(ids), "card")
	})
	if !ok {
		return nil, nil
	}
	return a.Moved, a.IDs
}

func checkSelection(chosen, allowed []uuid.UUID, minimum, maximum int, noun string) error {
	seen := make(map[uuid.UUID]bool, len(chosen))
	for _, id := range chosen {
		if !slices.Contains(allowed, id) {
			return fmt.Errorf("that %s isn't one of the choices", noun)
		}
		if seen[id] {
			return fmt.Errorf("the same %s is chosen twice", noun)
		}
		seen[id] = true
	}
	switch {
	case len(chosen) < minimum && minimum == maximum:
		return fmt.Errorf("choose exactly %d", minimum)
	case len(chosen) < minimum:
		return fmt.Errorf("choose at least %d", minimum)
	case len(chosen) > maximum:
		return fmt.Errorf("choose at most %d", maximum)
	}
	return nil
}

func checkDivision(g *mage.Game, damage map[uuid.UUID]int, allowed []uuid.UUID, total int) error {
	sum := 0
	for id, amount := range damage {
		if !slices.Contains(allowed, id) {
			return fmt.Errorf("%s can't be assigned damage", objectName(g, id))
		}
		if amount < 0 {
			return errors.New("damage can't be negative")
		}
		sum += amount
	}
	if sum != total {
		return fmt.Errorf("assign exactly %d damage, not %d", total, sum)
	}
	return nil
}

func permanentIDs(perms []*mage.Permanent) []uuid.UUID {
	ids := make([]uuid.UUID, len(perms))
	for i, perm := range perms {
		ids[i] = perm.ID()
	}
	return ids
}

func cardIDs(cards []*mage.Card) []uuid.UUID {
	ids := make([]uuid.UUID, len(cards))
	for i, card := range cards {
		ids[i] = card.ID()
	}
	return ids
}

func findPermanent(perms []*mage.Permanent, id uuid.UUID) *mage.Permanent {
	for _, perm := range perms {
		if perm.ID() == id {
			return perm
		}
	}
	return nil
}

func first(cards []*mage.Card) *mage.Card {
	if len(cards) == 0 {
		return nil
	}
	return cards[0]
}

func objectName(g *mage.Game, id uuid.UUID) string {
	if g != nil {
		if perm := g.FindPermanent(id); perm != nil {
			return perm.Name()
		}
		if p := g.GetPlayer(id); p != nil {
			return p.Name()
		}
	}
	return "that object"
}
