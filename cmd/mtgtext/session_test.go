package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	_ "github.com/benprew/mage-go/cards"
)

// run plays a session with the given arguments and typed input, and returns
// everything it printed.
func run(t *testing.T, args []string, input string) string {
	t.Helper()
	var out strings.Builder
	opts, err := parseOptions(args)
	if err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
	newSession(opts, strings.NewReader(input), &out, false).run()
	return out.String()
}

var summary = regexp.MustCompile(`(?m)^Turn \d+, [^\n]*\.\nYou: [^\n]*\nOpponent: [^\n]*\n`)

// lastState is the last game summary printed.
func lastState(out string) string {
	all := summary.FindAllString(out, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

func repeat(line string, n int) string {
	return strings.Repeat(line+"\n", n)
}

func TestSessionPlaysToTheEnd(t *testing.T) {
	out := run(t, []string{"--seed", "3", "--turns", "6"}, "yes\n"+repeat("1\ndone", 300))
	for _, want := range []string{"Your opening hand:", "Keep this hand?", "Turn 1,", "Turn 6,"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "The game ended after 6 turns.") && !strings.Contains(out, "Game over:") {
		t.Errorf("output doesn't report how the game ended:\n%s", out)
	}
}

func TestSavedSessionReplaysToTheSameState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.txt")
	moves := "no\nyes\n" + repeat("1\ndone", 15)
	first := run(t, []string{"--seed", "5", "--turns", "40"}, moves+"save "+path+"\nshow state\nquit\n")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("session wasn't saved: %v\n%s", err, first)
	}
	if !strings.HasPrefix(string(saved), "#!mtgtext ") {
		t.Errorf("saved session lacks its header:\n%s", saved)
	}
	second := run(t, []string{"--script", path}, "show state\nquit\n")
	if a, b := lastState(first), lastState(second); a == "" || a != b {
		t.Errorf("replayed state differs:\n--- played ---\n%s\n--- replayed ---\n%s", a, b)
	}
}

func TestUndoDropsTheLastAnsweredDecision(t *testing.T) {
	s := &session{
		lines: []string{"yes", "cast bolt", "bob", "read bolt", "pass"},
		marks: []int{0, 1, 1, 3, 3, 4, 5},
		pos:   5,
	}
	if !s.undoLast() {
		t.Fatal("undoLast found nothing to undo")
	}
	if want := []string{"yes", "cast bolt", "bob", "read bolt"}; !slices.Equal(s.lines, want) {
		t.Errorf("lines after undo = %q, want %q", s.lines, want)
	}
	s.marks, s.pos = []int{0, 1, 4}, 4
	s.lines = append(s.lines, "show hand")
	if !s.undoLast() {
		t.Fatal("undoLast found nothing to undo")
	}
	if want := []string{"yes"}; !slices.Equal(s.lines, want) {
		t.Errorf("lines after undo in an unanswered decision = %q, want %q", s.lines, want)
	}
	if (&session{}).undoLast() {
		t.Error("undoLast reported success with nothing played")
	}
}

func TestUndoReplaysTheKeptLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "undone.txt")
	setup := []string{"--seed", "9", "--turns", "40"}
	undone := run(t, setup, "yes\n"+repeat("1\ndone", 6)+"undo\nsave "+path+"\nshow state\nquit\n")
	if !strings.Contains(undone, "Undone.") {
		t.Fatalf("undo wasn't acknowledged:\n%s", undone)
	}
	replayed := run(t, []string{"--script", path}, "show state\nquit\n")
	if a, b := lastState(undone), lastState(replayed); a == "" || a != b {
		t.Errorf("state after undo differs from replaying the kept lines:\n--- undone ---\n%s\n--- replayed ---\n%s", a, b)
	}
}

func TestEndOfInputLeavesTheGame(t *testing.T) {
	out := run(t, []string{"--seed", "2"}, "yes\n")
	if !strings.Contains(out, "(end of input)") {
		t.Errorf("output doesn't note the end of input:\n%s", out)
	}
}

func TestNothingIsNarratedAfterLeaving(t *testing.T) {
	out := run(t, []string{"--seed", "1", "--deck", "testdata/decks/green.dck", "--opp-deck", "testdata/decks/red.dck"}, "yes\nend\nend\nquit\n")
	_, after, ok := strings.Cut(out, " quit\n")
	if !ok {
		t.Fatalf("quit wasn't asked for:\n%s", out)
	}
	if after != "You left the game.\n" {
		t.Errorf("printed after quitting:\n%s", after)
	}
}

func TestUndoRepeatsNothingAlreadyTold(t *testing.T) {
	out := run(t, []string{"--seed", "1", "--deck", "testdata/decks/green.dck", "--opp-deck", "testdata/decks/red.dck"},
		"yes\nend\nend\nundo\nquit\n")
	_, after, ok := strings.Cut(out, " undo\n")
	if !ok {
		t.Fatalf("undo wasn't asked for:\n%s", out)
	}
	if !strings.HasPrefix(after, "Undone.\n") {
		t.Errorf("printed between undo and its acknowledgement:\n%s", after)
	}
	if _, rest, _ := strings.Cut(after, "Undone.\n"); !strings.HasPrefix(rest, "Turn ") {
		t.Errorf("undo didn't say where the game is now:\n%s", after)
	}
}

func TestEmptyLineIsSavedAsPass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.txt")
	run(t, []string{"--seed", "3", "--turns", "6"}, "yes\n\nsave "+path+"\nquit\n")
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(saved)), "\n"); len(lines) != 3 || lines[2] != "pass" {
		t.Errorf("saved session = %q, want the header, yes, and pass", lines)
	}
}

func TestColorMarksCardsAndTurns(t *testing.T) {
	args := []string{"--seed", "2", "--deck", "testdata/decks/red.dck", "--opp-deck", "testdata/decks/green.dck"}
	colored := run(t, slices.Concat(args, []string{"--color", "always"}), "yes\nquit\n")
	for _, want := range []string{cardColor + "Mountain" + resetColor, turnColor + "Turn 1, your turn." + resetColor} {
		if !strings.Contains(colored, want) {
			t.Errorf("colored output lacks %q:\n%s", want, colored)
		}
	}
	for _, args := range [][]string{args, slices.Concat(args, []string{"--color", "never"})} {
		if plain := run(t, args, "yes\nquit\n"); strings.Contains(plain, "\x1b[") || strings.Contains(plain, "<card>") {
			t.Errorf("%v: output has color codes or tags:\n%s", args, plain)
		}
	}
}

func TestReadAndShowWhileDecidingToMulligan(t *testing.T) {
	out := run(t, []string{"--seed", "2", "--deck", "testdata/decks/red.dck", "--opp-deck", "testdata/decks/green.dck"},
		"read hill giant\nshow hand\nhelp\nyes\nquit\n")
	opening, _, _ := strings.Cut(out, "Turn 1,")
	for _, want := range []string{"Creature — Giant", "Your hand:\n  Hill Giant", "Say yes to keep this hand"} {
		if !strings.Contains(opening, want) {
			t.Errorf("before the game starts, output lacks %q:\n%s", want, opening)
		}
	}
}
