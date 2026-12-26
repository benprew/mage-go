package text

import (
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// Narrator tells one player what happens in a game as it happens: spells
// cast, damage dealt, creatures dying, attacks and blocks, cards drawn. It
// never reveals what the player can't see, such as the card an opponent
// draws.
//
// The player's own attack and block declarations are left to the
// Interpreter, which confirms them as they are made.
type Narrator struct {
	viewer uuid.UUID
	tell   func(...Message)
	names  map[uuid.UUID]string
	turn   int

	held       *Message
	heldPlayer uuid.UUID
	heldAmount int

	attackers  []uuid.UUID
	blocks     map[uuid.UUID][]uuid.UUID
	sacrificed map[uuid.UUID]bool

	// TODO: add more clear reporting from the engine, as below, for
	// this and any future users.

	// The engine doesn't report where a permanent entered from, so the
	// narrator remembers which cards were in a hand or on the stack.
	// TODO: update the engine to provide this data?
	inHand, onStack map[uuid.UUID]bool

	// Nor does it report a spell being countered or counters being placed,
	// so the narrator notices spells that leave the stack without resolving
	// and compares each permanent's counters with what it saw before.
	// TODO: add these items too?
	game     *mage.Game
	resolved map[uuid.UUID]bool
	counters map[uuid.UUID][core.NumCounters]uint8
}

// NewNarrator returns a Narrator for viewer that passes its sentences to tell.
func NewNarrator(viewer uuid.UUID, tell func(...Message)) *Narrator {
	return &Narrator{
		viewer:     viewer,
		tell:       tell,
		names:      map[uuid.UUID]string{},
		blocks:     map[uuid.UUID][]uuid.UUID{},
		sacrificed: map[uuid.UUID]bool{},
		inHand:     map[uuid.UUID]bool{},
		onStack:    map[uuid.UUID]bool{},
		resolved:   map[uuid.UUID]bool{},
		counters:   map[uuid.UUID][core.NumCounters]uint8{},
	}
}

// Listen sends every event of g to the narrators, and tells them when a
// spell or ability is about to resolve.
func Listen(g *mage.Game, narrators ...*Narrator) {
	g.SetBeforeStackResolve(func(g *mage.Game) {
		for _, n := range narrators {
			n.resolving(g)
		}
	})
	g.SetOnEvent(func(g *mage.Game, evt core.GameEvent, before *mage.Game) {
		for _, n := range narrators {
			n.Observe(g, evt, before)
		}
	})
}

// Flush tells anything the narrator is holding back: a loss of life, held
// for one event so that it can be folded into the damage that caused it, and
// changes that no event announced, such as counters placed.
func (n *Narrator) Flush() {
	n.release()
	if n.game != nil {
		n.settle(n.game)
	}
}

func (n *Narrator) release() {
	if n.held != nil {
		held := *n.held
		n.held = nil
		n.tell(held)
	}
}

func (n *Narrator) say(parts ...Part) {
	n.release()
	n.tell(Message(parts))
}

// Observe narrates one event; before is the game before simultaneous zone
// changes, when there were any.
func (n *Narrator) Observe(g *mage.Game, evt core.GameEvent, before *mage.Game) {
	n.game = g
	view := For(g, n.viewer)
	n.remember(view, g)
	n.settle(g)
	defer n.locate(g)
	if g.CurrentTurn() < 1 {
		return
	}
	if turn := g.CurrentTurn(); turn != n.turn {
		n.turn = turn
		n.say(Turn{Number: turn, Whose: view.possessive(g.ActivePlayerObj().PlayerID())})
	}
	if n.held != nil {
		if evt.Type == core.EvtDamageDealt && evt.TargetID == n.heldPlayer && evt.Amount == n.heldAmount {
			n.held = nil
		} else {
			n.release()
		}
	}
	name := func(id uuid.UUID) Part { return CardName(n.name(view, g, before, id)) }
	who := view.name
	switch evt.Type {
	case core.EvtSpellCast:
		n.cast(view, g, evt, before)
	case core.EvtAbilityActivated:
		n.activated(view, g, evt, before)
	case core.EvtLandPlayed:
		n.say(Text(who(evt.PlayerID)+" "+verb(evt.PlayerID == n.viewer, "play")+" "), name(evt.SourceID), Text("."))
	case core.EvtDamageDealt:
		m := Message{name(evt.SourceID), Text(fmt.Sprintf(" deals %d damage to ", evt.Amount))}
		if p := g.GetPlayer(evt.TargetID); p != nil {
			m = append(m, Text(view.targetName(evt.TargetID)+". "+n.lifeTotal(view, p)))
		} else {
			m = append(m, name(evt.TargetID), Text("."))
		}
		n.say(m...)
	case core.EvtLifeLost, core.EvtLifeGained:
		p := g.GetPlayer(evt.PlayerID)
		if p == nil || evt.Amount == 0 {
			return
		}
		action := "lose"
		if evt.Type == core.EvtLifeGained {
			action = "gain"
		}
		m := Message{Text(fmt.Sprintf("%s %s %d life. %s", who(evt.PlayerID), verb(evt.PlayerID == n.viewer, action), evt.Amount, n.lifeTotal(view, p)))}
		if evt.Type == core.EvtLifeGained {
			n.say(m...)
			return
		}
		n.release()
		n.held, n.heldPlayer, n.heldAmount = &m, evt.PlayerID, evt.Amount
	case core.EvtCardDrawn:
		if evt.PlayerID != n.viewer {
			n.say(Text(who(evt.PlayerID) + " draws a card."))
			return
		}
		drawn := g.GetPlayer(n.viewer).LastDrawnCardID()
		if card, _, ok := view.visibleCard(drawn); ok {
			n.say(Text("You draw "), CardName(card.Name()), Text("."))
		} else {
			n.say(Text("You draw a card."))
		}
	case core.EvtDiscard:
		n.say(Text(who(evt.PlayerID)+" "+verb(evt.PlayerID == n.viewer, "discard")+" "), name(evt.SourceID), Text("."))
	case core.EvtSacrifice:
		n.sacrificed[evt.SourceID] = true
		n.say(Text(who(evt.PlayerID)+" "+verb(evt.PlayerID == n.viewer, "sacrifice")+" "), name(evt.SourceID), Text("."))
	case core.EvtDeclaredAttacker:
		if evt.PlayerID != n.viewer {
			n.attackers = append(n.attackers, evt.SourceID)
		}
	case core.EvtAttackersDeclared:
		if len(n.attackers) > 0 {
			n.say(slices.Concat(Message{Text(who(evt.PlayerID) + " attacks with ")}, n.joined(view, g, before, n.attackers), Message{Text(".")})...)
		}
	case core.EvtDeclaredBlocker:
		if blocker := g.FindPermanent(evt.SourceID); blocker != nil && blocker.ControllerID() != n.viewer {
			n.blocks[evt.TargetID] = append(n.blocks[evt.TargetID], evt.SourceID)
		}
	case core.EvtBlockersDecl:
		n.blockers(view, g, evt, before)
	case core.EvtZoneChange:
		n.zoneChange(view, g, evt, before)
	case core.EvtEndOfCombat:
		n.attackers = nil
	}
}

// remember keeps the names of everything on the battlefield and the stack,
// so they can be named after they are gone.
func (n *Narrator) remember(view View, g *mage.Game) {
	for _, perm := range g.AllBattlefield() {
		n.names[perm.ID()] = view.permanentName(perm)
	}
	for _, obj := range g.StackObjects() {
		switch {
		case obj.Card != nil:
			n.names[obj.ID] = obj.Card.Name()
			n.names[obj.Card.ID()] = obj.Card.Name()
		case obj.IsAbility:
			if name, ok := n.names[obj.SourceID]; ok {
				n.names[obj.ID] = name
			}
		}
	}
}

// locate records which cards are in hands and on the stack, for telling
// where the next permanent to enter came from.
func (n *Narrator) locate(g *mage.Game) {
	clear(n.inHand)
	clear(n.onStack)
	for _, p := range g.AllPlayers() {
		for _, card := range p.Hand() {
			n.inHand[card.ID()] = true
		}
	}
	for _, obj := range g.StackObjects() {
		if obj.Card != nil {
			n.onStack[obj.Card.ID()] = true
		}
	}
	for id := range n.resolved {
		if !n.onStack[id] {
			delete(n.resolved, id)
		}
	}
}

// entered announces a permanent entering the battlefield. A spell that
// resolves simply enters; a land played from a hand was already announced.
func (n *Narrator) entered(view View, g *mage.Game, evt core.GameEvent, name Part) {
	perm := g.FindPermanent(evt.SourceID)
	switch {
	case perm != nil && perm.IsToken:
		n.say(Text(view.name(perm.ControllerID())+" "+verb(perm.ControllerID() == n.viewer, "create")+" "+article(Screen.Render(Message{name}))+" "), name, Text(" token."))
	case n.onStack[evt.SourceID]:
		n.say(name, Text(" enters the battlefield."))
	case n.inHand[evt.SourceID] && perm != nil && perm.HasType(core.TypeLand):
	default:
		n.say(name, Text(" enters the battlefield under "+n.controller(view, g, evt)+" control."))
	}
}

func (n *Narrator) name(view View, g, before *mage.Game, id uuid.UUID) string {
	if before != nil {
		if perm := before.FindPermanent(id); perm != nil {
			return For(before, n.viewer).permanentName(perm)
		}
	}
	if perm := g.FindPermanent(id); perm != nil {
		return view.permanentName(perm)
	}
	if name, ok := n.names[id]; ok {
		return name
	}
	if card, _, ok := view.visibleCard(id); ok {
		return card.Name()
	}
	return "something"
}

func (n *Narrator) joined(view View, g, before *mage.Game, ids []uuid.UUID) Message {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = n.name(view, g, before, id)
	}
	return joinNames(names)
}

func (n *Narrator) lifeTotal(view View, p mage.Player) string {
	return fmt.Sprintf("%s %s %d life.", view.name(p.PlayerID()), view.has(p.PlayerID()), p.Life())
}

func verb(you bool, base string) string {
	if you {
		return base
	}
	if base[len(base)-1] == 's' || base[len(base)-1] == 'h' {
		return base + "es"
	}
	return base + "s"
}

func (n *Narrator) cast(view View, g *mage.Game, evt core.GameEvent, before *mage.Game) {
	for _, obj := range g.StackObjects() {
		if obj.ID != evt.StackObjectID && (obj.Card == nil || obj.Card.ID() != evt.SourceID) {
			continue
		}
		m := Message{Text(view.name(evt.PlayerID) + " " + verb(evt.PlayerID == n.viewer, "cast") + " "), CardName(obj.Card.Name())}
		if obj.Card.ManaCost().HasX {
			m = append(m, Text(fmt.Sprintf(" with X equal to %d", obj.XValue)))
		}
		n.say(slices.Concat(m, n.targets(view, g, before, obj.Targets), Message{Text(".")})...)
		return
	}
}

func (n *Narrator) targets(view View, g, before *mage.Game, ids []uuid.UUID) Message {
	if len(ids) == 0 {
		return nil
	}
	names := make([]string, len(ids))
	for i, id := range ids {
		if g.GetPlayer(id) != nil {
			names[i] = view.targetName(id)
		} else {
			names[i] = n.name(view, g, before, id)
		}
	}
	return slices.Concat(Message{Text(", targeting ")}, joinNames(names))
}

func (n *Narrator) activated(view View, g *mage.Game, evt core.GameEvent, before *mage.Game) {
	stack := g.StackObjects()
	for i := len(stack) - 1; i >= 0; i-- {
		obj := stack[i]
		if !obj.IsAbility || obj.SourceID != evt.SourceID {
			continue
		}
		m := Message{Text(view.name(evt.PlayerID) + " " + verb(evt.PlayerID == n.viewer, "activate") + " "), CardName(n.name(view, g, before, evt.SourceID))}
		n.say(slices.Concat(m, n.targets(view, g, before, obj.Targets), Message{Text(".")})...)
		return
	}
}

func (n *Narrator) blockers(view View, g *mage.Game, evt core.GameEvent, before *mage.Game) {
	defer clear(n.blocks)
	if evt.PlayerID == n.viewer || len(g.CombatGroups()) == 0 {
		return
	}
	if len(n.blocks) == 0 {
		n.say(Text(view.name(evt.PlayerID) + " doesn't block."))
		return
	}
	for _, group := range g.CombatGroups() {
		blockers := n.blocks[group.AttackerID]
		if len(blockers) == 0 {
			continue
		}
		n.say(slices.Concat(
			Message{Text(view.name(evt.PlayerID) + " blocks "), CardName(n.name(view, g, before, group.AttackerID)), Text(" with ")},
			n.joined(view, g, before, blockers),
			Message{Text(".")})...)
	}
}

func (n *Narrator) zoneChange(view View, g *mage.Game, evt core.GameEvent, before *mage.Game) {
	name := CardName(n.name(view, g, before, evt.SourceID))
	owner := view.possessive(evt.PlayerID)
	switch {
	case evt.FromZone == core.ZoneBattlefield && evt.ToZone == core.ZoneGraveyard:
		if n.sacrificed[evt.SourceID] {
			delete(n.sacrificed, evt.SourceID)
			return
		}
		if n.wasCreature(g, before, evt.SourceID) {
			n.say(name, Text(" dies."))
		} else {
			n.say(name, Text(" is put into "+owner+" graveyard."))
		}
	case evt.FromZone == core.ZoneBattlefield && evt.ToZone == core.ZoneExile:
		n.say(name, Text(" is exiled."))
	case evt.FromZone == core.ZoneBattlefield && evt.ToZone == core.ZoneHand:
		n.say(name, Text(" returns to "+owner+" hand."))
	case evt.FromZone == core.ZoneBattlefield && evt.ToZone == core.ZoneLibrary:
		n.say(name, Text(" is put into "+owner+" library."))
	case evt.ToZone == core.ZoneBattlefield:
		n.entered(view, g, evt, name)
	case evt.FromZone == core.ZoneLibrary && evt.ToZone == core.ZoneGraveyard:
		n.say(name, Text(" is put into "+owner+" graveyard from "+owner+" library."))
	case evt.FromZone == core.ZoneGraveyard && evt.ToZone == core.ZoneHand:
		n.say(name, Text(" returns to "+owner+" hand from "+owner+" graveyard."))
	case evt.FromZone == core.ZoneGraveyard && evt.ToZone == core.ZoneExile:
		n.say(name, Text(" is exiled from "+owner+" graveyard."))
	case evt.FromZone == core.ZoneLibrary && evt.ToZone == core.ZoneHand:
		if evt.PlayerID == n.viewer {
			n.say(Text("You put "), name, Text(" into your hand from your library."))
		} else {
			n.say(Text(view.name(evt.PlayerID) + " puts a card from their library into their hand."))
		}
	}
}

func (n *Narrator) wasCreature(g, before *mage.Game, id uuid.UUID) bool {
	for _, game := range []*mage.Game{before, g} {
		if game == nil {
			continue
		}
		if perm := game.FindPermanent(id); perm != nil {
			return perm.HasType(core.TypeCreature)
		}
	}
	for _, p := range g.AllPlayers() {
		for _, card := range p.Graveyard() {
			if card.ID() == id {
				return card.HasType(core.TypeCreature)
			}
		}
	}
	return false
}

func (n *Narrator) controller(view View, g *mage.Game, evt core.GameEvent) string {
	if perm := g.FindPermanent(evt.SourceID); perm != nil {
		return view.possessive(perm.ControllerID())
	}
	return view.possessive(evt.PlayerID)
}

// resolving is called just before the top of the stack resolves. A spell
// that becomes a permanent is announced when it enters the battlefield.
func (n *Narrator) resolving(g *mage.Game) {
	n.game = g
	n.settle(g)
	stack := g.StackObjects()
	if len(stack) == 0 || g.CurrentTurn() < 1 {
		return
	}
	obj := stack[len(stack)-1]
	if obj.IsAbility || obj.Card == nil {
		return
	}
	n.resolved[obj.Card.ID()] = true
	if !obj.Card.HasType(core.TypeInstant) && !obj.Card.HasType(core.TypeSorcery) {
		return
	}
	n.say(CardName(obj.Card.Name()), Text(" resolves."))
}

// settle tells what happened without an event since the narrator last
// looked: spells that left the stack without resolving, and counters placed
// on or removed from permanents.
func (n *Narrator) settle(g *mage.Game) {
	quiet := g.CurrentTurn() < 1
	onStack := map[uuid.UUID]bool{}
	for _, obj := range g.StackObjects() {
		if obj.Card != nil {
			onStack[obj.Card.ID()] = true
		}
	}
	for id := range n.onStack {
		if onStack[id] || n.resolved[id] {
			continue
		}
		n.resolved[id] = true
		if !quiet {
			n.say(CardName(n.names[id]), Text(" is countered."))
		}
	}
	view := For(g, n.viewer)
	seen := map[uuid.UUID]bool{}
	for _, perm := range g.AllBattlefield() {
		id := perm.ID()
		seen[id] = true
		before, known := n.counters[id]
		n.counters[id] = perm.Counters
		if !known || quiet {
			continue
		}
		for ct := range core.NumCounters {
			// The engine also uses charge counters to count activations
			// each turn, so their changes aren't news.
			if ct == core.Charge {
				continue
			}
			kind := strings.ToLower(ct.String())
			switch d := int(perm.Counters[ct]) - int(before[ct]); {
			case d > 0:
				n.say(CardName(view.permanentName(perm)), Text(" gets "), Counter{Kind: kind, N: d}, Text("."))
			case d < 0:
				n.say(CardName(view.permanentName(perm)), Text(" loses "), Counter{Kind: kind, N: -d}, Text("."))
			}
		}
	}
	for id := range n.counters {
		if !seen[id] {
			delete(n.counters, id)
		}
	}
}

// article is "a" or "an" for the word that follows.
func article(word string) string {
	if word != "" && strings.ContainsRune("AEIOUaeiou", rune(word[0])) {
		return "an"
	}
	return "a"
}
