package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/benprew/mage-go/internal/tui"
	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
	"github.com/benprew/mage-go/pkg/mage/decision"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai"
	"github.com/benprew/mage-go/pkg/mage/interactive/ai/heuristic"
	"github.com/benprew/mage-go/pkg/mage/text"
)

// session is one game of mtgtext, and the conversation with the player.
//
// Every line that answers something is kept. Undo plays the game again from
// its seed with the kept lines, minus the last decision's, without printing
// anything until it reaches the next question for the player; saving writes
// the kept lines.
type session struct {
	opts   options
	out    io.Writer
	render text.Renderer
	input  *bufio.Scanner
	echo   bool
	script []string

	lines  []string
	marks  []int
	pos    int
	replay int
	undo   bool
	left   bool
	quiet  bool
	notice string

	// game and you are the game being played and your seat in it.
	game *mage.Game
	you  *decision.Seat
}

func newSession(opts options, in io.Reader, out io.Writer, interactive bool) *session {
	s := &session{opts: opts, out: out, render: text.Screen, input: bufio.NewScanner(in), echo: !interactive}
	if opts.speech {
		s.render = text.Speech
	}
	if opts.script != "" && opts.script != "-" {
		data, err := os.ReadFile(opts.script)
		if err != nil {
			fmt.Fprintf(out, "Couldn't read %s: %v\n", opts.script, err)
		}
		for line := range strings.SplitSeq(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			if !strings.HasPrefix(line, headerPrefix) && strings.TrimSpace(line) != "" {
				s.script = append(s.script, line)
			}
		}
	}
	return s
}

func (s *session) run() int {
	fmt.Fprintf(s.out, "Magic: The Gathering, seed %d. Say help for the commands.\n", s.opts.seed)
	for {
		s.play()
		if !s.undo {
			return 0
		}
		s.undo = false
		s.notice = "Undone."
	}
}

func (s *session) replaying() bool { return s.pos < s.replay }

// Tell implements text.Conversation.
func (s *session) Tell(lines ...text.Message) {
	if s.quiet || s.left || len(lines) == 0 {
		return
	}
	fmt.Fprintln(s.out, s.render.Lines(lines))
}

// Ask implements text.Conversation. It handles undo, save, and seed itself.
func (s *session) Ask(prompt text.Message) (string, bool) {
	if s.replaying() {
		line := s.lines[s.pos]
		s.pos++
		return line, true
	}
	s.quiet = false
	if s.notice != "" {
		fmt.Fprintln(s.out, s.notice)
		s.notice = ""
		if s.game != nil {
			fmt.Fprintln(s.out, s.render.Render(text.For(s.game, s.you.PlayerID()).Summary()[0]))
		}
	}
	for {
		fmt.Fprint(s.out, s.render.Render(prompt)+" ")
		line, ok := s.next()
		if !ok {
			fmt.Fprintln(s.out, "\n(end of input)")
			s.left = true
			return "", false
		}
		verb, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch strings.ToLower(verb) {
		case "undo":
			if s.undoLast() {
				s.undo = true
				s.left = true
				return "", false
			}
			fmt.Fprintln(s.out, "There's nothing to undo.")
			continue
		case "save":
			s.save(strings.TrimSpace(rest))
			continue
		case "seed":
			fmt.Fprintf(s.out, "Seed %d. To play this game again from the start: mtgtext %s\n", s.opts.seed, s.opts.gameArgs())
			continue
		case "quit", "exit":
			s.left = true
			return line, true
		case "help":
			fmt.Fprintln(s.out, "Session commands: undo (back to your previous decision), save [file] (to replay with --script), seed.")
		}
		if strings.TrimSpace(line) == "" {
			line = "pass"
		}
		s.lines = append(s.lines, line)
		s.pos = len(s.lines)
		return line, true
	}
}

// next reads the next line, from the script first, echoing lines the
// player didn't type at a terminal.
func (s *session) next() (string, bool) {
	if len(s.script) > 0 {
		line := s.script[0]
		s.script = s.script[1:]
		fmt.Fprintln(s.out, line)
		return line, true
	}
	if !s.input.Scan() {
		return "", false
	}
	line := s.input.Text()
	if s.echo {
		fmt.Fprintln(s.out, line)
	}
	return line, true
}

// mark starts a new decision; undo goes back to the start of one.
func (s *session) mark() { s.marks = append(s.marks, s.pos) }

// undoLast drops the lines of the current decision and of the last earlier
// decision that took any; it reports false if there is nothing to drop.
func (s *session) undoLast() bool {
	if len(s.marks) == 0 {
		return false
	}
	current := s.marks[len(s.marks)-1]
	for i := len(s.marks) - 2; i >= 0; i-- {
		if start := s.marks[i]; start < current && start < len(s.lines) {
			end := min(s.marks[i+1], current)
			if end > start {
				s.lines = s.lines[:start]
				return true
			}
		}
	}
	return false
}

func (s *session) save(path string) {
	if path == "" {
		path = fmt.Sprintf("mtgtext-seed%d-%s.txt", s.opts.seed, time.Now().Format("20060102-150405"))
	}
	if err := s.write(path); err != nil {
		fmt.Fprintf(s.out, "Couldn't save to %s: %v\n", path, err)
		return
	}
	abs, _ := filepath.Abs(path)
	fmt.Fprintf(s.out, "Saved to %s. Replay it with: mtgtext --script %s\n", abs, quote(abs))
}

func (s *session) write(path string) error {
	content := headerPrefix + s.opts.gameArgs() + "\n" + strings.Join(s.lines, "\n") + "\n"
	return os.WriteFile(path, []byte(content), 0o644)
}

// play builds the game from its seed and plays it, first replaying the
// kept lines silently.
func (s *session) play() {
	s.pos, s.replay, s.marks, s.left = 0, len(s.lines), nil, false
	s.quiet = s.replay > 0
	defer func() {
		if r := recover(); r != nil {
			path := fmt.Sprintf("mtgtext-crash-seed%d-%s.txt", s.opts.seed, time.Now().Format("20060102-150405"))
			if err := s.write(path); err == nil {
				fmt.Fprintf(s.out, "Something went wrong: %v\nThe session so far is saved in %s; replay it with --script.\n%s", r, path, debug.Stack())
			} else {
				fmt.Fprintf(s.out, "Something went wrong: %v\n%s", r, debug.Stack())
			}
		}
	}()

	yourDeck, yourName, err := s.deck(s.opts.deck, 0, "your")
	if err != nil {
		fmt.Fprintln(s.out, err)
		return
	}
	theirDeck, theirName, err := s.deck(s.opts.oppDeck, 1, "the computer's")
	if err != nil {
		fmt.Fprintln(s.out, err)
		return
	}

	interp := text.NewInterpreter(s)
	you := decision.NewSeat("You", decision.DeciderFunc(func(r decision.Request) decision.Answer {
		s.mark()
		return interp.Decide(r)
	}))
	cards := make([]ai.DeckCard, len(theirDeck))
	for i, entry := range theirDeck {
		cards[i] = ai.DeckCard{Name: entry.Name, Count: entry.Count}
	}
	opponent := ai.NewAIPlayer("Opponent", heuristic.New(ai.InferPersonalityFromDeck(cards)))
	for _, c := range tui.BuildDeckUnshuffled(yourDeck, you.PlayerID()) {
		you.AddToLibrary(c)
	}
	for _, c := range tui.BuildDeckUnshuffled(theirDeck, opponent.PlayerID()) {
		opponent.AddToLibrary(c)
	}
	var g *mage.Game
	if s.opts.as == 1 {
		g = mage.NewGame(you, opponent)
	} else {
		g = mage.NewGame(opponent, you)
	}
	s.game, s.you = g, you
	g.SetSeed(s.opts.seed)
	you.ShuffleLibrary()
	opponent.ShuffleLibrary()
	tui.DrawOpeningHand(you)
	tui.DrawOpeningHand(opponent)
	if s.replay == 0 {
		s.Tell(text.Message{text.Text(fmt.Sprintf("You play %s against the computer's %s. You go %s.", yourName, theirName, map[int]string{1: "first", 2: "second"}[s.opts.as]))})
	}
	if !s.mulligan(g, you) {
		return
	}
	ai.MulliganAI(opponent)

	decision.Attach(g, decision.AutoPriority)
	narrator := text.NewNarrator(you.PlayerID(), s.Tell)
	interp.SetNarrator(narrator)
	text.Listen(g, narrator)
	g.SetTurn(1)
	g.Run(s.opts.turns, core.Cleanup, s.opts.turns)
	if s.undo {
		return
	}
	narrator.Flush()
	s.result(g, you)
}

func (s *session) deck(path string, builtIn int, whose string) ([]tui.DeckEntry, string, error) {
	name, entries, skipped, err := loadDeck(path, builtIn)
	if err != nil {
		return nil, "", err
	}
	if len(skipped) > 0 && s.replay == 0 {
		fmt.Fprintf(s.out, "Left out of %s deck because they aren't implemented yet: %s.\n", whose, strings.Join(skipped, ", "))
	}
	return entries, name, nil
}

// mulligan offers to shuffle the opening hand away for one card fewer.
func (s *session) mulligan(g *mage.Game, you *decision.Seat) bool {
	view := text.For(g, you.PlayerID())
	for len(you.Hand()) > 1 {
		s.mark()
		hand := view.Hand(you.PlayerID())
		s.Tell(append([]text.Message{{text.Text("Your opening hand:")}}, hand[1:]...)...)
		for {
			line, ok := s.Ask(text.Message{text.Text(fmt.Sprintf("Keep this hand? It has %d cards. Say yes or no.", len(you.Hand())))})
			if !ok {
				return false
			}
			answer := strings.ToLower(strings.Trim(strings.TrimSpace(line), ".!"))
			if answer == "quit" || answer == "exit" {
				return false
			}
			if answer == "yes" || answer == "y" || answer == "keep" {
				return true
			}
			if answer == "no" || answer == "n" || answer == "mulligan" {
				break
			}
			s.Tell(text.Message{text.Text("Say yes to keep this hand, or no to shuffle it away and draw one card fewer.")})
		}
		size := len(you.Hand())
		for _, c := range you.Hand() {
			you.AddToLibrary(c)
		}
		you.SetHand(nil)
		you.ShuffleLibrary()
		for range size - 1 {
			you.DrawCard()
		}
	}
	return true
}

func (s *session) result(g *mage.Game, you *decision.Seat) {
	switch {
	case you.Quitting():
		fmt.Fprintln(s.out, "You left the game.")
	case g.IsGameOver():
		switch g.Winner() {
		case "You":
			fmt.Fprintln(s.out, "Game over: you win.")
		case "":
			fmt.Fprintln(s.out, "Game over: it's a draw.")
		default:
			fmt.Fprintf(s.out, "Game over: %s wins.\n", g.Winner())
		}
	default:
		fmt.Fprintf(s.out, "The game ended after %d turns.\n", s.opts.turns)
	}
}
