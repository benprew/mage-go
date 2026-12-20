package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden transcripts in testdata/games")

// TestGoldenGames replays each saved session in testdata/games and compares
// everything the game printed with its .golden transcript. A difference means
// the engine, the AI, or the text layer now plays the game differently; if
// the change is intended, rerun with -update and review the diff.
func TestGoldenGames(t *testing.T) {
	sessions, err := filepath.Glob(filepath.Join("testdata", "games", "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) == 0 {
		t.Fatal("no sessions in testdata/games")
	}
	for _, session := range sessions {
		name := strings.TrimSuffix(filepath.Base(session), ".txt")
		t.Run(name, func(t *testing.T) {
			got := run(t, []string{"--script", session}, "")
			golden := strings.TrimSuffix(session, ".txt") + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v (run with -update to create it)", err)
			}
			if got != string(want) {
				t.Errorf("transcript differs from %s; rerun with -update if intended.\n%s", golden, firstDifference(string(want), got))
			}
		})
	}
}

// firstDifference shows the first line where two transcripts differ, with a
// little context.
func firstDifference(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	for i := 0; i < max(len(w), len(g)); i++ {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			start := max(0, i-3)
			context := strings.Join(g[start:min(i, len(g))], "\n")
			return fmt.Sprintf("line %d:\n%s\n- want: %s\n+ got:  %s", i+1, context, wl, gl)
		}
	}
	return "(no difference)"
}
