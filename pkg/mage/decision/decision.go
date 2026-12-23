package decision

import (
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

// Decision is something the engine needs a seat to answer. The concrete
// types below are the only implementations.
type Decision interface{ isDecision() }

// Priority asks for an action while the seat has priority. Options lists the
// legal actions, ending with a pass. Answer with Answer.Action. MainPhase is
// set only during the seat's own main phase.
type Priority struct {
	MainPhase bool
	Options   []interactive.ActionOption
}

// DeclareAttackers asks which creatures attack. Answer with Answer.IDs, a
// subset of Eligible (empty for no attack).
type DeclareAttackers struct {
	Eligible []*mage.Permanent
}

// DeclareBlockers asks how to block. Answer with Answer.Blocks; each blocker
// comes from Eligible and each attacker from Attackers.
type DeclareBlockers struct {
	Eligible  []*mage.Permanent
	Attackers []*mage.Permanent
}

// AssignCombatDamage asks the attacking player to divide an attacker's combat
// damage among its blockers as they choose (CR 510.1c). Answer with
// Answer.Damage as the amounts. Answer.IDs must list each blocker once: the
// engine's interface still takes a blocker order, though the rules no longer
// use one.
type AssignCombatDamage struct {
	Attacker *mage.Permanent
	Blockers []*mage.Permanent
	Power    int
}

// ChooseTargets asks for between Min and Max distinct targets from Possible.
// Answer with Answer.IDs.
type ChooseTargets struct {
	Possible []uuid.UUID
	Min, Max int
}

// ChooseMode asks for one of Modes. Answer with Answer.Index.
type ChooseMode struct {
	Modes  []string
	Reason string
}

// ChoosePermanent asks for one of Candidates. Answer with a single ID in
// Answer.IDs.
type ChoosePermanent struct {
	Candidates []*mage.Permanent
	Reason     string
}

// ChooseCards asks for between Min and Max distinct cards from Candidates,
// which are in zone From. Answer with Answer.IDs.
type ChooseCards struct {
	From       core.Zone
	Candidates []*mage.Card
	Min, Max   int
	Reason     string
}

// ChooseColor asks for one of the five colors. Answer with Answer.Color.
type ChooseColor struct {
	Reason string
}

// ChooseNumber asks for a number from Min to Max. Answer with Answer.Number.
type ChooseNumber struct {
	Min, Max int
	Reason   string
}

// ChooseString asks for one of Options. Answer with Answer.Text.
type ChooseString struct {
	Options []string
	Reason  string
}

// May asks whether to use an optional ability. Answer with Answer.Yes.
type May struct {
	Description string
}

// DistributeDamage asks how to divide Total damage among Possible. Answer
// with Answer.Damage.
type DistributeDamage struct {
	Possible []uuid.UUID
	Total    int
	Reason   string
}

// ArrangeTop asks where the top cards of the library go for a scry, or a
// surveil when Surveil is set. Answer.Moved lists the cards for the bottom (or
// the graveyard) and Answer.IDs the cards kept on top, first being topmost.
type ArrangeTop struct {
	Cards   []*mage.Card
	Surveil bool
	Reason  string
}

func (Priority) isDecision()           {}
func (DeclareAttackers) isDecision()   {}
func (DeclareBlockers) isDecision()    {}
func (AssignCombatDamage) isDecision() {}
func (ChooseTargets) isDecision()      {}
func (ChooseMode) isDecision()         {}
func (ChoosePermanent) isDecision()    {}
func (ChooseCards) isDecision()        {}
func (ChooseColor) isDecision()        {}
func (ChooseNumber) isDecision()       {}
func (ChooseString) isDecision()       {}
func (May) isDecision()                {}
func (DistributeDamage) isDecision()   {}
func (ArrangeTop) isDecision()         {}

// Answer is a seat's reply to a Decision. Each decision type documents which
// fields it reads; the rest are ignored. Quit ends the seat's participation
// in the game.
type Answer struct {
	Quit   bool
	Action mage.PriorityAction
	IDs    []uuid.UUID
	Moved  []uuid.UUID
	Blocks []mage.BlockAssignment
	Damage map[uuid.UUID]int
	Index  int
	Number int
	Text   string
	Color  core.Color
	Yes    bool
}

// Request is one question to a Decider. Problem explains why the previous
// answer to the same decision was refused; it is nil on the first ask.
type Request struct {
	Game     *mage.Game
	Seat     *Seat
	Decision Decision
	Problem  error
}

// Decider answers a seat's decisions: a person at a terminal, a replay
// script, or a test.
type Decider interface {
	Decide(r Request) Answer
}

// DeciderFunc adapts a function to the Decider interface.
type DeciderFunc func(r Request) Answer

// Decide calls f(r).
func (f DeciderFunc) Decide(r Request) Answer { return f(r) }
