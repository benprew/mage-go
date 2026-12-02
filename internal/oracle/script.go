// Package oracle runs deterministically scripted duels and compares their checkpoints.
package oracle

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/benprew/mage-go/pkg/mage/core"
)

const Version = 1

type Script struct {
	Version   int           `json:"version"`
	Turns     int           `json:"turns"`
	Players   []PlayerSetup `json:"players"`
	Decisions []Decision    `json:"decisions"`
	digest    string
}

type PlayerSetup struct {
	ID          string      `json:"id"`
	Life        int         `json:"life"`
	Hand        []SetupCard `json:"hand,omitempty"`
	Library     []SetupCard `json:"library,omitempty"`
	Battlefield []SetupCard `json:"battlefield,omitempty"`
}

type SetupCard struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Decision struct {
	Turn    int        `json:"turn"`
	Step    string     `json:"step"`
	Player  string     `json:"player"`
	Kind    string     `json:"kind"`
	Source  string     `json:"source,omitempty"`
	Stack   string     `json:"stack,omitempty"`
	Ability int        `json:"ability,omitempty"`
	Targets [][]string `json:"targets,omitempty"`
	Mode    *int       `json:"mode,omitempty"`
	X       *int       `json:"x,omitempty"`
	Mana    []Payment  `json:"mana,omitempty"`
	Cards   []string   `json:"cards,omitempty"`
	Bottom  []string   `json:"bottom,omitempty"`
	Blocks  []Block    `json:"blocks,omitempty"`
	Yes     *bool      `json:"yes,omitempty"`
	Number  *int       `json:"number,omitempty"`
	Text    string     `json:"text,omitempty"`
}

type Payment struct {
	Source string `json:"source"`
	Color  string `json:"color"`
}

type Block struct {
	Blocker  string `json:"blocker"`
	Attacker string `json:"attacker"`
}

func (d Decision) String() string {
	label := fmt.Sprintf("T%d %s %s %s", d.Turn, d.Step, d.Player, d.Kind)
	if d.Source != "" {
		label += " " + d.Source
	}
	if d.Stack != "" {
		label += " (" + d.Stack + ")"
	}
	return label
}

var stableID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

func ParseScript(data []byte) (Script, error) {
	var script Script
	if err := decode(data, &script); err != nil {
		return script, err
	}
	script.digest = fmt.Sprintf("%x", sha256.Sum256(data))
	return script, script.validate()
}

func decode(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return fmt.Errorf("expected one JSON document")
	}
	return nil
}

func (s Script) validate() error {
	if s.Version != Version {
		return fmt.Errorf("script version %d is unsupported", s.Version)
	}
	if s.Turns < 1 || len(s.Players) != 2 {
		return fmt.Errorf("script needs a positive turn limit and two players")
	}
	ids := make(map[string]bool)
	addID := func(id string) error {
		if !stableID.MatchString(id) || ids[id] {
			return fmt.Errorf("invalid or duplicate ID %q", id)
		}
		ids[id] = true
		return nil
	}
	for _, player := range s.Players {
		if player.Life <= 0 {
			return fmt.Errorf("player %q needs a positive starting life total", player.ID)
		}
		if err := addID(player.ID); err != nil {
			return err
		}
		for _, zone := range [][]SetupCard{player.Hand, player.Library, player.Battlefield} {
			for _, card := range zone {
				if err := addID(card.ID); err != nil {
					return err
				}
				if strings.TrimSpace(card.Name) == "" {
					return fmt.Errorf("card %q needs a name", card.ID)
				}
			}
		}
	}
	for i, d := range s.Decisions {
		if d.Turn < 1 || d.Turn > s.Turns || !validStep(d.Step) ||
			(d.Player != s.Players[0].ID && d.Player != s.Players[1].ID) || d.Kind == "" {
			return fmt.Errorf("invalid decision %d (%s)", i+1, d)
		}
		if d.Stack != "" {
			if err := addID(d.Stack); err != nil {
				return fmt.Errorf("decision %d: %w", i+1, err)
			}
		}
		if d.Kind == "cast" && (d.Source == "" || d.Stack == "") {
			return fmt.Errorf("decision %d: a cast needs source and stack IDs", i+1)
		}
		if d.Ability < 0 || d.Mode != nil && *d.Mode < 0 || d.X != nil && *d.X < 0 {
			return fmt.Errorf("decision %d: ability, mode, and X must be nonnegative", i+1)
		}
	}
	return nil
}

func stepName(step core.PhaseStep) string {
	if step == core.EndCombat {
		return "end_combat"
	}
	return strings.ReplaceAll(strings.ToLower(step.String()), " ", "_")
}

func validStep(name string) bool {
	for _, step := range core.AllSteps() {
		if stepName(step) == name {
			return true
		}
	}
	return false
}
