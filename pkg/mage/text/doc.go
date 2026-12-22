/*
Package text describes games in words, for text and speech interfaces.

Descriptions are built as [Message] values from typed parts — card names,
mana costs, Oracle rules text, power and toughness, counters — rather than
finished strings. A [Renderer] turns them into text for one medium:

	text.Screen.Render(m) // "Llanowar Elves {G}, 1/1"
	text.Speech.Render(m) // "Llanowar Elves 1 green, power 1, toughness 1"

[Tagged] wraps either renderer to mark card names and turn headings
(<card>Lightning Bolt</card>, <turn>Turn 2, Bob's turn.</turn>) for interfaces that
style them; Screen and Speech never add tags.

[Speech] spells out symbols so that text-to-speech can read them: "{T}: Add
{G}." becomes "Tap: Add 1 green.", "+1/+1" becomes "plus 1 plus 1", and modal
bullets become "Mode 1:", "Mode 2:".

[For] returns a [View] of a game from one player's seat: a summary, each
zone, and full card text, without revealing hidden information.

An [Interpreter] plays a [decision.Seat] by talking with a person through a
[Conversation]. It asks short questions and accepts plain card names
("cast bolt"), numbers from a list, and a few verbs. When a name fits several
objects that differ, it lists them by number and asks which one; identical
objects need no question. Attacks and blocks are guided one creature at a
time until the player says done or cancel.

A [Narrator] tells one player what happens as it happens ("Bob casts
Lightning Bolt, targeting Grizzly Bears.", "Grizzly Bears dies."), hiding
what that player can't see. [Listen] connects narrators to a game, and
[Interpreter.SetNarrator] lets the interpreter release narration before each
question.
*/
package text
