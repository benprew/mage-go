package text

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive"
)

// Conversation is the player's side of the dialogue: Tell shows lines, and
// Ask shows a prompt and returns the player's reply, or false when input has
// ended.
type Conversation interface {
	Tell(lines ...Message)
	Ask(prompt Message) (string, bool)
}

// Interpreter answers a seat's decisions by talking with a player. It asks
// short questions and accepts plain card names, numbers from a list, and a
// few verbs, so that the same dialogue works typed or spoken.
type Interpreter struct {
	conv     Conversation
	game     *mage.Game
	me       uuid.UUID
	view     View
	quitting bool

	attackTurn  int
	endTurn     int
	endAll      bool
	attackNames []string
	narrator    *Narrator

	// announced is the last turn and step the player was told about.
	announcedTurn int
	announcedStep core.PhaseStep
	pendingStep   bool

	// hint explains the current question when the player asks for help.
	hint string
}

// NewInterpreter returns an Interpreter that talks through c.
func NewInterpreter(c Conversation) *Interpreter {
	return &Interpreter{conv: c, attackTurn: -1, endTurn: -1}
}

// SetNarrator has the interpreter tell the player what n has held back
// before each question, and leave announcements n makes to n.
func (it *Interpreter) SetNarrator(n *Narrator) { it.narrator = n }

// outcome is how a question ended.
type outcome int

const (
	answered outcome = iota
	cancelled
	unmatched
	quit
	// handled means the request was carried out without answering the
	// question, as when tapping a land for mana while holding priority.
	handled
)

// Decide implements decision.Decider.
func (it *Interpreter) Decide(r decision.Request) decision.Answer {
	if it.quitting {
		return decision.Answer{Quit: true}
	}
	if it.narrator != nil {
		it.narrator.Flush()
	}
	it.game, it.me = r.Game, r.Seat.PlayerID()
	it.view = For(r.Game, it.me)
	_, isPriority := r.Decision.(decision.Priority)
	it.pendingStep = !isPriority
	if r.Problem != nil {
		it.say("That didn't work: %v.", r.Problem)
	}
	var a decision.Answer
	var o outcome
	switch d := r.Decision.(type) {
	case decision.Priority:
		a, o = it.priority(d, r.Problem != nil)
	case decision.DeclareAttackers:
		a, o = it.declareAttackers(d)
	case decision.DeclareBlockers:
		a, o = it.declareBlockers(d)
	case decision.AssignCombatDamage:
		a, o = it.assignCombatDamage(d)
	case decision.ChooseTargets:
		a.IDs, o = it.chooseTargets("", d.Possible, d.Min, d.Max)
	case decision.ChooseMode:
		a.Index, o = it.chooseFromList(sentence(d.Reason)+"Choose a mode.", d.Modes)
	case decision.ChoosePermanent:
		a, o = it.choosePermanent(d)
	case decision.ChooseCards:
		a.IDs, o = it.chooseCards(d)
	case decision.ChooseColor:
		a.Color, o = it.chooseColor(d.Reason)
	case decision.ChooseNumber:
		a.Number, o = it.askNumber(Message{Text(fmt.Sprintf("%sChoose a number from %d to %d.", sentence(d.Reason), d.Min, d.Max))}, d.Min, d.Max)
	case decision.ChooseString:
		var i int
		i, o = it.chooseFromList(sentence(d.Reason)+"Choose one.", d.Options)
		if o == answered {
			a.Text = d.Options[i]
		}
	case decision.May:
		a.Yes, o = it.askYesNo(d.Description)
	case decision.DistributeDamage:
		a.Damage, o = it.divide(d.Reason, d.Possible, d.Total)
	case decision.ArrangeTop:
		a, o = it.arrangeTop(d)
	}
	if o == quit {
		return decision.Answer{Quit: true}
	}
	return a
}

func (it *Interpreter) say(format string, args ...any) {
	it.tell(Message{Text(fmt.Sprintf(format, args...))})
}

// tell shows lines to the player, after the step if it's still to be
// announced.
func (it *Interpreter) tell(lines ...Message) {
	if it.pendingStep {
		it.pendingStep = false
		it.announceStep()
	}
	it.conv.Tell(lines...)
}

// ask shows prompt until the player says something other than a command
// that works at any question: read, show, help, options, or quit.
func (it *Interpreter) ask(prompt Message, options func() []Message) (string, bool) {
	if it.pendingStep {
		it.pendingStep = false
		it.announceStep()
	}
	for {
		line, ok := it.conv.Ask(prompt)
		if !ok {
			it.quitting = true
			return "", false
		}
		line = strings.TrimSpace(line)
		verb, rest := split(line)
		switch {
		case line == "":
			return "pass", true
		case verb == "help":
			if it.hint != "" {
				it.tell(Message{Text(it.hint)})
			}
			it.tell(help...)
		case verb == "options" || line == "?":
			if options == nil {
				it.say("Answer the question, or say cancel.")
			} else {
				it.tell(options()...)
			}
		case verb == "quit" || verb == "exit":
			it.quitting = true
			return "", false
		case verb == "read":
			it.read(rest)
		case verb == "show" || verb == "look":
			it.show(rest)
		case verb == "state" || verb == "summary":
			it.tell(it.view.Summary()...)
		default:
			return line, true
		}
	}
}

var help = []Message{
	{Text("Commands:")},
	{Text("  play <card>: play a land or cast a spell from your hand")},
	{Text("  cast <spell>: cast a spell")},
	{Text("  tap <permanent>: use an ability that taps it, or tap a land for mana (\"tap taiga for red\")")},
	{Text("  activate <permanent>: use any of its abilities")},
	{Text("  sacrifice <permanent>: use an ability that sacrifices it")},
	{Text("  attack: go to combat; you'll be asked what attacks")},
	{Text("  pass, or just press Enter: do nothing and move on")},
	{Text("  state: the game summary")},
	{Text("  end turn: pass until the next turn begins, unless your opponent casts something")},
	{Text("  end all: pass until the next turn begins, whatever your opponent does")},
	{Text("  read <card>: what a card says and its current state")},
	{Text("  show <hand, battlefield, graveyard, exile, stack>: add \"their\" for your opponent's")},
	{Text("  options: what you can say now")},
	{Text("  quit: leave the game")},
	{Text("Name cards plainly. If a name fits several, you'll get a numbered list. Say cancel to back out of a question.")},
}

func split(line string) (verb, rest string) {
	verb, rest, _ = strings.Cut(strings.TrimSpace(line), " ")
	return strings.ToLower(verb), strings.TrimSpace(rest)
}

// isCommand reports whether line starts with a priority command, which can't
// be used while declaring attackers or blockers.
func isCommand(line string) bool {
	verb, _ := split(line)
	return slices.Contains([]string{"play", "cast", "tap", "activate", "use", "sacrifice", "target"}, verb)
}

// endTurnWords end the turn: pass until the next one begins. "end all" also
// passes when an opponent puts something on the stack.
var endTurnWords = []string{"end", "end turn", "end my turn", "end the turn", "end all"}

// withHint sets the help for the questions that follow and returns a function
// that restores the previous help.
func (it *Interpreter) withHint(hint string) func() {
	previous := it.hint
	it.hint = hint
	return func() { it.hint = previous }
}

// cutWord reports whether line starts with the word w, and returns the rest.
func cutWord(line, w string) (string, bool) {
	verb, rest := split(line)
	return rest, verb == w
}

func isAny(line string, words ...string) bool {
	return slices.Contains(words, normalize(line))
}

// pick finds the choice typed names among the given choices, asking which
// one when several differ.
func (it *Interpreter) pick(typed string, choices []choice, among []int) (int, outcome) {
	matches := matchNames(typed, choices, among)
	if len(matches) == 0 {
		return -1, unmatched
	}
	return it.which(typed, choices, matches)
}

// which settles on one of matches. Choices that would be described the same
// way are interchangeable, so the question is only asked when they differ.
func (it *Interpreter) which(typed string, choices []choice, matches []int) (int, outcome) {
	owners := map[uuid.UUID]bool{}
	for _, i := range matches {
		owners[choices[i].owner] = true
	}
	var groups [][]int
	var lines []Message
	index := map[string]int{}
	for _, i := range matches {
		line := choices[i].line
		if len(owners) > 1 && choices[i].owner != uuid.Nil() && len(line) > 0 {
			line = slices.Concat(line[:1], Message{Text(", " + it.view.owned(choices[i].owner))}, line[1:])
		}
		key := Screen.Render(line)
		if g, ok := index[key]; ok {
			groups[g] = append(groups[g], i)
			continue
		}
		index[key] = len(groups)
		groups = append(groups, []int{i})
		lines = append(lines, line)
	}
	if len(groups) == 1 {
		return matches[0], answered
	}
	name := typed
	if first := choices[matches[0]].names[0]; slices.IndexFunc(matches, func(i int) bool { return choices[i].names[0] != first }) < 0 {
		name = first
	}
	list := []Message{{Text("Which " + name + "?")}}
	for g, line := range lines {
		list = append(list, slices.Concat(Message{indent, Text(fmt.Sprintf("%d. ", g+1))}, withCopies(line, len(groups[g]))))
	}
	defer it.withHint("Say the number of the one you mean, or cancel.")()
	it.tell(list...)
	for {
		line, ok := it.ask(Message{Text("Which one?")}, func() []Message { return list })
		if !ok {
			return -1, quit
		}
		if isAny(line, "cancel", "never mind") {
			return -1, cancelled
		}
		if n, ok := parseNumber(line); ok && n >= 1 && n <= len(groups) {
			return groups[n-1][0], answered
		}
		if narrowed := matchNames(line, choices, matches); len(narrowed) > 0 && len(narrowed) < len(matches) {
			return it.which(line, choices, narrowed)
		}
		it.say("Say a number from 1 to %d, or cancel.", len(groups))
	}
}

func (it *Interpreter) priority(d decision.Priority, rejected bool) (decision.Answer, outcome) {
	pass := decision.Answer{}
	if !rejected && it.autoPass(d) {
		return pass, answered
	}
	options := func() []Message { return it.priorityOptions(d) }
	it.markAnnounced()
	for {
		line, ok := it.ask(it.priorityPrompt(), options)
		if !ok {
			return pass, quit
		}
		verb, rest := split(line)
		switch verb {
		case "pass", "p", "done", "ok", "next", "go", "continue":
			if keep, o := it.keepFloatingMana(); o == quit {
				return pass, quit
			} else if keep {
				continue
			}
			return pass, answered
		case "end":
			if isAny(line, endTurnWords...) {
				if keep, o := it.keepFloatingMana(); o == quit {
					return pass, quit
				} else if keep {
					continue
				}
				it.startEnding(line)
				return pass, answered
			}
			it.say("I didn't understand %q. Say help for the commands.", line)
			continue
		case "attack":
			if it.planAttack(d, rest) {
				return pass, answered
			}
			continue
		case "block":
			it.say("You'll choose blockers when you're attacked.")
			continue
		case "target":
			it.say("Cast a spell or activate an ability first; you'll be asked for its targets.")
			continue
		case "play", "cast", "tap", "activate", "use", "sacrifice":
		default:
			it.say("I didn't understand %q. Say help for the commands.", line)
			continue
		}
		action, o := it.act(d, verb, rest)
		switch o {
		case answered:
			return decision.Answer{Action: action}, answered
		case quit:
			return pass, quit
		case cancelled:
			it.say("Okay.")
		case unmatched, handled:
		}
	}
}

// startEnding passes priority for the rest of the turn; after "end all" it
// doesn't stop for an opponent's spell or ability.
func (it *Interpreter) startEnding(line string) {
	it.endTurn = it.game.CurrentTurn()
	it.endAll = isAny(line, "end all")
}

// announceStep tells the player the current step before a question, unless
// they already know it, so stopping after automatic passing sounds the same
// as passing into the step yourself.
func (it *Interpreter) announceStep() {
	g := it.game
	if it.announcedTurn == g.CurrentTurn() && it.announcedStep == g.GetStep() {
		return
	}
	it.markAnnounced()
	it.conv.Tell(Message{Text(it.view.possessiveTitle(g.ActivePlayerObj().PlayerID()) + " " + stepNames[g.GetStep()] + ".")})
}

// markAnnounced records that the player has been told the current step.
func (it *Interpreter) markAnnounced() {
	it.announcedTurn, it.announcedStep = it.game.CurrentTurn(), it.game.GetStep()
}

// autoPass passes priority without asking when passing is the only thing
// to do, while moving to an attack the player asked for, or for the rest of
// a turn the player ended. Ending the turn stops when an opponent puts
// something on the stack, so the player can respond.
func (it *Interpreter) autoPass(d decision.Priority) bool {
	g := it.game
	if it.floating() != "" && it.endTurn != g.CurrentTurn() {
		return false
	}
	if len(d.Options) == 1 {
		return true
	}
	if it.endTurn == g.CurrentTurn() {
		if it.endAll || !slices.ContainsFunc(g.StackObjects(), func(obj *mage.StackObject) bool { return obj.Controller != it.me }) {
			return true
		}
		it.endTurn = -1
	}
	return it.attackTurn == g.CurrentTurn() && g.ActivePlayerObj().PlayerID() == it.me &&
		g.GetStep() < core.DeclareAttackers && len(g.StackObjects()) == 0
}

func (it *Interpreter) priorityPrompt() Message {
	g := it.game
	m := Message{Text(it.view.possessiveTitle(g.ActivePlayerObj().PlayerID()) + " " + stepNames[g.GetStep()] + ".")}
	if stack := g.StackObjects(); len(stack) > 0 {
		m = append(m, Text(" On the stack: "))
		m = append(m, it.view.stackItem(stack[len(stack)-1])...)
		m = append(m, Text("."))
	}
	return append(m, Text(" What do you do?"))
}

func (it *Interpreter) priorityOptions(d decision.Priority) []Message {
	lines := []Message{{Text("You can:")}}
	for _, opt := range d.Options {
		switch opt.Type {
		case interactive.ActionPlayLand:
			lines = append(lines, Message{indent, Text("play "), CardName(opt.CardName)})
		case interactive.ActionCastSpell:
			lines = append(lines, Message{indent, Text("cast "), CardName(opt.CardName), Text(", "), Cost(opt.ManaCost)})
		case interactive.ActionActivateAbility:
			if c, ok := it.abilityChoice(opt); ok {
				lines = append(lines, slices.Concat(Message{indent, Text("activate ")}, c.line))
			}
		}
	}
	if it.canPlanAttack() {
		lines = append(lines, Message{indent, Text("attack")})
	}
	lines = append(lines, Message{indent, Text("end turn")}, Message{indent, Text("end all")})
	return append(lines, Message{indent, Text("pass")})
}

// act carries out play, cast, tap, activate, or sacrifice with the named card.
func (it *Interpreter) act(d decision.Priority, verb, named string) (mage.PriorityAction, outcome) {
	var opts []interactive.ActionOption
	var choices []choice
	for _, opt := range d.Options {
		var c choice
		var ok bool
		switch opt.Type {
		case interactive.ActionPlayLand:
			c, ok = it.handChoice(opt.CardID), verb == "play"
		case interactive.ActionCastSpell:
			c, ok = it.handChoice(opt.CardID), verb == "play" || verb == "cast"
		case interactive.ActionActivateAbility:
			c, ok = it.abilityChoice(opt)
			ok = ok && it.abilityFits(opt, verb)
		}
		if ok {
			opts = append(opts, opt)
			choices = append(choices, c)
		}
	}
	var sources []*mage.Permanent
	color := core.Colorless
	if verb == "tap" {
		if name, colorName, ok := strings.Cut(strings.ToLower(named), " for "); ok {
			if c, known := colorWords[normalize(colorName)]; known {
				named, color = name, c
			}
		}
		for _, perm := range it.manaSources() {
			sources = append(sources, perm)
			choices = append(choices, it.manaChoice(perm))
		}
	}
	if named == "" {
		line, ok := it.ask(Message{Text(strings.ToUpper(verb[:1]) + verb[1:] + " what?")}, func() []Message { return listChoices(choices) })
		if !ok {
			return mage.PriorityAction{}, quit
		}
		named = line
	}
	i, o := it.pick(named, choices, all(choices))
	switch o {
	case unmatched:
		it.say("You can't %s %q now.", verb, named)
		return mage.PriorityAction{}, unmatched
	case answered:
	default:
		return mage.PriorityAction{}, o
	}
	if i >= len(opts) {
		return mage.PriorityAction{}, it.tapForMana(sources[i-len(opts)], color)
	}
	opt := opts[i]
	switch opt.Type {
	case interactive.ActionPlayLand:
		return mage.PriorityAction{Type: mage.PriorityPlayLand, CardID: opt.CardID}, answered
	case interactive.ActionCastSpell:
		return it.announceSpell(opt)
	}
	return it.announceAbility(opt)
}

func listChoices(choices []choice) []Message {
	lines := make([]Message, 0, 1+len(choices))
	lines = append(lines, Message{Text("You can name:")})
	for _, c := range choices {
		lines = append(lines, slices.Concat(Message{indent}, c.line))
	}
	return lines
}

func (it *Interpreter) handChoice(id uuid.UUID) choice {
	for _, card := range it.game.GetPlayer(it.me).Hand() {
		if card.ID() == id {
			return choice{names: []string{card.Name()}, line: cardLine(card)}
		}
	}
	return choice{names: []string{"?"}, line: Message{Text("?")}}
}

func (it *Interpreter) ability(opt interactive.ActionOption) (*mage.Permanent, mage.ActivatedAbility, bool) {
	perm := it.game.FindPermanent(opt.PermanentID)
	if perm == nil || opt.AbilityIndex >= len(perm.RuntimeAbilities) {
		return nil, nil, false
	}
	aa, ok := mage.UnwrapAbility(perm.RuntimeAbilities[opt.AbilityIndex]).(mage.ActivatedAbility)
	return perm, aa, ok
}

// abilityChoice names an ability by its permanent and describes it by the
// permanent's state and the ability's cost and effect.
func (it *Interpreter) abilityChoice(opt interactive.ActionOption) (choice, bool) {
	perm, aa, ok := it.ability(opt)
	if !ok {
		return choice{}, false
	}
	costs := make([]string, 0, len(aa.Costs()))
	for _, cost := range aa.Costs() {
		costs = append(costs, cost.Text())
	}
	var effects []string
	for _, e := range aa.Effects() {
		effects = append(effects, e.Text())
	}
	text := strings.ReplaceAll(strings.Join(costs, ", "), "~", perm.Name()) + ": " + strings.Join(effects, ", ")
	line := slices.Concat(it.view.permanentLine(perm), Message{Text(": "), Rules(text)})
	return choice{names: []string{it.view.permanentName(perm)}, line: line, owner: perm.ControllerID()}, true
}

func (it *Interpreter) abilityFits(opt interactive.ActionOption, verb string) bool {
	_, aa, ok := it.ability(opt)
	if !ok {
		return false
	}
	switch verb {
	case "tap":
		return slices.ContainsFunc(aa.Costs(), func(c mage.Cost) bool { return c.Text() == "{T}" })
	case "sacrifice":
		return slices.ContainsFunc(aa.Costs(), func(c mage.Cost) bool { return strings.HasPrefix(c.Text(), "Sacrifice") })
	}
	return verb == "activate" || verb == "use"
}

// announceSpell asks for the spell's X, mode, and targets.
func (it *Interpreter) announceSpell(opt interactive.ActionOption) (mage.PriorityAction, outcome) {
	var card *mage.Card
	for _, c := range it.game.GetPlayer(it.me).Hand() {
		if c.ID() == opt.CardID {
			card = c
		}
	}
	if card == nil {
		return mage.PriorityAction{}, unmatched
	}
	choices := mage.SpellChoices{}
	if opt.NeedsX {
		x, o := it.askNumber(about(card.Name(), fmt.Sprintf("X is how much? 0 to %d.", opt.MaxXValue)), 0, opt.MaxXValue)
		if o != answered {
			return mage.PriorityAction{}, o
		}
		choices.XValue = x
	}
	if modes := card.Modes(); len(modes) > 0 {
		mode, o := it.chooseFromList(card.Name()+": choose a mode.", modes)
		if o != answered {
			return mage.PriorityAction{}, o
		}
		choices.Mode = &mode
	}
	for _, spec := range card.CastTargets() {
		candidates := mage.PossibleTargets(spec, it.me, card, it.game, mage.TargetingContext{X: choices.XValue, XSpecified: true})
		lo, hi := mage.TargetBounds(spec, choices.XValue)
		ids, o := it.chooseTargets(card.Name(), candidates, lo, hi)
		if o != answered {
			return mage.PriorityAction{}, o
		}
		choices.TargetGroups = append(choices.TargetGroups, ids)
	}
	return mage.PriorityAction{Type: mage.PriorityCastSpell, CardID: card.ID(), Choices: &choices}, answered
}

// announceAbility asks for an activated ability's targets.
func (it *Interpreter) announceAbility(opt interactive.ActionOption) (mage.PriorityAction, outcome) {
	action := mage.PriorityAction{Type: mage.PriorityActivateAbility, PermanentID: opt.PermanentID, AbilityIdx: opt.AbilityIndex}
	perm, aa, ok := it.ability(opt)
	if !ok {
		return action, unmatched
	}
	specs := aa.Targets()
	if len(specs) == 0 || mage.ForcedActivationTargets(perm.ControllerID(), perm.Card, specs, it.game) != nil {
		return action, answered
	}
	choices := mage.SpellChoices{}
	for _, spec := range specs {
		candidates := mage.PossibleTargets(spec, it.me, perm.Card, it.game, mage.TargetingContext{})
		lo, hi := mage.TargetBounds(spec, 0)
		ids, o := it.chooseTargets(perm.Name(), candidates, lo, hi)
		if o != answered {
			return action, o
		}
		choices.TargetGroups = append(choices.TargetGroups, ids)
	}
	action.Choices = &choices
	return action, answered
}

// targetChoice describes a possible target: a permanent, a player, a spell
// or ability on the stack, or a card.
func (it *Interpreter) targetChoice(id uuid.UUID) choice {
	g := it.game
	if perm := g.FindPermanent(id); perm != nil {
		return choice{names: []string{it.view.permanentName(perm)}, line: it.view.permanentLine(perm), owner: perm.ControllerID()}
	}
	if p := g.GetPlayer(id); p != nil {
		if id == it.me {
			return choice{names: []string{"you", "me", "myself"}, line: Message{Text("you")}}
		}
		return choice{names: []string{p.Name(), "opponent", "them"}, line: Message{Text(p.Name())}}
	}
	line := it.view.Object(id)
	name := "?"
	if len(line) > 0 {
		name = Screen.Render(line[:1])
	}
	return choice{names: []string{name}, line: line}
}

// chooseTargets asks for between lo and hi targets among candidates. A
// required target with only one candidate is chosen without asking.
func (it *Interpreter) chooseTargets(source string, candidates []uuid.UUID, lo, hi int) ([]uuid.UUID, outcome) {
	if hi <= 0 || len(candidates) == 0 {
		return nil, answered
	}
	choices := make([]choice, len(candidates))
	for i, id := range candidates {
		choices[i] = it.targetChoice(id)
	}
	if lo >= len(candidates) {
		it.tell(slices.Concat(about(source, "targets "), joinLines(choices, all(choices)), Message{Text(".")}))
		return candidates, answered
	}
	var prompt string
	switch {
	case lo == 1 && hi == 1:
		prompt = "choose a target."
	case lo == 0 && hi == 1:
		prompt = "choose a target, or say none."
	case lo == hi:
		prompt = fmt.Sprintf("choose %d targets.", hi)
	default:
		prompt = fmt.Sprintf("choose %d to %d targets.", lo, hi)
	}
	picked, o := it.chooseSeveral(about(source, prompt), choices, lo, hi, "target", false)
	ids := make([]uuid.UUID, len(picked))
	for i, c := range picked {
		ids[i] = candidates[c]
	}
	return ids, o
}

// about prefixes a question with the card it's about ("Lightning Bolt: choose a
// target."), or capitalizes it when there is no card.
func about(card, question string) Message {
	if card == "" {
		return Message{Text(strings.ToUpper(question[:1]) + question[1:])}
	}
	return Message{CardName(card), Text(": " + question)}
}

func joinLines(choices []choice, idx []int) Message {
	names := make([]string, len(idx))
	for i, c := range idx {
		names[i] = choices[c].names[0]
	}
	return joinNames(names)
}

// chooseSeveral asks for between lo and hi distinct choices, one at a time,
// by name or by their number in the list. When listed is set, the list is
// shown with the first question; otherwise "options" shows it.
func (it *Interpreter) chooseSeveral(prompt Message, choices []choice, lo, hi int, noun string, listed bool) ([]int, outcome) {
	defer it.withHint(fmt.Sprintf("You're choosing %ss. Name one, or say its number from options. Say done when you have enough, or cancel to go back.", noun))()
	var picked []int
	remaining := all(choices)
	options := func() []Message { return numbered(choices, remaining) }
	if listed {
		it.tell(options()...)
	}
	for len(picked) < hi && len(remaining) > 0 {
		line, ok := it.ask(prompt, options)
		if !ok {
			return nil, quit
		}
		switch {
		case isAny(line, "cancel", "never mind"):
			return nil, cancelled
		case isAny(line, "done", "pass", "none", "no more", "that's all", "nothing"):
			if len(picked) >= lo {
				return picked, answered
			}
			it.say("Choose at least %d.", lo)
			continue
		}
		var i int
		var o outcome
		if n, ok := parseNumber(line); ok && n >= 1 && n <= len(choices) {
			if slices.Contains(remaining, n-1) {
				i, o = n-1, answered
			} else {
				it.say("Number %d is already chosen.", n)
				continue
			}
		} else {
			i, o = it.pick(line, choices, remaining)
		}
		switch o {
		case unmatched:
			it.say("%q isn't a %s you can choose.", line, noun)
			continue
		case cancelled:
			continue
		case quit:
			return nil, quit
		case answered:
		}
		picked = append(picked, i)
		remaining = slices.DeleteFunc(remaining, func(r int) bool { return r == i })
		prompt = Message{Text("Okay. What else?")}
	}
	return picked, answered
}

// numbered lists the choices in idx, each with its number among all choices.
func numbered(choices []choice, idx []int) []Message {
	lines := make([]Message, 0, len(idx))
	for _, i := range idx {
		lines = append(lines, slices.Concat(Message{indent, Text(fmt.Sprintf("%d. ", i+1))}, choices[i].line))
	}
	return lines
}

// sentence turns an engine reason such as "discard to hand size" into a
// sentence followed by a space, or "" when there is no reason.
func sentence(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return ""
	}
	reason = strings.ToUpper(reason[:1]) + reason[1:]
	if !strings.ContainsAny(reason[len(reason)-1:], ".?!") {
		reason += "."
	}
	return reason + " "
}

func pickFrom(choices []choice, idx []int) []choice {
	out := make([]choice, len(idx))
	for i, c := range idx {
		out[i] = choices[c]
	}
	return out
}

func (it *Interpreter) canPlanAttack() bool {
	g := it.game
	if g.ActivePlayerObj().PlayerID() != it.me || g.GetStep() >= core.DeclareAttackers {
		return false
	}
	return slices.ContainsFunc(g.AllBattlefield(), func(perm *mage.Permanent) bool {
		return perm.ControllerID() == it.me && perm.CanDeclareAsAttacker(g)
	})
}

// planAttack passes priority until attackers are declared. Names after
// "with" are chosen as attackers when the time comes.
func (it *Interpreter) planAttack(_ decision.Priority, rest string) bool {
	if !it.canPlanAttack() {
		switch g := it.game; {
		case g.ActivePlayerObj().PlayerID() != it.me:
			it.say("You can attack on your turn.")
		case g.GetStep() >= core.DeclareAttackers:
			it.say("Attackers have already been declared this turn.")
		default:
			it.say("None of your creatures can attack.")
		}
		return false
	}
	it.attackTurn = it.game.CurrentTurn()
	it.attackNames = nil
	if named, ok := strings.CutPrefix(strings.ToLower(rest), "with "); ok {
		for name := range strings.SplitSeq(strings.ReplaceAll(named, " and ", ","), ",") {
			if name = strings.TrimSpace(name); name != "" {
				it.attackNames = append(it.attackNames, name)
			}
		}
	}
	return true
}

func (it *Interpreter) declareAttackers(d decision.DeclareAttackers) (decision.Answer, outcome) {
	defer it.withHint("You're declaring attackers. Name a creature to add it to the attack, or say done to finish, all to attack with everything, cancel for no attack, or end to skip combat and end your turn.")()
	if it.endTurn == it.game.CurrentTurn() {
		return decision.Answer{}, answered
	}
	named := it.attackNames
	it.attackTurn, it.attackNames = -1, nil
	choices := make([]choice, len(d.Eligible))
	for i, perm := range d.Eligible {
		choices[i] = choice{names: []string{it.view.permanentName(perm)}, line: it.view.permanentLine(perm)}
	}
	var picked []int
	remaining := all(choices)
	add := func(line string) outcome {
		i, o := it.pick(line, choices, remaining)
		switch o {
		case unmatched:
			if len(matchNames(line, choices, all(choices))) > 0 {
				it.say("That's already attacking.")
			} else {
				it.say("%q can't attack.", line)
			}
		case answered:
			picked = append(picked, i)
			remaining = slices.DeleteFunc(remaining, func(r int) bool { return r == i })
		case cancelled, quit:
		}
		return o
	}
	for _, name := range named {
		if add(name) == quit {
			return decision.Answer{}, quit
		}
	}
	prompt := Message{Text("Attack with what?")}
	if len(picked) > 0 {
		prompt = Message{Text("Okay. What else?")}
	}
loop:
	for {
		line, ok := it.ask(prompt, func() []Message { return listChoices(pickFrom(choices, remaining)) })
		if !ok {
			return decision.Answer{}, quit
		}
		if rest, ok := cutWord(line, "attack"); ok {
			rest, _ = cutWord(rest, "with")
			for name := range strings.SplitSeq(strings.ReplaceAll(rest, " and ", ","), ",") {
				if name = strings.TrimSpace(name); name != "" && add(name) == quit {
					return decision.Answer{}, quit
				}
			}
			if len(picked) > 0 {
				prompt = Message{Text("Okay. What else?")}
			}
			continue
		}
		switch {
		case isAny(line, "done", "go", "pass", "that's all", "finish", "finished"):
			break loop
		case isAny(line, endTurnWords...):
			it.startEnding(line)
			it.say("Okay. No creatures are attacking.")
			return decision.Answer{}, answered
		case isAny(line, "cancel", "none", "no", "nothing", "never mind"):
			it.say("Okay. No creatures are attacking.")
			return decision.Answer{}, answered
		case isAny(line, "all", "everything", "all of them", "everyone"):
			picked = append(picked, remaining...)
			remaining = nil
			break loop
		}
		if isCommand(line) {
			it.say("You're choosing attackers now. Name a creature, or say done.")
			continue
		}
		if add(line) == quit {
			return decision.Answer{}, quit
		}
		if len(picked) > 0 {
			prompt = Message{Text("Okay. What else?")}
		}
	}
	ids := make([]uuid.UUID, len(picked))
	for i, c := range picked {
		ids[i] = d.Eligible[c].ID()
	}
	if len(ids) == 0 {
		it.say("No creatures are attacking.")
	} else {
		verb := " is attacking."
		if len(ids) > 1 {
			verb = " are attacking."
		}
		it.tell(slices.Concat(joinLines(choices, picked), Message{Text(verb)}))
	}
	return decision.Answer{IDs: ids}, answered
}

func (it *Interpreter) declareBlockers(d decision.DeclareBlockers) (decision.Answer, outcome) {
	defer it.withHint("You're declaring blockers. Name a creature to block with it, or say done to finish, cancel for no blocks, or end to finish and end the turn.")()
	g := it.game
	attackers := make([]choice, len(d.Attackers))
	attackerNames := make([]string, len(d.Attackers))
	for i, perm := range d.Attackers {
		attackers[i] = choice{names: []string{it.view.permanentName(perm)}, line: it.view.permanentLine(perm)}
		attackerNames[i] = attackers[i].names[0]
	}
	blockers := make([]choice, len(d.Eligible))
	for i, perm := range d.Eligible {
		blockers[i] = choice{names: []string{it.view.permanentName(perm)}, line: it.view.permanentLine(perm)}
	}
	if it.narrator == nil {
		it.tell(slices.Concat(Message{Text(it.view.name(g.ActivePlayerObj().PlayerID()) + " attacks with ")}, joinNames(attackerNames), Message{Text(".")}))
	}
	var blocks []mage.BlockAssignment
	free := all(blockers)
	prompt := Message{Text("Which creature blocks?")}
	for {
		line, ok := it.ask(prompt, func() []Message { return listChoices(pickFrom(blockers, free)) })
		if !ok {
			return decision.Answer{}, quit
		}
		switch {
		case isAny(line, "done", "pass", "that's all", "finish", "finished"):
			return decision.Answer{Blocks: blocks}, answered
		case isAny(line, endTurnWords...):
			it.startEnding(line)
			return decision.Answer{Blocks: blocks}, answered
		case isAny(line, "cancel", "none", "no", "no blocks", "nothing", "never mind"):
			it.say("Okay. No blocks.")
			return decision.Answer{}, answered
		}
		if isCommand(line) {
			it.say("You're choosing blockers now. Name a creature, or say done.")
			continue
		}
		b, o := it.pick(line, blockers, free)
		switch o {
		case unmatched:
			if len(matchNames(line, blockers, all(blockers))) > 0 {
				it.say("That's already blocking.")
			} else {
				it.say("%q can't block.", line)
			}
			continue
		case cancelled:
			continue
		case quit:
			return decision.Answer{}, quit
		case answered:
		}
		blocker := d.Eligible[b]
		var canBlock []int
		for i, attacker := range d.Attackers {
			if mage.CanBlock(blocker, attacker, g) && !mage.HasLandwalkEvasion(attacker, it.me, g) {
				canBlock = append(canBlock, i)
			}
		}
		if len(canBlock) == 0 {
			it.tell(Message{CardName(blocker.Name()), Text(" can't block any of the attackers.")})
			continue
		}
		a := canBlock[0]
		if len(canBlock) > 1 {
			for {
				target, ok := it.ask(Message{Text("Blocking what?")}, func() []Message { return listChoices(pickFrom(attackers, canBlock)) })
				if !ok {
					return decision.Answer{}, quit
				}
				if isAny(target, "cancel", "never mind") {
					a = -1
					break
				}
				var o outcome
				if a, o = it.pick(target, attackers, canBlock); o == answered {
					break
				} else if o == quit {
					return decision.Answer{}, quit
				}
				it.tell(Message{CardName(blocker.Name()), Text(fmt.Sprintf(" can't block %q.", target))})
			}
			if a < 0 {
				continue
			}
		}
		blocks = append(blocks, mage.BlockAssignment{BlockerID: blocker.ID(), AttackerID: d.Attackers[a].ID()})
		free = slices.DeleteFunc(free, func(r int) bool { return r == b })
		it.tell(Message{CardName(blockers[b].names[0]), Text(" blocks "), CardName(attackers[a].names[0]), Text(".")})
		prompt = Message{Text("Okay. What else blocks?")}
	}
}

// assignCombatDamage asks how much damage each blocker gets, in the order
// listed; the last blocker gets what remains.
func (it *Interpreter) assignCombatDamage(d decision.AssignCombatDamage) (decision.Answer, outcome) {
	ids := make([]uuid.UUID, len(d.Blockers))
	for i, b := range d.Blockers {
		ids[i] = b.ID()
	}
	it.tell(Message{CardName(d.Attacker.Name()), Text(fmt.Sprintf(" assigns %d combat damage.", d.Power))})
	damage, o := it.divide("", ids, d.Power)
	return decision.Answer{IDs: ids, Damage: damage}, o
}

// divide asks how much of total each object gets; the last gets the rest.
func (it *Interpreter) divide(reason string, ids []uuid.UUID, total int) (map[uuid.UUID]int, outcome) {
	if reason != "" {
		it.say("%s", strings.TrimSpace(sentence(reason)))
	}
	damage := map[uuid.UUID]int{}
	left := total
	for i, id := range ids {
		if i == len(ids)-1 || left == 0 {
			damage[id] = left
			left = 0
			continue
		}
		name := Screen.Render(it.targetChoice(id).line[:1])
		n, o := it.askNumber(Message{Text(fmt.Sprintf("How much to %s? 0 to %d.", name, left))}, 0, left)
		if o != answered {
			return nil, o
		}
		damage[id] = n
		left -= n
	}
	return damage, answered
}

func (it *Interpreter) choosePermanent(d decision.ChoosePermanent) (decision.Answer, outcome) {
	choices := make([]choice, len(d.Candidates))
	for i, perm := range d.Candidates {
		choices[i] = choice{names: []string{it.view.permanentName(perm)}, line: it.view.permanentLine(perm), owner: perm.ControllerID()}
	}
	picked, o := it.chooseSeveral(Message{Text(sentence(d.Reason) + "Choose a permanent.")}, choices, 1, 1, "permanent", true)
	if o != answered || len(picked) == 0 {
		return decision.Answer{}, o
	}
	return decision.Answer{IDs: []uuid.UUID{d.Candidates[picked[0]].ID()}}, answered
}

func (it *Interpreter) chooseCards(d decision.ChooseCards) ([]uuid.UUID, outcome) {
	choices := make([]choice, len(d.Candidates))
	for i, card := range d.Candidates {
		choices[i] = choice{names: []string{card.Name()}, line: cardLine(card)}
	}
	var prompt string
	switch {
	case d.Min == d.Max && d.Max == 1:
		prompt = "Choose a card."
	case d.Min == d.Max:
		prompt = fmt.Sprintf("Choose %d cards.", d.Max)
	default:
		prompt = fmt.Sprintf("Choose up to %d cards, then say done.", d.Max)
	}
	picked, o := it.chooseSeveral(Message{Text(sentence(d.Reason) + prompt)}, choices, d.Min, d.Max, "card", true)
	ids := make([]uuid.UUID, len(picked))
	for i, c := range picked {
		ids[i] = d.Candidates[c].ID()
	}
	return ids, o
}

// chooseFromList asks for one of a short list of options, by number or by
// its words.
func (it *Interpreter) chooseFromList(question string, options []string) (int, outcome) {
	lines := make([]Message, 0, 1+len(options))
	lines = append(lines, Message{Text(strings.TrimSpace(question))})
	choices := make([]choice, len(options))
	for i, option := range options {
		lines = append(lines, Message{indent, Text(fmt.Sprintf("%d. ", i+1)), Rules(option)})
		choices[i] = choice{names: []string{option}, line: Message{Rules(option)}}
	}
	it.tell(lines...)
	for {
		line, ok := it.ask(Message{Text("Which one?")}, func() []Message { return lines })
		if !ok {
			return 0, quit
		}
		if n, ok := parseNumber(line); ok && n >= 1 && n <= len(options) {
			return n - 1, answered
		}
		if matches := matchNames(line, choices, all(choices)); len(matches) == 1 {
			return matches[0], answered
		}
		it.say("Say a number from 1 to %d.", len(options))
	}
}

var colorWords = map[string]core.Color{
	"white": core.White, "blue": core.Blue, "black": core.Black, "red": core.Red, "green": core.Green,
}

func (it *Interpreter) chooseColor(reason string) (core.Color, outcome) {
	for {
		line, ok := it.ask(Message{Text(sentence(reason) + "Choose a color: white, blue, black, red, or green.")}, nil)
		if !ok {
			return core.White, quit
		}
		if c, ok := colorWords[normalize(line)]; ok {
			return c, answered
		}
		it.say("Say white, blue, black, red, or green.")
	}
}

func (it *Interpreter) askNumber(prompt Message, lo, hi int) (int, outcome) {
	if lo == hi {
		return lo, answered
	}
	for {
		line, ok := it.ask(prompt, nil)
		if !ok {
			return lo, quit
		}
		if isAny(line, "cancel", "never mind") {
			return lo, cancelled
		}
		if n, ok := parseNumber(line); ok && n >= lo && n <= hi {
			return n, answered
		}
		it.say("Say a number from %d to %d.", lo, hi)
	}
}

func (it *Interpreter) askYesNo(question string) (bool, outcome) {
	for {
		line, ok := it.ask(Message{Rules(strings.TrimSpace(question)), Text(" Yes or no?")}, nil)
		if !ok {
			return false, quit
		}
		switch {
		case isAny(line, "yes", "y", "yeah", "yep", "sure", "ok", "okay"):
			return true, answered
		case isAny(line, "no", "n", "nope", "no thanks"):
			return false, answered
		}
		it.say("Say yes or no.")
	}
}

// arrangeTop asks, card by card, whether each stays on top, then the order
// of the cards kept.
func (it *Interpreter) arrangeTop(d decision.ArrangeTop) (decision.Answer, outcome) {
	away := "the bottom"
	if d.Surveil {
		away = "your graveyard"
	}
	var a decision.Answer
	var kept []*mage.Card
	for _, card := range d.Cards {
		for {
			line, ok := it.ask(Message{CardName(card.Name()), Text(": keep it on top, or put it on " + away + "?")}, nil)
			if !ok {
				return a, quit
			}
			lower := normalize(line)
			if strings.Contains(lower, "top") || lower == "keep" {
				kept = append(kept, card)
				break
			}
			if strings.Contains(lower, "bottom") || strings.Contains(lower, "graveyard") {
				a.Moved = append(a.Moved, card.ID())
				break
			}
			it.say("Say top or %s.", strings.TrimPrefix(away, "the "))
		}
	}
	choices := make([]choice, len(kept))
	for i, card := range kept {
		choices[i] = choice{names: []string{card.Name()}, line: Message{CardName(card.Name())}}
	}
	remaining := all(choices)
	prompt := Message{Text("Which card goes on top?")}
	for len(remaining) > 1 {
		line, ok := it.ask(prompt, func() []Message { return numbered(choices, remaining) })
		if !ok {
			return a, quit
		}
		var i int
		var o outcome
		if n, ok := parseNumber(line); ok && slices.Contains(remaining, n-1) {
			i, o = n-1, answered
		} else {
			i, o = it.pick(line, choices, remaining)
		}
		if o == quit {
			return a, quit
		}
		if o != answered {
			it.say("Name one of the cards you're keeping on top.")
			continue
		}
		a.IDs = append(a.IDs, kept[i].ID())
		remaining = slices.DeleteFunc(remaining, func(r int) bool { return r == i })
		prompt = Message{Text("Which card goes next?")}
	}
	for _, i := range remaining {
		a.IDs = append(a.IDs, kept[i].ID())
	}
	return a, answered
}

// floating describes the mana in the player's pool, or "" if it's empty.
func (it *Interpreter) floating() string {
	return manaPool(it.game.GetPlayer(it.me).ManaPool())
}

// keepFloatingMana asks before passing priority with mana in the pool, which
// would be lost when the step ends. It reports true to keep priority.
func (it *Interpreter) keepFloatingMana() (bool, outcome) {
	f := it.floating()
	if f == "" {
		return false, answered
	}
	for {
		line, ok := it.ask(Message{Text(fmt.Sprintf("You have %s floating, and it empties when this step ends. Pass anyway? Yes or no.", f))}, nil)
		if !ok {
			return true, quit
		}
		switch {
		case isAny(line, "yes", "y", "yeah", "sure", "ok", "okay", "pass"):
			return false, answered
		case isAny(line, "no", "n", "nope", "cancel", "never mind"):
			return true, answered
		}
		it.say("Say yes or no.")
	}
}

// manaSources lists the untapped permanents the player controls that have
// mana abilities.
func (it *Interpreter) manaSources() []*mage.Permanent {
	var sources []*mage.Permanent
	for _, perm := range it.game.AllBattlefield() {
		if perm.ControllerID() == it.me && !perm.Tapped && len(it.productions(perm)) > 0 {
			sources = append(sources, perm)
		}
	}
	return sources
}

func (it *Interpreter) productions(perm *mage.Permanent) []mage.ManaProduction {
	var out []mage.ManaProduction
	for _, a := range perm.RuntimeAbilities {
		if producer, ok := mage.UnwrapAbility(a).(mage.ManaProducer); ok {
			out = append(out, producer.ManaProfile(it.game, perm.ID()).Productions...)
		}
	}
	return out
}

func (it *Interpreter) manaChoice(perm *mage.Permanent) choice {
	var adds []string
	for _, p := range it.productions(perm) {
		if p.Color == core.AnyColor {
			adds = append(adds, fmt.Sprintf("%d mana of any color", p.Amount))
		} else {
			adds = append(adds, fmt.Sprintf("%d %s", p.Amount, strings.ToLower(p.Color.String())))
		}
	}
	line := slices.Concat(it.view.permanentLine(perm), Message{Text(": add " + strings.Join(slices.Compact(adds), " or "))})
	return choice{names: []string{it.view.permanentName(perm)}, line: line}
}

// tapForMana activates a permanent's mana ability, asking for a color when
// it could make more than one. Mana abilities don't use the stack, so the
// player keeps priority (CR 605.3a).
func (it *Interpreter) tapForMana(perm *mage.Permanent, color core.Color) outcome {
	if color == core.Colorless {
		var colors []string
		for _, p := range it.productions(perm) {
			if p.Color == core.AnyColor {
				colors = []string{"white", "blue", "black", "red", "green"}
				break
			}
			if name := strings.ToLower(p.Color.String()); !slices.Contains(colors, name) {
				colors = append(colors, name)
			}
		}
		if len(colors) > 1 {
			i, o := it.chooseFromList(perm.Name()+" can add "+strings.Join(colors, " or ")+".", colors)
			if o != answered {
				return o
			}
			color = colorWords[colors[i]]
		}
	}
	pool := it.game.GetPlayer(it.me).ManaPool()
	before := map[core.Color]int{}
	for _, c := range manaColors {
		before[c] = pool.Count(c)
	}
	if err := it.game.TapForManaWithColor(it.me, perm.ID(), color); err != nil {
		it.tell(Message{Text("You can't tap "), CardName(perm.Name()), Text(fmt.Sprintf(" for mana: %v.", err))})
		return handled
	}
	var added []string
	for _, c := range manaColors {
		if n := pool.Count(c) - before[c]; n > 0 {
			added = append(added, fmt.Sprintf("%d %s", n, strings.ToLower(c.String())))
		}
	}
	it.say("You add %s. Your mana pool: %s.", list(added), it.floating())
	return handled
}

// read describes the card named, from anywhere the player can see.
func (it *Interpreter) read(named string) {
	if named == "" {
		it.say("Read what?")
		return
	}
	ids, choices := it.visibleObjects()
	matches := matchNames(named, choices, all(choices))
	if len(matches) == 0 {
		it.say("You can't see anything called %q.", named)
		return
	}
	first := choices[matches[0]].names[0]
	i, o := matches[0], answered
	if slices.ContainsFunc(matches, func(m int) bool { return choices[m].names[0] != first }) {
		i, o = it.which(named, choices, matches)
	}
	if o != answered {
		return
	}
	if lines, ok := it.view.Read(ids[i]); ok {
		it.tell(lines...)
	}
}

// visibleObjects lists everything the player can read: permanents, spells
// on the stack, their hand, graveyards, and visible exiled cards.
func (it *Interpreter) visibleObjects() ([]uuid.UUID, []choice) {
	g := it.game
	var ids []uuid.UUID
	var choices []choice
	add := func(id uuid.UUID, name string, line Message) {
		ids = append(ids, id)
		choices = append(choices, choice{names: []string{name}, line: line})
	}
	for _, perm := range g.AllBattlefield() {
		add(perm.ID(), it.view.permanentName(perm), it.view.permanentLine(perm))
	}
	for _, obj := range g.StackObjects() {
		if !obj.IsAbility && obj.Card != nil {
			add(obj.Card.ID(), obj.Card.Name(), it.view.stackItem(obj))
		}
	}
	for _, card := range g.GetPlayer(it.me).Hand() {
		add(card.ID(), card.Name(), Message{CardName(card.Name()), Text(", in your hand")})
	}
	for _, p := range g.AllPlayers() {
		for _, card := range p.Graveyard() {
			add(card.ID(), card.Name(), Message{CardName(card.Name()), Text(", in " + it.view.possessive(p.PlayerID()) + " graveyard")})
		}
	}
	for _, exiled := range g.GetExile() {
		if exiled.VisibleTo(it.me) {
			add(exiled.Card.ID(), exiled.Card.Name(), Message{CardName(exiled.Card.Name()), Text(", in exile")})
		}
	}
	return ids, choices
}

// show describes a zone: "show hand", "show their graveyard".
func (it *Interpreter) show(what string) {
	words := strings.Fields(normalize(what))
	player := it.me
	var zone []string
	for _, w := range words {
		switch w {
		case "my", "your", "mine":
		case "their", "theirs", "opponent's", "opponents", "opponent":
			player = it.opponent()
		default:
			if p := it.opponent(); strings.EqualFold(strings.TrimSuffix(w, "'s"), it.game.GetPlayer(p).Name()) {
				player = p
				continue
			}
			zone = append(zone, w)
		}
	}
	switch strings.Join(zone, " ") {
	case "", "state", "game", "summary":
		it.tell(it.view.Summary()...)
	case "hand":
		it.tell(it.view.Hand(player)...)
	case "battlefield", "board", "permanents", "side":
		it.tell(it.view.Battlefield(player)...)
	case "both", "cards":
		it.tell(slices.Concat(it.view.Battlefield(player), it.view.Hand(player))...)
	case "graveyard", "yard":
		it.tell(it.view.Graveyard(player)...)
	case "exile":
		it.tell(it.view.Exile(player)...)
	case "library", "deck":
		it.say("%s library: %s.", it.view.possessiveTitle(player), count(len(it.game.GetPlayer(player).Library()), "card"))
	case "stack":
		if len(it.game.StackObjects()) == 0 {
			it.say("The stack is empty.")
		} else {
			it.tell(it.view.Summary()...)
		}
	default:
		it.say("I can show your hand, battlefield, graveyard, exile, library, or the stack. 'cards' or 'both' for cards in hand and on battlefield. Add \"their\" for your opponent's.")
	}
}

func (it *Interpreter) opponent() uuid.UUID {
	for _, p := range it.game.AllPlayers() {
		if p.PlayerID() != it.me {
			return p.PlayerID()
		}
	}
	return it.me
}

// KeepHand asks whether the player keeps their opening hand. The player can
// read, show, and ask for help before answering. It reports false for ok when
// the player leaves the game.
func (it *Interpreter) KeepHand(g *mage.Game, me uuid.UUID) (keep, ok bool) {
	it.game, it.me = g, me
	it.view = For(g, me)
	defer it.withHint("Say yes to keep this hand, or no to shuffle it away and draw one card fewer. You can read any card in it first.")()
	hand := it.view.Hand(me)
	it.tell(append([]Message{{Text("Your opening hand:")}}, hand[1:]...)...)
	prompt := Message{Text(fmt.Sprintf("Keep this hand? It has %s. Say yes or no.", count(len(g.GetPlayer(me).Hand()), "card")))}
	for {
		line, ok := it.ask(prompt, func() []Message { return hand })
		if !ok {
			return false, false
		}
		switch {
		case isAny(line, "yes", "y", "keep", "keep it"):
			return true, true
		case isAny(line, "no", "n", "mulligan"):
			return false, true
		}
		it.say("Say yes to keep this hand, or no to shuffle it away and draw one card fewer.")
	}
}
