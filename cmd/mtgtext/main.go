// Command mtgtext plays Magic against the computer by typing (or speaking)
// plain commands. Every game is reproducible from its seed and the lines
// typed, which also makes it a way to test the rules engine.
//
//	mtgtext [--seed N] [--deck FILE.dck] [--opp-deck FILE.dck] [--as 1|2]
//	        [--turns N] [--speech] [--color auto|always|never] [--script FILE]
//
// A session saved with "save" starts with a "#!mtgtext <options>" line; run
// it with --script to replay it, then keep playing.
package main

import (
	"bufio"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"strings"

	_ "github.com/benprew/mage-go/cards"
	"github.com/benprew/mage-go/internal/scenario"
	"github.com/benprew/mage-go/internal/tui"
	"github.com/benprew/mage-go/pkg/mage"
)

const headerPrefix = "#!mtgtext "

type options struct {
	seed    uint64
	deck    string
	oppDeck string
	as      int
	turns   int
	speech  bool
	color   string
	script  string
}

// gameArgs are the options that set up a game, as command-line arguments.
func (o options) gameArgs() string {
	args := fmt.Sprintf("--seed %d --as %d --turns %d", o.seed, o.as, o.turns)
	if o.deck != "" {
		args += " --deck " + quote(o.deck)
	}
	if o.oppDeck != "" {
		args += " --opp-deck " + quote(o.oppDeck)
	}
	return args
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t") {
		return `"` + s + `"`
	}
	return s
}

var argPattern = regexp.MustCompile(`"([^"]*)"|(\S+)`)

// parseOptions reads the options; a --script file's header supplies the
// game's options, and arguments given here win.
func parseOptions(args []string) (options, error) {
	header, err := scriptHeader(args)
	if err != nil {
		return options{}, err
	}
	var o options
	fs := flag.NewFlagSet("mtgtext", flag.ContinueOnError)
	fs.Uint64Var(&o.seed, "seed", 0, "game seed (0 picks one)")
	fs.StringVar(&o.deck, "deck", "", "your deck, a .dck file (default: a built-in WG Aggro deck)")
	fs.StringVar(&o.oppDeck, "opp-deck", "", "the computer's deck, a .dck file (default: a built-in RB Burn deck)")
	fs.IntVar(&o.as, "as", 1, "play first (1) or second (2)")
	fs.IntVar(&o.turns, "turns", 100, "end the game after this many turns")
	fs.BoolVar(&o.speech, "speech", false, "write for text-to-speech: symbols become words")
	fs.StringVar(&o.color, "color", "auto", "color card names and turns: auto, always, or never")
	fs.StringVar(&o.script, "script", "", `read commands from a file first ("-" for standard input)`)
	if err := fs.Parse(append(header, args...)); err != nil {
		return options{}, err
	}
	if o.as != 1 && o.as != 2 {
		return options{}, fmt.Errorf("--as must be 1 or 2")
	}
	if o.color != "auto" && o.color != "always" && o.color != "never" {
		return options{}, fmt.Errorf("--color must be auto, always, or never")
	}
	if o.seed == 0 {
		o.seed = rand.Uint64N(1_000_000) + 1
	}
	return o, nil
}

// scriptHeader returns the options in the first line of the --script file,
// if it was saved by mtgtext.
func scriptHeader(args []string) ([]string, error) {
	path := ""
	for i, arg := range args {
		if (arg == "--script" || arg == "-script") && i+1 < len(args) && args[i+1] != "-" {
			path = args[i+1]
		}
	}
	if path == "" {
		return nil, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	line, _ := bufio.NewReader(f).ReadString('\n')
	rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), headerPrefix)
	if !ok {
		return nil, nil
	}
	var header []string
	for _, m := range argPattern.FindAllStringSubmatch(rest, -1) {
		header = append(header, m[1]+m[2])
	}
	return header, nil
}

// loadDeck reads a .dck file, or returns the built-in deck when path is
// empty. Cards the engine doesn't implement are left out and reported.
func loadDeck(path string, builtIn int) (name string, entries []tui.DeckEntry, skipped []string, err error) {
	if path == "" {
		return tui.Archetypes[builtIn].Name, tui.Archetypes[builtIn].Entries, nil, nil
	}
	deck, err := scenario.ParseDCKDeck(path)
	if err != nil {
		return "", nil, nil, err
	}
	for _, entry := range deck.MainCards {
		if _, err := mage.CreateCard(entry.Name); err != nil {
			skipped = append(skipped, entry.Name)
			continue
		}
		entries = append(entries, tui.DeckEntry{Name: entry.Name, Count: entry.Count})
	}
	if len(entries) == 0 {
		return "", nil, skipped, fmt.Errorf("%s has no cards this engine can play", path)
	}
	return deck.Name, entries, skipped, nil
}

func main() {
	opts, err := parseOptions(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	info, _ := os.Stdin.Stat()
	interactive := info != nil && info.Mode()&os.ModeCharDevice != 0
	os.Exit(newSession(opts, os.Stdin, os.Stdout, interactive).run())
}
