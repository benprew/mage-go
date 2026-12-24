// fetchrulings updates the local rulings snapshot from Scryfall.
package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const bulkRulingsURL = "https://api.scryfall.com/bulk-data/rulings"

type bulkExport struct {
	UpdatedAt   time.Time `json:"updated_at"`
	DownloadURI string    `json:"jsonl_download_uri"`
}

type ruling struct {
	Object      string `json:"object"`
	OracleID    string `json:"oracle_id"`
	Source      string `json:"source"`
	PublishedAt string `json:"published_at"`
	Comment     string `json:"comment"`
}

type cardRulings struct {
	Name        string   `json:"name"`
	OracleID    string   `json:"oracle_id"`
	RulingsURI  string   `json:"rulings_uri"`
	RetrievedAt string   `json:"retrieved_at"`
	Rulings     []ruling `json:"rulings"`
}

func main() {
	dir := flag.String("dir", "cards/rulings", "directory with the rulings index and card files")
	flag.Parse()
	if flag.NArg() != 0 {
		flag.Usage()
		os.Exit(1)
	}
	client := &http.Client{Timeout: time.Minute}
	if err := syncRulings(client, bulkRulingsURL, *dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func syncRulings(client *http.Client, metadataURL, dir string) error {
	cards, err := readIndexedCards(dir)
	if err != nil {
		return err
	}
	export, err := fetchBulkExport(client, metadataURL)
	if err != nil {
		return err
	}
	body, err := get(client, export.DownloadURI)
	if err != nil {
		return err
	}
	defer body.Close()
	latest, err := readBulkRulings(body, cards)
	if err != nil {
		return fmt.Errorf("read bulk rulings: %w", err)
	}

	retrievedAt := time.Now().UTC().Format(time.RFC3339)
	changed := 0
	for id, card := range cards {
		if slices.Equal(card.Rulings, latest[id]) {
			continue
		}
		card.Rulings = append([]ruling{}, latest[id]...)
		card.RetrievedAt = retrievedAt
		path := filepath.Join(dir, id+".json")
		if err := replaceCardFile(path, card); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
		changed++
	}
	fmt.Printf("Checked %d cards against the Scryfall export from %s. Updated %d files.\n",
		len(cards), export.UpdatedAt.UTC().Format(time.RFC3339), changed)
	return nil
}

func readIndexedCards(dir string) (map[string]cardRulings, error) {
	var index map[string]string
	if err := readJSON(filepath.Join(dir, "index.json"), &index); err != nil {
		return nil, err
	}
	if len(index) == 0 {
		return nil, fmt.Errorf("rulings index in %s is empty", dir)
	}

	cards := make(map[string]cardRulings, len(index))
	for _, filename := range index {
		if !filepath.IsLocal(filename) || filepath.Base(filename) != filename {
			return nil, fmt.Errorf("invalid filename %q in rulings index", filename)
		}
		var card cardRulings
		path := filepath.Join(dir, filename)
		if err := readJSON(path, &card); err != nil {
			return nil, err
		}
		if card.OracleID == "" || filename != card.OracleID+".json" || card.Rulings == nil {
			return nil, fmt.Errorf("invalid card rulings record in %s", path)
		}
		cards[card.OracleID] = card
	}
	return cards, nil
}

func readJSON(path string, target any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, target); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func fetchBulkExport(client *http.Client, url string) (bulkExport, error) {
	var export bulkExport
	body, err := get(client, url)
	if err != nil {
		return export, err
	}
	defer body.Close()
	if err := json.NewDecoder(body).Decode(&export); err != nil {
		return export, fmt.Errorf("decode bulk export metadata: %w", err)
	}
	if export.UpdatedAt.IsZero() || export.DownloadURI == "" {
		return export, fmt.Errorf("bulk export metadata lacks an update time or JSONL download URL")
	}
	return export, nil
}

func get(client *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequest(http.MethodGet, url, http.NoBody)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "mage-go/fetchrulings (github.com/benprew/mage-go)")
	req.Header.Set("Accept", "application/json;q=0.9,*/*;q=0.8")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

func readBulkRulings(body io.Reader, cards map[string]cardRulings) (map[string][]ruling, error) {
	decompressed, err := gzip.NewReader(body)
	if err != nil {
		return nil, err
	}
	defer decompressed.Close()
	latest := make(map[string][]ruling)
	scanner := bufio.NewScanner(decompressed)
	line := 0
	for scanner.Scan() {
		line++
		var item ruling
		if err := json.Unmarshal(scanner.Bytes(), &item); err != nil {
			return nil, fmt.Errorf("decode line %d: %w", line, err)
		}
		if item.Object != "ruling" || item.OracleID == "" || item.Source == "" || item.PublishedAt == "" || item.Comment == "" {
			return nil, fmt.Errorf("invalid ruling on line %d", line)
		}
		if _, tracked := cards[item.OracleID]; tracked {
			latest[item.OracleID] = append(latest[item.OracleID], item)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if line == 0 {
		return nil, fmt.Errorf("bulk export is empty")
	}
	return latest, nil
}

func replaceCardFile(path string, card cardRulings) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".rulings-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	defer file.Close()

	enc := json.NewEncoder(file)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(card); err != nil {
		return err
	}
	if err := file.Chmod(0o644); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
