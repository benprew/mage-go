/*
Package text describes games in words, for text and speech interfaces.

Descriptions are built as [Message] values from typed parts — card names,
mana costs, Oracle rules text, power and toughness, counters — rather than
finished strings. A [Renderer] turns them into text for one medium:

	text.Screen.Render(m) // "Llanowar Elves {G}, 1/1"
	text.Speech.Render(m) // "Llanowar Elves 1 green, power 1, toughness 1"

[Speech] spells out symbols so that text-to-speech can read them: "{T}: Add
{G}." becomes "Tap: Add 1 green.", "+1/+1" becomes "plus 1 plus 1", and modal
bullets become "Mode 1:", "Mode 2:".
*/
package text
