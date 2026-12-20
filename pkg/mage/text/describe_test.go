package text_test

import (
	"testing"
	"uuid"

	_ "github.com/benprew/mage-go/cards"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/text"
)

type table struct {
	t        *testing.T
	game     *mage.Game
	you, bob *mage.BasePlayer
	view     text.View
}

func newTable(t *testing.T) *table {
	t.Helper()
	tb := &table{t: t, you: mage.NewBasePlayer("You"), bob: mage.NewBasePlayer("Bob")}
	for _, p := range []*mage.BasePlayer{tb.you, tb.bob} {
		for range 5 {
			p.AddToLibrary(tb.card("Island", p))
		}
	}
	tb.game = mage.NewGame(tb.you, tb.bob)
	tb.game.SetTurn(3)
	tb.game.SetStep(core.PrecombatMain)
	tb.view = text.For(tb.game, tb.you.PlayerID())
	return tb
}

func (tb *table) card(name string, owner *mage.BasePlayer) *mage.Card {
	tb.t.Helper()
	c, err := mage.CreateCard(name)
	if err != nil {
		tb.t.Fatalf("create %s: %v", name, err)
	}
	c.SetOwner(owner.PlayerID())
	return c
}

// permanent puts a card onto the battlefield as if it had been there since
// before this turn.
func (tb *table) permanent(name string, owner *mage.BasePlayer) *mage.Permanent {
	tb.t.Helper()
	perm := tb.game.PutOnBattlefieldForSetup(tb.card(name, owner), owner.PlayerID())
	perm.RevokeBaseAttr(core.AttrSummonSick)
	return perm
}

func (tb *table) hand(name string, owner *mage.BasePlayer) *mage.Card {
	tb.t.Helper()
	c := tb.card(name, owner)
	owner.AddToHand(c)
	return c
}

func expect(t *testing.T, r text.Renderer, got []text.Message, want string) {
	t.Helper()
	if s := r.Lines(got); s != want {
		t.Errorf("got:\n%s\nwant:\n%s", s, want)
	}
}

func TestSummary(t *testing.T) {
	tb := newTable(t)
	tb.you.SetLife(18)
	tb.hand("Forest", tb.you)
	tb.hand("Island", tb.you)
	tb.hand("Shock", tb.bob)
	tb.you.ManaPool().Add(core.Red, 1)
	tb.you.ManaPool().Add(core.Green, 2)
	bears := tb.permanent("Grizzly Bears", tb.you)
	bolt := tb.card("Lightning Bolt", tb.bob)
	tb.game.PushStack(&mage.StackObject{ID: uuid.New(), Card: bolt, Controller: tb.bob.PlayerID(), Targets: []uuid.UUID{bears.ID()}})

	expect(t, text.Screen, tb.view.Summary(), `Turn 3, your turn, precombat main phase.
You: 18 life, 2 cards in hand, 5 cards in library, mana pool: 1 red and 2 green.
Bob: 20 life, 1 card in hand, 5 cards in library.
On the stack, top first:
  Lightning Bolt, Bob's, targeting Grizzly Bears`)
}

func TestSummaryShowsCombat(t *testing.T) {
	tb := newTable(t)
	tb.game.SetActivePlayerIndex(1)
	tb.game.SetStep(core.DeclareBlockers)
	ogre := tb.permanent("Hill Giant", tb.bob)
	angel := tb.permanent("Serra Angel", tb.bob)
	wall := tb.permanent("Wall of Stone", tb.you)
	combat := tb.game.GetCombat()
	combat.AddAttacker(ogre.ID(), tb.you.PlayerID())
	combat.AddAttacker(angel.ID(), tb.you.PlayerID())
	combat.AddBlocker(wall.ID(), ogre.ID())

	expect(t, text.Screen, tb.view.Summary(), `Turn 3, Bob's turn, declare blockers step.
You: 20 life, 0 cards in hand, 5 cards in library.
Bob: 20 life, 0 cards in hand, 5 cards in library.
Attacking:
  Hill Giant, blocked by Wall of Stone
  Serra Angel, unblocked`)
}

func TestBattlefield(t *testing.T) {
	tb := newTable(t)
	bears := tb.permanent("Grizzly Bears", tb.you)
	bears.Tapped = true
	bears.Counters[core.P1P1] = 1
	tb.game.GetCombat().AddAttacker(bears.ID(), tb.bob.PlayerID())
	tb.game.PutOnBattlefield(tb.card("Llanowar Elves", tb.you), tb.you.PlayerID())
	tb.permanent("Forest", tb.you)
	tb.permanent("Forest", tb.you)
	enchanted := tb.permanent("Forest", tb.you)
	tb.permanent("Mountain", tb.you).Tapped = true
	growth := tb.permanent("Wild Growth", tb.you)
	tb.game.Attach(growth.ID(), enchanted.ID())

	expect(t, text.Screen, tb.view.Battlefield(tb.you.PlayerID()), `Your battlefield:
Creatures:
  Grizzly Bears, 3/3, tapped, attacking, a +1/+1 counter
  Llanowar Elves, 1/1, summoning sickness
Lands:
  Forest ×2
  Forest, enchanted by Wild Growth
  Mountain, tapped
Other:
  Wild Growth, enchanting Forest`)
	expect(t, text.Screen, tb.view.Battlefield(tb.bob.PlayerID()), "Bob's battlefield is empty.")
}

func TestBattlefieldMergesCopiesAndAuras(t *testing.T) {
	tb := newTable(t)
	tb.permanent("Swamp", tb.you).Tapped = true
	tb.permanent("Swamp", tb.you).Tapped = true
	birds := tb.permanent("Birds of Paradise", tb.you)
	for _, name := range []string{"Holy Strength", "Holy Strength", "Firebreathing"} {
		tb.game.Attach(tb.permanent(name, tb.you).ID(), birds.ID())
	}

	expect(t, text.Screen, tb.view.Battlefield(tb.you.PlayerID()), `Your battlefield:
Creatures:
  Birds of Paradise, 2/5, enchanted by Holy Strength ×2 and Firebreathing
Lands:
  Swamp ×2, tapped
Other:
  Holy Strength ×2, enchanting Birds of Paradise
  Firebreathing, enchanting Birds of Paradise`)
	expect(t, text.Speech, tb.view.Battlefield(tb.you.PlayerID())[4:5], "  Swamp, 2 of them, tapped")
}

func TestBattlefieldSpeech(t *testing.T) {
	tb := newTable(t)
	tb.permanent("Forest", tb.you)
	tb.permanent("Forest", tb.you)
	tb.permanent("Grizzly Bears", tb.you).Damage = 1

	expect(t, text.Speech, tb.view.Battlefield(tb.you.PlayerID()), `Your battlefield:
Creatures:
  Grizzly Bears, power 2, toughness 2, 1 damage
Lands:
  Forest, 2 of them`)
}

func TestHands(t *testing.T) {
	tb := newTable(t)
	tb.hand("Lightning Bolt", tb.you)
	tb.hand("Forest", tb.you)
	tb.hand("Grizzly Bears", tb.you)
	tb.hand("Shock", tb.bob)

	expect(t, text.Screen, tb.view.Hand(tb.you.PlayerID()), `Your hand:
  Lightning Bolt, {R}, instant
  Forest, land
  Grizzly Bears, {1}{G}, creature, 2/2`)
	expect(t, text.Speech, tb.view.Hand(tb.you.PlayerID()), `Your hand:
  Lightning Bolt, 1 red, instant
  Forest, land
  Grizzly Bears, 1 generic and 1 green, creature, power 2, toughness 2`)
	expect(t, text.Screen, tb.view.Hand(tb.bob.PlayerID()), "Bob's hand: 1 card.")
}

func TestEmptyHand(t *testing.T) {
	tb := newTable(t)
	expect(t, text.Screen, tb.view.Hand(tb.you.PlayerID()), "Your hand is empty.")
}

func TestGraveyard(t *testing.T) {
	tb := newTable(t)
	tb.bob.AddToGraveyard(tb.card("Shock", tb.bob))
	tb.bob.AddToGraveyard(tb.card("Grizzly Bears", tb.bob))

	expect(t, text.Screen, tb.view.Graveyard(tb.bob.PlayerID()), `Bob's graveyard, top first:
  Grizzly Bears
  Shock`)
	expect(t, text.Screen, tb.view.Graveyard(tb.you.PlayerID()), "Your graveyard is empty.")
}

func TestExileHidesFaceDownCards(t *testing.T) {
	tb := newTable(t)
	tb.game.ExileCard(tb.card("Shock", tb.bob), uuid.Nil())
	tb.game.ExileCardFaceDown(tb.card("Lightning Bolt", tb.bob), uuid.Nil())
	tb.game.ExileCardFaceDown(tb.card("Grizzly Bears", tb.bob), uuid.Nil(), tb.you.PlayerID())

	expect(t, text.Screen, tb.view.Exile(tb.bob.PlayerID()), `Exiled cards Bob owns:
  Shock
  a face-down card
  Grizzly Bears, face down`)
}

func TestReadPermanent(t *testing.T) {
	tb := newTable(t)
	bears := tb.permanent("Grizzly Bears", tb.bob)
	bears.Tapped = true
	bears.Counters[core.P1P1] = 1

	got, ok := tb.view.Read(bears.ID())
	if !ok {
		t.Fatal("Read reported a visible permanent as hidden")
	}
	expect(t, text.Screen, got, `Grizzly Bears, {1}{G}
Creature — Bear
2/2
On Bob's battlefield: 3/3, tapped, a +1/+1 counter`)
}

func TestReadCardInHand(t *testing.T) {
	tb := newTable(t)
	bolt := tb.hand("Lightning Bolt", tb.you)

	got, ok := tb.view.Read(bolt.ID())
	if !ok {
		t.Fatal("Read reported a card in your hand as hidden")
	}
	expect(t, text.Screen, got, `Lightning Bolt, {R}
Instant
Lightning Bolt deals 3 damage to any target.
In your hand.`)
	expect(t, text.Speech, got, `Lightning Bolt, 1 red
Instant
Lightning Bolt deals 3 damage to any target.
In your hand.`)
}

func TestReadHidesOpponentsHand(t *testing.T) {
	tb := newTable(t)
	shock := tb.hand("Shock", tb.bob)
	if got, ok := tb.view.Read(shock.ID()); ok {
		t.Errorf("Read revealed a card in the opponent's hand:\n%s", text.Screen.Lines(got))
	}
}

func TestObjectDescribesOneLine(t *testing.T) {
	tb := newTable(t)
	forest := tb.permanent("Forest", tb.you)
	growth := tb.permanent("Wild Growth", tb.you)
	tb.game.Attach(growth.ID(), forest.ID())

	if got, want := text.Screen.Render(tb.view.Object(forest.ID())), "Forest, enchanted by Wild Growth"; got != want {
		t.Errorf("Object = %q, want %q", got, want)
	}
	if got, want := text.Screen.Render(tb.view.Object(tb.bob.PlayerID())), "Bob"; got != want {
		t.Errorf("Object(player) = %q, want %q", got, want)
	}
}
