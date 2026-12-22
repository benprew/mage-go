package text

import "fmt"

// Message is a line of text built from typed parts, so that each Renderer can
// present symbols, numbers, and names in the way that suits its medium.
type Message []Part

// Part is one piece of a Message. The types in this file are the only parts.
type Part interface{ part() }

// Text is plain words, rendered as written.
type Text string

// CardName is the name of a card or permanent.
type CardName string

// Cost is a mana cost in Oracle notation, such as "{2}{R}{R}". An empty Cost
// means the object has no mana cost.
type Cost string

// Rules is Oracle rules text, which may contain mana and tap symbols and
// power/toughness changes such as "+1/+1".
type Rules string

// PT is a power and toughness pair. The values are strings so that printed
// characteristics such as "*" can be shown.
type PT struct {
	Power, Toughness string
}

// Counter is N counters of one kind, such as "+1/+1" or "charge".
type Counter struct {
	Kind string
	N    int
}

func (Text) part()     {}
func (CardName) part() {}
func (Cost) part()     {}
func (Rules) part()    {}
func (PT) part()       {}
func (Counter) part()  {}

// Copies follows a description shared by N identical objects.
type Copies int

func (Copies) part() {}

// Turn announces the start of a turn. Whose is "your" or a possessive name.
type Turn struct {
	Number int
	Whose  string
}

func (Turn) part() {}

func (t Turn) String() string { return fmt.Sprintf("Turn %d, %s turn.", t.Number, t.Whose) }
