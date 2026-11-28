package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSyncRulings(t *testing.T) {
	dir := t.TempDir()
	oldRuling := ruling{Object: "ruling", OracleID: "removed", Source: "wotc", PublishedAt: "2020-01-01", Comment: "An old ruling."}
	newRuling := ruling{Object: "ruling", OracleID: "added", Source: "wotc", PublishedAt: "2026-11-23", Comment: "A new ruling."}
	otherRuling := ruling{Object: "ruling", OracleID: "other", Source: "scryfall", PublishedAt: "2026-11-23", Comment: "An unindexed ruling."}
	cards := []cardRulings{
		{Name: "Removed Ruling", OracleID: "removed", Rulings: []ruling{oldRuling}},
		{Name: "Added Ruling", OracleID: "added", Rulings: []ruling{}},
		{Name: "Unchanged Card", OracleID: "same", Rulings: []ruling{}},
	}
	index := make(map[string]string, len(cards))
	for i := range cards {
		card := &cards[i]
		card.RetrievedAt = "2026-01-01T00:00:00Z"
		card.RulingsURI = "https://api.scryfall.com/example"
		index[card.Name] = card.OracleID + ".json"
		writeFixture(t, filepath.Join(dir, index[card.Name]), *card)
	}
	indexPath := filepath.Join(dir, "index.json")
	writeFixture(t, indexPath, index)
	indexBefore, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}

	var bulk bytes.Buffer
	encoder := json.NewEncoder(&bulk)
	for _, item := range []ruling{newRuling, otherRuling} {
		if err := encoder.Encode(item); err != nil {
			t.Fatal(err)
		}
	}
	valid := bulk.String()
	broken := rulingsServer(t, valid+"{\n")
	if err := syncRulings(broken.Client(), broken.URL, dir); err == nil {
		t.Fatal("sync accepted a malformed bulk export")
	}
	var added cardRulings
	if err := readJSON(filepath.Join(dir, "added.json"), &added); err != nil {
		t.Fatal(err)
	}
	if added.RetrievedAt != cards[1].RetrievedAt || len(added.Rulings) != 0 {
		t.Fatalf("invalid export changed a record: %+v", added)
	}

	server := rulingsServer(t, valid)
	if err := syncRulings(server.Client(), server.URL, dir); err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]ruling{{}, {newRuling}, {}} {
		var card cardRulings
		if err := readJSON(filepath.Join(dir, cards[i].OracleID+".json"), &card); err != nil {
			t.Fatal(err)
		}
		if card.Rulings == nil || !slices.Equal(card.Rulings, want) {
			t.Errorf("%s: got rulings %+v, want %+v", card.Name, card.Rulings, want)
		}
		if card.RulingsURI != cards[i].RulingsURI || card.Name != cards[i].Name {
			t.Errorf("sync changed card metadata: %+v", card)
		}
		changed := !slices.Equal(want, cards[i].Rulings)
		if (card.RetrievedAt != cards[i].RetrievedAt) != changed {
			t.Errorf("%s: unexpected retrieval time %q", card.Name, card.RetrievedAt)
		}
	}
	indexAfter, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(indexBefore, indexAfter) {
		t.Error("sync changed the index")
	}
	if _, err := os.Stat(filepath.Join(dir, "other.json")); !os.IsNotExist(err) {
		t.Errorf("unindexed ruling created a file: %v", err)
	}
}

func writeFixture(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func rulingsServer(t *testing.T, data string) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/export" {
			out := gzip.NewWriter(w)
			if _, err := io.WriteString(out, data); err != nil {
				t.Error(err)
			}
			if err := out.Close(); err != nil {
				t.Error(err)
			}
			return
		}
		fmt.Fprintf(w, `{"updated_at":"2026-11-27T22:00:32.181+00:00","jsonl_download_uri":"http://%s/export"}`, r.Host)
	}))
	t.Cleanup(server.Close)
	return server
}
