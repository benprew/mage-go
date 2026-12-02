// oracle-replay compares mage-go with a reference trace or replays a legacy XMage recording.
//
// Usage:
//
//	oracle-replay path/to/game.jsonl[.gz]
//	oracle-replay -script script.json reference.json
//	oracle-replay -script script.json -out mage-go.json
//
// Exit codes:
//
//	0 — game replayed cleanly, every PRIORITY snapshot matched
//	1 — divergence detected (single first-failure mode); diff printed to stderr
//	2 — usage / file / parse error
//	3 — unsupported replay
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	_ "github.com/benprew/mage-go/cards" // register all sets
	"github.com/benprew/mage-go/pkg/mage"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		loose   bool
		verbose bool
	)
	flag.BoolVar(&loose, "loose", true, "loose action-set match (kind+sourceName), ignoring text")
	flag.BoolVar(&verbose, "verbose", false, "print one line per PRIORITY validation")
	script := flag.String("script", "", "run a versioned duel script and compare its checkpoints")
	out := flag.String("out", "", "write the mage-go trace when running a script")
	timeout := flag.Duration("timeout", 0, "maximum replay time (0 disables the limit)")
	var trace bool
	flag.BoolVar(&trace, "trace", false, "enable mage-go priority-action debug trace (DebugPriority)")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [flags] <recording.jsonl[.gz]>\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "       %s -script script.json [-out mage-go.json] [reference.json]\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if *timeout > 0 {
		timer := time.AfterFunc(*timeout, func() {
			fmt.Fprintf(os.Stderr, "Replay exceeded %s\n", *timeout)
			os.Exit(124)
		})
		defer timer.Stop()
	}

	if trace {
		mage.DebugPriority = true
	}
	if *script != "" {
		if flag.NArg() > 1 || (flag.NArg() == 0 && *out == "") {
			flag.Usage()
			return 2
		}
		return runScript(*script, flag.Arg(0), *out)
	}
	if flag.NArg() != 1 || *out != "" {
		flag.Usage()
		return 2
	}
	return runRecording(flag.Arg(0), loose, verbose)
}

func runRecording(path string, loose, verbose bool) int {
	rdr, err := openRecording(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "open recording: %v\n", err)
		return 2
	}
	defer rdr.Close()

	meta := rdr.Meta()
	if len(meta.Players) != 2 || meta.TotalEvents < 0 {
		fmt.Fprintln(os.Stderr, "invalid recording metadata")
		return 2
	}
	fmt.Printf("Replaying %s\n  game=%s started=%s players=%s vs %s totalEvents=%d\n",
		path, meta.GameID, meta.StartedAt, meta.Players[0].Name, meta.Players[1].Name, meta.TotalEvents)

	events := make([]eventLine, 0, min(meta.TotalEvents, 1024))
	for {
		ev, err := rdr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "read events: %v\n", err)
			return 2
		}
		events = append(events, *ev)
	}
	fmt.Printf("  loaded %d events\n", len(events))

	r, err := newReplay(meta, events, loose)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build replay: %v\n", err)
		return 2
	}

	err = r.run()
	if len(r.warnings) > 0 {
		fmt.Printf("  %d action-set warning(s)\n", len(r.warnings))
		if verbose {
			for _, w := range r.warnings {
				fmt.Fprintf(os.Stderr, "  WARN %s\n", w)
			}
		}
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "DIVERGENCE: %v\n", err)
		return 1
	}

	fmt.Println("OK — replay completed cleanly")
	return 0
}
