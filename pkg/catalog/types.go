// Package catalog provides a Scryfall-sourced card metadata catalog
// covering sets from Alpha through Onslaught block. It is independent
// of the game engine (pkg/mage) and correlates by card name.
package catalog

// SetInfo holds set-level metadata from Scryfall.
type SetInfo struct {
	Code       string `json:"code"`
	Name       string `json:"name"`
	SetType    string `json:"set_type"`
	ReleasedAt string `json:"released_at"`
	CardCount  int    `json:"card_count"`
	Block      string `json:"block"`
	BlockCode  string `json:"block_code"`
}

// CardEntry holds non-overlapping printing metadata for a single card printing.
type CardEntry struct {
	Name            string `json:"name"`
	Set             string `json:"set"`
	CollectorNumber string `json:"collector_number,omitempty"`
	Rarity          string `json:"rarity,omitempty"`
	Artist          string `json:"artist,omitempty"`
	FlavorText      string `json:"flavor_text,omitempty"`
	Reserved        bool   `json:"reserved,omitempty"`
	Reprint         bool   `json:"reprint,omitempty"`
	OracleID        string `json:"oracle_id,omitempty"`
	ReleasedAt      string `json:"released_at,omitempty"`
}
