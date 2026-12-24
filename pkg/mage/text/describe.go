package text

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// View describes a game as one player sees it. It never reveals hidden
// information: cards in another player's hand or a library, face-down cards
// the viewer may not look at, and the identity of face-down permanents the
// viewer doesn't control.
type View struct {
	game   *mage.Game
	viewer uuid.UUID
}

// For returns the view of g for the player viewer.
func For(g *mage.Game, viewer uuid.UUID) View {
	return View{game: g, viewer: viewer}
}

const indent = Text("  ")

// Summary describes the turn, each player's public totals, the stack, and
// any combat in progress.
func (v View) Summary() []Message {
	g := v.game
	lines := []Message{{Text(fmt.Sprintf("Turn %d, %s turn, %s.",
		g.CurrentTurn(), v.possessive(g.ActivePlayerObj().PlayerID()), stepNames[g.GetStep()]))}}
	for _, p := range v.players() {
		lines = append(lines, Message{Text(v.playerTotals(p))})
	}
	if stack := g.StackObjects(); len(stack) > 0 {
		lines = append(lines, Message{Text("On the stack, top first:")})
		for i := len(stack) - 1; i >= 0; i-- {
			lines = append(lines, slices.Concat(Message{indent}, v.stackItem(stack[i])))
		}
	}
	if groups := g.CombatGroups(); len(groups) > 0 {
		lines = append(lines, Message{Text("Attacking:")})
		for _, group := range groups {
			lines = append(lines, slices.Concat(Message{indent}, v.combatGroup(group)))
		}
	}
	return lines
}

var stepNames = map[core.PhaseStep]string{
	core.Untap:             "untap step",
	core.Upkeep:            "upkeep",
	core.Draw:              "draw step",
	core.PrecombatMain:     "precombat main phase",
	core.BeginCombat:       "beginning of combat",
	core.DeclareAttackers:  "declare attackers step",
	core.DeclareBlockers:   "declare blockers step",
	core.FirstStrikeDamage: "first-strike damage step",
	core.CombatDamage:      "combat damage step",
	core.EndCombat:         "end of combat",
	core.PostcombatMain:    "postcombat main phase",
	core.EndStep:           "end step",
	core.Cleanup:           "cleanup step",
}

// players lists the viewer first, then the other players in seat order.
func (v View) players() []mage.Player {
	all := v.game.AllPlayers()
	players := make([]mage.Player, 0, len(all))
	for _, p := range all {
		if p.PlayerID() == v.viewer {
			players = append([]mage.Player{p}, players...)
		} else {
			players = append(players, p)
		}
	}
	return players
}

func (v View) playerTotals(p mage.Player) string {
	parts := []string{
		fmt.Sprintf("%d life", p.Life()),
		count(len(p.Hand()), "card") + " in hand",
		count(len(p.Library()), "card") + " in library",
	}
	if n := p.PoisonCounters(); n > 0 {
		parts = append(parts, count(n, "poison counter"))
	}
	if pool := manaPool(p.ManaPool()); pool != "" {
		parts = append(parts, "mana pool: "+pool)
	}
	return v.name(p.PlayerID()) + ": " + strings.Join(parts, ", ") + "."
}

var manaColors = []core.Color{core.White, core.Blue, core.Black, core.Red, core.Green, core.Colorless}

func manaPool(pool *mage.ManaPool) string {
	var items []string
	for _, c := range manaColors {
		if n := pool.Count(c); n > 0 {
			items = append(items, fmt.Sprintf("%d %s", n, strings.ToLower(c.String())))
		}
	}
	return list(items)
}

func (v View) stackItem(obj *mage.StackObject) Message {
	var m Message
	if obj.IsAbility {
		m = Message{Text("ability of "), CardName(v.sourceName(obj.SourceID))}
	} else {
		m = Message{CardName(obj.Card.Name())}
	}
	m = append(m, Text(", "+v.owned(obj.Controller)))
	if obj.Card != nil && obj.Card.ManaCost().HasX {
		m = append(m, Text(fmt.Sprintf(", X is %d", obj.XValue)))
	}
	if len(obj.Targets) > 0 {
		names := make([]string, len(obj.Targets))
		for i, id := range obj.Targets {
			names[i] = v.targetName(id)
		}
		m = append(m, Text(", targeting "+list(names)))
	}
	return m
}

func (v View) sourceName(id uuid.UUID) string {
	if perm := v.game.FindPermanent(id); perm != nil {
		return v.permanentName(perm)
	}
	for _, obj := range v.game.StackObjects() {
		if obj.Card != nil && (obj.Card.ID() == id || obj.ID == id) {
			return obj.Card.Name()
		}
	}
	if card, _, ok := v.visibleCard(id); ok {
		return card.Name()
	}
	return "an object that has left the battlefield"
}

func (v View) combatGroup(group *mage.CombatGroup) Message {
	m := Message{CardName(v.sourceName(group.AttackerID))}
	if v.game.GetStep() < core.DeclareBlockers {
		return m
	}
	if len(group.BlockerIDs) == 0 {
		return append(m, Text(", unblocked"))
	}
	names := make([]string, len(group.BlockerIDs))
	for i, id := range group.BlockerIDs {
		names[i] = v.sourceName(id)
	}
	return append(m, Text(", blocked by "+list(names)))
}

// Battlefield describes the permanents player controls, grouped into
// creatures, lands, and other permanents. Identical permanents share a line.
func (v View) Battlefield(player uuid.UUID) []Message {
	var creatures, lands, others []Message
	for _, perm := range v.game.AllBattlefield() {
		if perm.ControllerID() != player {
			continue
		}
		line := v.permanentLine(perm)
		switch {
		case perm.HasType(core.TypeCreature):
			creatures = append(creatures, line)
		case perm.HasType(core.TypeLand):
			lands = append(lands, line)
		default:
			others = append(others, line)
		}
	}
	if len(creatures)+len(lands)+len(others) == 0 {
		return []Message{{Text(v.possessiveTitle(player) + " battlefield is empty.")}}
	}
	lines := []Message{{Text(v.possessiveTitle(player) + " battlefield:")}}
	for _, section := range []struct {
		title string
		lines []Message
	}{{"Creatures:", creatures}, {"Lands:", lands}, {"Other:", others}} {
		if len(section.lines) == 0 {
			continue
		}
		lines = append(lines, Message{Text(section.title)})
		for _, line := range mergeCopies(section.lines) {
			lines = append(lines, slices.Concat(Message{indent}, line))
		}
	}
	return lines
}

// mergeCopies collapses identical lines into one line with a Copies count,
// keeping the order in which each line first appears.
func mergeCopies(lines []Message) []Message {
	counts := map[string]int{}
	var keys []string
	first := map[string]Message{}
	for _, line := range lines {
		key := fmt.Sprintf("%#v", line)
		if counts[key] == 0 {
			keys = append(keys, key)
			first[key] = line
		}
		counts[key]++
	}
	merged := make([]Message, 0, len(keys))
	for _, key := range keys {
		merged = append(merged, withCopies(first[key], counts[key]))
	}
	return merged
}

// withCopies puts a Copies count after the first part of m, its name.
func withCopies(m Message, n int) Message {
	if n < 2 || len(m) == 0 {
		return m
	}
	return slices.Concat(m[:1], Message{Copies(n)}, m[1:])
}

// joinNames lists names as one message, counting repeated names once.
func joinNames(names []string) Message {
	counts := map[string]int{}
	var order []string
	for _, name := range names {
		if counts[name] == 0 {
			order = append(order, name)
		}
		counts[name]++
	}
	var m Message
	for i, name := range order {
		switch {
		case i == 0:
		case i == len(order)-1 && len(order) == 2:
			m = append(m, Text(" and "))
		case i == len(order)-1:
			m = append(m, Text(", and "))
		default:
			m = append(m, Text(", "))
		}
		m = append(m, withCopies(Message{CardName(name)}, counts[name])...)
	}
	return m
}

// permanentLine is a permanent's name followed by its current state.
func (v View) permanentLine(perm *mage.Permanent) Message {
	m := Message{CardName(v.permanentName(perm))}
	for _, detail := range v.permanentState(perm) {
		m = append(m, Text(", "))
		m = append(m, detail...)
	}
	return m
}

func (v View) permanentName(perm *mage.Permanent) string {
	if perm.FaceDown && perm.ControllerID() != v.viewer {
		return "face-down permanent"
	}
	return perm.Name()
}

// permanentState lists what distinguishes a permanent beyond its name:
// power and toughness, status, combat role, damage, counters, and
// attachments.
func (v View) permanentState(perm *mage.Permanent) []Message {
	g := v.game
	var state []Message
	add := func(parts ...Part) { state = append(state, Message(parts)) }
	if perm.FaceDown && perm.ControllerID() == v.viewer {
		add(Text("face down"))
	}
	if perm.HasType(core.TypeCreature) {
		add(PT{Power: strconv.Itoa(perm.CurrentPower(g)), Toughness: strconv.Itoa(perm.CurrentToughness(g))})
	}
	if perm.IsToken {
		add(Text("token"))
	}
	if perm.Tapped {
		add(Text("tapped"))
	}
	if perm.PhasedOut {
		add(Text("phased out"))
	}
	if perm.HasType(core.TypeCreature) && perm.HasSummoningSickness() {
		add(Text("summoning sickness"))
	}
	if g.GetCombat().IsAttacking(perm.ID()) {
		add(Text("attacking"))
	}
	for _, group := range g.CombatGroups() {
		if slices.Contains(group.BlockerIDs, perm.ID()) {
			add(Text("blocking "), CardName(v.sourceName(group.AttackerID)))
		}
	}
	if perm.Damage > 0 {
		add(Text(fmt.Sprintf("%d damage", perm.Damage)))
	}
	for ct := range core.NumCounters {
		if n := perm.Counters[ct]; n > 0 {
			add(Counter{Kind: strings.ToLower(ct.String()), N: int(n)})
		}
	}
	var auras, equipment, others []string
	for _, id := range perm.Attachments {
		attached := g.FindPermanent(id)
		if attached == nil {
			continue
		}
		switch name := v.permanentName(attached); {
		case attached.HasSubType("Aura"):
			auras = append(auras, name)
		case attached.HasSubType("Equipment"):
			equipment = append(equipment, name)
		default:
			others = append(others, name)
		}
	}
	if len(auras) > 0 {
		add(slices.Concat(Message{Text("enchanted by ")}, joinNames(auras))...)
	}
	if len(equipment) > 0 {
		add(slices.Concat(Message{Text("equipped with ")}, joinNames(equipment))...)
	}
	if len(others) > 0 {
		add(slices.Concat(Message{Text("with ")}, joinNames(others), Message{Text(" attached")})...)
	}
	if perm.AttachedTo != uuid.Nil() {
		verb := "attached to "
		if perm.HasSubType("Aura") {
			verb = "enchanting "
		}
		add(Text(verb), CardName(v.targetName(perm.AttachedTo)))
	}
	return state
}

// Hand lists the cards in player's hand if the viewer may see them, or
// only how many there are.
func (v View) Hand(player uuid.UUID) []Message {
	p := v.game.GetPlayer(player)
	hand := p.Hand()
	if len(hand) == 0 {
		return []Message{{Text(v.possessiveTitle(player) + " hand is empty.")}}
	}
	if player != v.viewer {
		return []Message{{Text(fmt.Sprintf("%s hand: %s.", v.possessiveTitle(player), count(len(hand), "card")))}}
	}
	lines := []Message{{Text(v.possessiveTitle(player) + " hand:")}}
	for _, card := range hand {
		lines = append(lines, slices.Concat(Message{indent}, cardLine(card)))
	}
	return lines
}

// cardLine is a card's name, mana cost, types, and printed power and
// toughness, for cards that are not on the battlefield.
func cardLine(card *mage.Card) Message {
	m := Message{CardName(card.Name())}
	if !card.HasType(core.TypeLand) {
		m = append(m, Text(", "), Cost(card.ManaCost().String()))
	}
	m = append(m, Text(", "+typeWords(card)))
	if card.HasType(core.TypeCreature) {
		m = append(m, Text(", "), printedPT(card))
	}
	return m
}

var typeOrder = []core.CardType{
	core.TypeEnchantment, core.TypeArtifact, core.TypeLand, core.TypeCreature,
	core.TypePlaneswalker, core.TypeInstant, core.TypeSorcery,
}

func typeWords(card *mage.Card) string {
	var words []string
	for _, t := range typeOrder {
		if card.HasType(t) {
			words = append(words, strings.ToLower(t.String()))
		}
	}
	return strings.Join(words, " ")
}

func typeLine(card *mage.Card) string {
	var front []string
	for _, s := range card.SuperTypes() {
		front = append(front, s.String())
	}
	for _, t := range typeOrder {
		if card.HasType(t) {
			front = append(front, t.String())
		}
	}
	line := strings.Join(front, " ")
	if subs := card.SubTypes(); len(subs) > 0 {
		line += " — " + strings.Join(subs, " ")
	}
	return line
}

func printedPT(card *mage.Card) PT {
	power := strconv.Itoa(card.Power())
	if card.PowerIsStar() {
		power = "*"
	}
	toughness := strconv.Itoa(card.Toughness())
	if card.ToughnessIsStar() {
		toughness = "*"
	}
	return PT{Power: power, Toughness: toughness}
}

// Graveyard lists player's graveyard, top card first.
func (v View) Graveyard(player uuid.UUID) []Message {
	cards := v.game.GetPlayer(player).Graveyard()
	if len(cards) == 0 {
		return []Message{{Text(v.possessiveTitle(player) + " graveyard is empty.")}}
	}
	lines := []Message{{Text(v.possessiveTitle(player) + " graveyard, top first:")}}
	for i := len(cards) - 1; i >= 0; i-- {
		lines = append(lines, Message{indent, CardName(cards[i].Name())})
	}
	return lines
}

// Exile lists the exiled cards player owns. Face-down cards the viewer may
// not look at are described without their names.
func (v View) Exile(player uuid.UUID) []Message {
	var lines []Message
	for _, exiled := range v.game.GetExile() {
		if exiled.Card.Owner() != player {
			continue
		}
		switch {
		case !exiled.VisibleTo(v.viewer):
			lines = append(lines, Message{indent, Text("a face-down card")})
		case exiled.FaceDown:
			lines = append(lines, Message{indent, CardName(exiled.Card.Name()), Text(", face down")})
		default:
			lines = append(lines, Message{indent, CardName(exiled.Card.Name())})
		}
	}
	owner := "Exiled cards " + v.name(player) + " owns:"
	if player == v.viewer {
		owner = "Exiled cards you own:"
	}
	if len(lines) == 0 {
		return []Message{{Text(v.name(player) + " " + v.has(player) + " no exiled cards.")}}
	}
	return append([]Message{{Text(owner)}}, lines...)
}

// Object is a one-line description of a permanent, player, stack object, or
// visible card, used where the reader must tell objects apart.
func (v View) Object(id uuid.UUID) Message {
	g := v.game
	if perm := g.FindPermanent(id); perm != nil {
		return v.permanentLine(perm)
	}
	if p := g.GetPlayer(id); p != nil {
		return Message{Text(v.targetName(id))}
	}
	for _, obj := range g.StackObjects() {
		if obj.ID == id || (!obj.IsAbility && obj.Card != nil && obj.Card.ID() == id) {
			return v.stackItem(obj)
		}
	}
	if card, _, ok := v.visibleCard(id); ok {
		return Message{CardName(card.Name())}
	}
	return Message{Text("a hidden card")}
}

// Read describes a card in full: its Oracle text and printed
// characteristics, then where it is and its current state. It reports false
// if the viewer may not see the card.
func (v View) Read(id uuid.UUID) ([]Message, bool) {
	g := v.game
	if perm := g.FindPermanent(id); perm != nil {
		where := Message{Text("On " + v.possessive(perm.ControllerID()) + " battlefield")}
		if perm.FaceDown && perm.ControllerID() != v.viewer {
			return []Message{{Text("A face-down permanent.")}, append(where, Text("."))}, true
		}
		state := v.permanentState(perm)
		if len(state) == 0 {
			where = append(where, Text("."))
		} else {
			where = append(where, Text(": "))
			for i, detail := range state {
				if i > 0 {
					where = append(where, Text(", "))
				}
				where = append(where, detail...)
			}
		}
		return append(cardText(perm.Card), where), true
	}
	for _, obj := range g.StackObjects() {
		if !obj.IsAbility && obj.Card != nil && obj.Card.ID() == id {
			return append(cardText(obj.Card), slices.Concat(Message{Text("On the stack: ")}, v.stackItem(obj))), true
		}
	}
	card, where, ok := v.visibleCard(id)
	if !ok {
		return nil, false
	}
	return append(cardText(card), Message{Text(where)}), true
}

// visibleCard finds a card the viewer may see outside the battlefield and
// the stack, and says where it is.
func (v View) visibleCard(id uuid.UUID) (*mage.Card, string, bool) {
	g := v.game
	for _, p := range g.AllPlayers() {
		if p.PlayerID() == v.viewer {
			for _, card := range p.Hand() {
				if card.ID() == id {
					return card, "In your hand.", true
				}
			}
		}
		for _, card := range p.Graveyard() {
			if card.ID() == id {
				return card, "In " + v.possessive(p.PlayerID()) + " graveyard.", true
			}
		}
	}
	for _, exiled := range g.GetExile() {
		if exiled.Card.ID() == id && exiled.VisibleTo(v.viewer) {
			if exiled.FaceDown {
				return exiled.Card, "In exile, face down.", true
			}
			return exiled.Card, "In exile.", true
		}
	}
	return nil, "", false
}

// cardText returns the card's printed name, mana cost, type line, rules text,
// and power and toughness.
func cardText(card *mage.Card) []Message {
	first := Message{CardName(card.Name())}
	if !card.HasType(core.TypeLand) {
		first = append(first, Text(", "), Cost(card.ManaCost().String()))
	}
	lines := []Message{first, {Rules(typeLine(card))}}
	if oracle := card.OracleText(); oracle != "" {
		for line := range strings.SplitSeq(oracle, "\n") {
			lines = append(lines, Message{Rules(line)})
		}
	} else {
		for _, line := range abilityLines(card) {
			lines = append(lines, Message{Rules(line)})
		}
	}
	if card.HasType(core.TypeCreature) {
		lines = append(lines, Message{printedPT(card)})
	}
	return lines
}

// abilityLines builds rules text from the card's abilities when Oracle text is absent.
func abilityLines(card *mage.Card) []string {
	var keywords, lines []string
	for _, a := range card.Abilities() {
		unwrapped := mage.UnwrapAbility(a)
		if attr := mage.AbilityAttribute(unwrapped); attr != 0 {
			keywords = append(keywords, attr.String())
			continue
		}
		switch ab := unwrapped.(type) {
		case *mage.ProtectionAbility:
			if len(ab.FromColors) > 0 {
				cols := make([]string, len(ab.FromColors))
				for i, c := range ab.FromColors {
					cols[i] = strings.ToLower(c.String())
				}
				lines = append(lines, "Protection from "+list(cols))
			} else if t := strings.TrimSpace(ab.Filter.Text()); t != "" {
				lines = append(lines, "Protection from "+t)
			}
		case mage.ActivatedAbility:
			if ab.Type() == core.AbilitySpell {
				if modes := card.Modes(); len(modes) > 0 {
					lines = append(lines, "Choose one —")
					for _, m := range modes {
						lines = append(lines, "• "+m)
					}
					continue
				}
				if text := effectTexts(ab.Effects(), card.Name()); text != "" {
					lines = append(lines, text)
				}
				continue
			}
			costs := make([]string, 0, len(ab.Costs()))
			for _, c := range ab.Costs() {
				if t := strings.TrimSpace(c.Text()); t != "" {
					costs = append(costs, strings.ReplaceAll(t, "~", card.Name()))
				}
			}
			effects := effectTexts(ab.Effects(), card.Name())
			if len(costs) > 0 && effects != "" {
				lines = append(lines, strings.Join(costs, ", ")+": "+effects)
			} else if effects != "" {
				lines = append(lines, effects)
			}
		case mage.TriggeredAbility:
			if text := effectTexts(ab.Effects(), card.Name()); text != "" {
				lines = append(lines, text)
			}
		case *mage.StaticAbilityHolder:
			var parts []string
			for _, e := range ab.Effects {
				if t := strings.TrimSpace(e.Text()); t != "" {
					parts = append(parts, strings.ReplaceAll(t, "~", card.Name()))
				}
			}
			if len(parts) > 0 {
				lines = append(lines, strings.Join(parts, ", "))
			}
		}
	}
	if len(keywords) > 0 {
		lines = append([]string{strings.Join(keywords, ", ")}, lines...)
	}
	return lines
}

func effectTexts(effects []mage.Effect, cardName string) string {
	var parts []string
	for _, e := range effects {
		if t := strings.TrimSpace(e.Text()); t != "" {
			parts = append(parts, strings.ReplaceAll(t, "~", cardName))
		}
	}
	return strings.Join(parts, ", ")
}

// name is "You" for the viewer and the player's name otherwise.
func (v View) name(player uuid.UUID) string {
	if player == v.viewer {
		return "You"
	}
	return v.game.GetPlayer(player).Name()
}

func (v View) has(player uuid.UUID) string {
	if player == v.viewer {
		return "have"
	}
	return "has"
}

// targetName names a permanent or a player, "you" for the viewer.
func (v View) targetName(id uuid.UUID) string {
	if id == v.viewer {
		return "you"
	}
	if p := v.game.GetPlayer(id); p != nil {
		return p.Name()
	}
	return v.sourceName(id)
}

// possessive is "your" for the viewer and "Name's" otherwise.
func (v View) possessive(player uuid.UUID) string {
	if player == v.viewer {
		return "your"
	}
	return v.game.GetPlayer(player).Name() + "'s"
}

func (v View) possessiveTitle(player uuid.UUID) string {
	s := v.possessive(player)
	return strings.ToUpper(s[:1]) + s[1:]
}

// owned is "yours" for the viewer and "Name's" otherwise.
func (v View) owned(player uuid.UUID) string {
	if player == v.viewer {
		return "yours"
	}
	return v.possessive(player)
}

func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
