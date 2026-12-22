package text_test

import (
	"testing"

	"github.com/benprew/mage-go/pkg/mage/text"
)

func TestRenderParts(t *testing.T) {
	tests := []struct {
		name           string
		msg            text.Message
		screen, speech string
	}{
		{"words", text.Message{text.Text("You have priority.")}, "You have priority.", "You have priority."},
		{"card name", text.Message{text.CardName("Grizzly Bears"), text.Text(" attacks.")}, "Grizzly Bears attacks.", "Grizzly Bears attacks."},
		{"single color", text.Message{text.Cost("{R}")}, "{R}", "1 red"},
		{"generic and colors", text.Message{text.Cost("{2}{R}{R}")}, "{2}{R}{R}", "2 generic and 2 red"},
		{"several colors", text.Message{text.Cost("{1}{W}{U}")}, "{1}{W}{U}", "1 generic, 1 white, and 1 blue"},
		{"x cost", text.Message{text.Cost("{X}{R}")}, "{X}{R}", "X and 1 red"},
		{"double x", text.Message{text.Cost("{X}{X}{U}{U}")}, "{X}{X}{U}{U}", "X, X, and 2 blue"},
		{"zero", text.Message{text.Cost("{0}")}, "{0}", "0"},
		{"no cost", text.Message{text.Cost("")}, "no mana cost", "no mana cost"},
		{"colorless", text.Message{text.Cost("{C}{C}")}, "{C}{C}", "2 colorless"},
		{"hybrid", text.Message{text.Cost("{W/U}{W/U}")}, "{W/U}{W/U}", "2 white or blue"},
		{"phyrexian", text.Message{text.Cost("{G/P}")}, "{G/P}", "1 green or 2 life"},
		{"power toughness", text.Message{text.PT{Power: "2", Toughness: "3"}}, "2/3", "power 2, toughness 3"},
		{"star power", text.Message{text.PT{Power: "*", Toughness: "*"}}, "*/*", "power star, toughness star"},
		{"one counter", text.Message{text.Counter{Kind: "+1/+1", N: 1}}, "a +1/+1 counter", "a plus 1 plus 1 counter"},
		{"counters", text.Message{text.Counter{Kind: "-1/-1", N: 2}}, "2 -1/-1 counters", "2 minus 1 minus 1 counters"},
		{"named counter", text.Message{text.Counter{Kind: "charge", N: 3}}, "3 charge counters", "3 charge counters"},
		{"copies", text.Message{text.CardName("Forest"), text.Copies(2)}, "Forest ×2", "Forest, 2 of them"},
		{"tap ability", text.Message{text.Rules("{T}: Add {G}.")}, "{T}: Add {G}.", "Tap: Add 1 green."},
		{"activation cost", text.Message{text.Rules("{1}, {T}: Draw a card.")}, "{1}, {T}: Draw a card.", "1 generic, tap: Draw a card."},
		{"untap symbol", text.Message{text.Rules("{Q}: Untap target land.")}, "{Q}: Untap target land.", "Untap symbol: Untap target land."},
		{"stat change", text.Message{text.Rules("Target creature gets +3/+3 until end of turn.")}, "Target creature gets +3/+3 until end of turn.", "Target creature gets plus 3 plus 3 until end of turn."},
		{"stat loss", text.Message{text.Rules("It gets -X/-0.")}, "It gets -X/-0.", "It gets minus X minus 0."},
		{"token stats", text.Message{text.Rules("Create a 1/1 green Saproling creature token.")}, "Create a 1/1 green Saproling creature token.", "Create a 1 by 1 green Saproling creature token."},
		{"mana in text", text.Message{text.Rules("Add {R}{R}{R}.")}, "Add {R}{R}{R}.", "Add 3 red."},
		{"dash", text.Message{text.Rules("Cumulative upkeep {1}—Sacrifice it.")}, "Cumulative upkeep {1}—Sacrifice it.", "Cumulative upkeep 1 generic, Sacrifice it."},
		{"type line", text.Message{text.Rules("Creature — Bear")}, "Creature — Bear", "Creature, Bear"},
		{"reminder text", text.Message{text.Rules("({T}: Add {G}.)")}, "({T}: Add {G}.)", "(Tap: Add 1 green.)"},
		{"letter stats", text.Message{text.Rules("Enchanted creature gets +X/+Y.")}, "Enchanted creature gets +X/+Y.", "Enchanted creature gets plus X plus Y."},
		{
			"modes",
			text.Message{text.Rules("Choose one —\n• You gain 2 life.\n• Draw a card.")},
			"Choose one —\n• You gain 2 life.\n• Draw a card.",
			"Choose one:\nMode 1: You gain 2 life.\nMode 2: Draw a card.",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := text.Screen.Render(tt.msg); got != tt.screen {
				t.Errorf("screen = %q, want %q", got, tt.screen)
			}
			if got := text.Speech.Render(tt.msg); got != tt.speech {
				t.Errorf("speech = %q, want %q", got, tt.speech)
			}
		})
	}
}

func TestRenderLines(t *testing.T) {
	lines := []text.Message{
		{text.Text("Your battlefield:")},
		{text.CardName("Forest")},
	}
	if got, want := text.Screen.Lines(lines), "Your battlefield:\nForest"; got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
}

func TestTaggedRendering(t *testing.T) {
	cast := text.Message{text.Text("You cast "), text.CardName("Lightning Bolt"), text.Text(", "), text.Cost("{R}"), text.Text(".")}
	turn := text.Message{text.Turn{Number: 2, Whose: "Bob's"}}
	tests := []struct {
		name string
		r    text.Renderer
		msg  text.Message
		want string
	}{
		{"plain card", text.Screen, cast, "You cast Lightning Bolt, {R}."},
		{"tagged card", text.Tagged(text.Screen), cast, "You cast <card>Lightning Bolt</card>, {R}."},
		{"tagged speech", text.Tagged(text.Speech), cast, "You cast <card>Lightning Bolt</card>, 1 red."},
		{"plain turn", text.Screen, turn, "Turn 2, Bob's turn."},
		{"tagged turn", text.Tagged(text.Screen), turn, "<turn>Turn 2, Bob's turn.</turn>"},
		{"tagged lines", text.Tagged(text.Screen), text.Message{text.Text("plain")}, "plain"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.Render(tt.msg); got != tt.want {
				t.Errorf("Render = %q, want %q", got, tt.want)
			}
		})
	}
	if got, want := text.Tagged(text.Screen).Lines([]text.Message{turn, cast}), "<turn>Turn 2, Bob's turn.</turn>\nYou cast <card>Lightning Bolt</card>, {R}."; got != want {
		t.Errorf("Lines = %q, want %q", got, want)
	}
}
