package oracle

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
)

const (
	Complete    = "complete"
	Rejected    = "rejected"
	Unsupported = "unsupported"
	TurnLimit   = "turn_limit"
)

type Trace struct {
	Version     int          `json:"version"`
	Engine      string       `json:"engine"`
	Revision    string       `json:"revision,omitempty"`
	Script      string       `json:"script"`
	Status      string       `json:"status"`
	Detail      string       `json:"detail,omitempty"`
	Checkpoints []Checkpoint `json:"checkpoints"`
}

type Checkpoint struct {
	Turn     int    `json:"turn"`
	Step     string `json:"step"`
	Active   string `json:"active"`
	Priority string `json:"priority,omitempty"`
	Decision int    `json:"decision"`
	Result   string `json:"result,omitempty"`
	State    State  `json:"state"`
}

type State struct {
	Players     []PlayerState    `json:"players"`
	Battlefield []PermanentState `json:"battlefield"`
	Exile       []string         `json:"exile"`
	Stack       []StackState     `json:"stack"`
	Combat      []CombatState    `json:"combat"`
}

type PlayerState struct {
	ID        string         `json:"id"`
	Life      int            `json:"life"`
	Poison    int            `json:"poison"`
	Hand      []string       `json:"hand"`
	Library   []string       `json:"library"`
	Graveyard []string       `json:"graveyard"`
	Mana      map[string]int `json:"mana"`
}

type PermanentState struct {
	ID         string         `json:"id"`
	Name       string         `json:"name"`
	Owner      string         `json:"owner"`
	Controller string         `json:"controller"`
	Types      []string       `json:"types"`
	Subtypes   []string       `json:"subtypes"`
	Colors     []string       `json:"colors"`
	Tapped     bool           `json:"tapped"`
	PhasedOut  bool           `json:"phasedOut"`
	FaceDown   bool           `json:"faceDown"`
	Power      *int           `json:"power,omitempty"`
	Toughness  *int           `json:"toughness,omitempty"`
	Damage     int            `json:"damage"`
	AttachedTo string         `json:"attachedTo,omitempty"`
	Counters   map[string]int `json:"counters"`
}

type StackState struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	Name       string     `json:"name"`
	Source     string     `json:"source"`
	Controller string     `json:"controller"`
	Targets    [][]string `json:"targets"`
	Mode       *int       `json:"mode,omitempty"`
	X          int        `json:"x"`
}

type CombatState struct {
	Attacker string   `json:"attacker"`
	Defender string   `json:"defender"`
	Blockers []string `json:"blockers"`
	Blocked  bool     `json:"blocked"`
}

var (
	ErrInvalidTrace = errors.New("invalid trace")
	ErrUnsupported  = errors.New("unsupported replay")
)

func ParseTrace(data []byte) (Trace, error) {
	var trace Trace
	if err := decode(data, &trace); err != nil {
		return trace, err
	}
	if trace.Version != Version || trace.Engine == "" || trace.Script == "" {
		return trace, fmt.Errorf("invalid trace header")
	}
	switch trace.Status {
	case Complete:
		if len(trace.Checkpoints) == 0 || trace.Checkpoints[len(trace.Checkpoints)-1].Result == "" {
			return trace, fmt.Errorf("complete trace has no final checkpoint")
		}
	case Rejected, Unsupported:
		if trace.Detail == "" {
			return trace, fmt.Errorf("%s trace has no diagnostic", trace.Status)
		}
	default:
		return trace, fmt.Errorf("unknown trace status %q", trace.Status)
	}
	return trace, nil
}

func Compare(script Script, actual, reference Trace) error {
	if actual.Script == "" || actual.Script != script.digest || reference.Script != script.digest {
		return fmt.Errorf("%w: the checkpoints must come from this script", ErrInvalidTrace)
	}
	compared := min(len(actual.Checkpoints), len(reference.Checkpoints))
	for i := range compared {
		got, want := actual.Checkpoints[i], reference.Checkpoints[i]
		if difference := compareCheckpoint(got, want); difference != "" {
			return fmt.Errorf("checkpoint %d (T%d %s, priority %s, %s): %s",
				i+1, want.Turn, want.Step, want.Priority, script.previous(want.Decision), difference)
		}
	}
	for _, trace := range []Trace{actual, reference} {
		if trace.Status == Unsupported {
			return fmt.Errorf("%w: %s: %s", ErrUnsupported, trace.Engine, trace.Detail)
		}
		if trace.Status != Complete {
			return fmt.Errorf("%s %s after %d compared checkpoints: %s", trace.Engine, trace.Status, compared, trace.Detail)
		}
	}
	if len(actual.Checkpoints) != len(reference.Checkpoints) {
		return fmt.Errorf("checkpoint count: mage-go=%d reference=%d", len(actual.Checkpoints), len(reference.Checkpoints))
	}
	return nil
}

func (s Script) previous(next int) string {
	if next < 1 || next > len(s.Decisions) {
		return "initial state"
	}
	last := s.Decisions[next-1]
	context := "after " + s.describe(last)
	if last.Kind == "pass" {
		for _, d := range slices.Backward(s.Decisions[:next-1]) {
			if d.Turn != last.Turn || d.Step != last.Step {
				break
			}
			if d.Kind != "pass" {
				return context + " (last action " + s.describe(d) + ")"
			}
		}
	}
	return context
}

func (s Script) describe(d Decision) string {
	if d.Source != "" {
		for _, player := range s.Players {
			for _, zone := range [][]SetupCard{player.Hand, player.Library, player.Battlefield} {
				for _, card := range zone {
					if card.ID == d.Source {
						return d.String() + " [" + card.Name + "]"
					}
				}
			}
		}
	}
	return d.String()
}

func compareCheckpoint(got, want Checkpoint) string {
	return firstDiff("checkpoint", jsonValue(withoutTeardown(got)), jsonValue(withoutTeardown(want)))
}

func withoutTeardown(c Checkpoint) Checkpoint {
	if c.Result == "" || c.Result == TurnLimit {
		return c
	}
	// Some engines remove a player's cards when the game ends.
	players := make([]PlayerState, 0, len(c.State.Players))
	for _, p := range c.State.Players {
		players = append(players, PlayerState{ID: p.ID, Life: p.Life, Poison: p.Poison})
	}
	c.State = State{Players: players}
	return c
}

func jsonValue(c Checkpoint) any {
	data, err := json.Marshal(c)
	if err != nil {
		panic(err)
	}
	var result any
	if err := json.Unmarshal(data, &result); err != nil {
		panic(err)
	}
	return result
}

func firstDiff(path string, got, want any) string {
	switch want := want.(type) {
	case map[string]any:
		if got, ok := got.(map[string]any); ok {
			keys := slices.Sorted(maps.Keys(want))
			for _, key := range keys {
				if diff := firstDiff(path+"."+key, got[key], want[key]); diff != "" {
					return diff
				}
			}
			for _, key := range slices.Sorted(maps.Keys(got)) {
				if _, ok := want[key]; !ok {
					return fmt.Sprintf("%s.%s: mage-go=%v reference=<absent>", path, key, got[key])
				}
			}
			return ""
		}
	case []any:
		if got, ok := got.([]any); ok {
			for i := range min(len(got), len(want)) {
				if diff := firstDiff(path+"["+strconv.Itoa(i)+"]", got[i], want[i]); diff != "" {
					return diff
				}
			}
			if len(got) == len(want) {
				return ""
			}
			return fmt.Sprintf("%s length: mage-go=%d reference=%d", path, len(got), len(want))
		}
	default:
		if got == want {
			return ""
		}
	}
	return fmt.Sprintf("%s: mage-go=%v reference=%v", path, got, want)
}
