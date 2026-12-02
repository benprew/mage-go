package main

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestReplayPriorityChecks(t *testing.T) {
	tests := []struct {
		name      string
		edit      func([]eventLine) []eventLine
		wantError string
	}{
		{name: "matching XMage trace"},
		{
			name: "unchecked checkpoint",
			edit: func(events []eventLine) []eventLine {
				extra := events[0]
				state := *extra.Snapshot
				state.Turn = 2
				extra.Snapshot = &state
				extra.Seq = len(events) + 1
				return append(events, extra)
			},
			wantError: "before checking PRIORITY seq=21",
		},
		{
			name: "stack depth differs",
			edit: func(events []eventLine) []eventLine {
				events[0].Snapshot.Stack = []stackSnap{{Name: "Lightning Bolt"}}
				return events
			},
			wantError: "stack size: go=0 xmage=1",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			meta, events := readXMageFixture(t)
			if tt.edit != nil {
				events = tt.edit(events)
			}
			r, err := newReplay(meta, events, true)
			if err != nil {
				t.Fatal(err)
			}
			err = r.run()
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf("run() = %v, want an error containing %q", err, tt.wantError)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(r.warnings) > 0 {
				t.Fatalf("replay warnings: %v", r.warnings)
			}
		})
	}
}

func readXMageFixture(t *testing.T) (metaLine, []eventLine) {
	t.Helper()
	reader, err := openRecording("testdata/xmage/one-turn.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()

	meta := reader.Meta()
	events := make([]eventLine, 0, meta.TotalEvents)
	for {
		event, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return meta, events
		}
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, *event)
	}
}
