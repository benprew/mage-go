package oracle

import (
	"errors"
	"os"
	"strings"
	"testing"

	_ "github.com/benprew/mage-go/cards"
)

func TestScriptedCounterspell(t *testing.T) {
	script := counterspellScript(t)
	trace := Run(script)
	if trace.Status != Complete {
		t.Fatalf("run = %s: %s", trace.Status, trace.Detail)
	}
	var sawResponse bool
	for _, checkpoint := range trace.Checkpoints {
		stack := checkpoint.State.Stack
		if len(stack) != 2 {
			continue
		}
		sawResponse = true
		if stack[0].ID != "bolt-spell" || stack[1].ID != "counter-spell" || stack[1].Targets[0][0] != "bolt-spell" {
			t.Fatalf("stack = %+v", stack)
		}
	}
	if !sawResponse {
		t.Fatal("no checkpoint contains both spells")
	}
	last := trace.Checkpoints[len(trace.Checkpoints)-1]
	if last.Result != TurnLimit || last.State.Players[1].Life != 20 || len(last.State.Stack) != 0 {
		t.Fatalf("final checkpoint = %+v", last)
	}
	for _, permanent := range last.State.Battlefield {
		if permanent.ID == "island-spare" && permanent.Tapped {
			t.Fatal("the script did not pay with island-spare")
		}
	}
}

func TestScriptMissingManaChoiceCannotPass(t *testing.T) {
	script := counterspellScript(t)
	for i := range script.Decisions {
		if script.Decisions[i].Stack == "counter-spell" {
			script.Decisions[i].Mana = script.Decisions[i].Mana[:1]
		}
	}
	trace := Run(script)
	if trace.Status != Rejected || !strings.Contains(trace.Detail, "counter-spell") {
		t.Fatalf("run = %s: %s, want rejected counter-spell", trace.Status, trace.Detail)
	}
}

func counterspellScript(t *testing.T) Script {
	t.Helper()
	return readScript(t, "counterspell")
}

func TestXMageTraces(t *testing.T) {
	for _, name := range []string{"counterspell", "combat-and-shuffle", "modes-and-choices"} {
		t.Run(name, func(t *testing.T) {
			script := readScript(t, name)
			reference := readTrace(t, name)
			actual := Run(script)
			if err := Compare(script, actual, reference); err != nil {
				t.Fatal(err)
			}
			if name == "combat-and-shuffle" {
				last := len(reference.Checkpoints) - 1
				reference.Checkpoints[last].Result = "winner:B"
				if err := Compare(script, actual, reference); err == nil || !strings.Contains(err.Error(), "checkpoint.result: mage-go=winner:A reference=winner:B") {
					t.Fatalf("outcome mismatch = %v", err)
				}
			}
		})
	}
}

func TestFirstDivergenceIncludesActionAndField(t *testing.T) {
	script := counterspellScript(t)
	actual := Run(script)
	reference := readTrace(t, "counterspell")
	for _, c := range reference.Checkpoints {
		if len(c.State.Stack) == 2 {
			c.State.Stack[1].Targets[0][0] = "B"
			break
		}
	}
	err := Compare(script, actual, reference)
	if err == nil || !strings.Contains(err.Error(), "after T1 precombat_main B cast counter") ||
		!strings.Contains(err.Error(), "checkpoint.state.stack[1].targets[0][0]: mage-go=bolt-spell reference=B") {
		t.Fatalf("target mismatch = %v", err)
	}
}

func TestUnsupportedReplayDoesNotPass(t *testing.T) {
	script := counterspellScript(t)
	actual := Run(script)
	reference := readTrace(t, "counterspell")
	actual.Status = Unsupported
	actual.Detail = "unavailable choice"
	err := Compare(script, actual, reference)
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("unsupported compare = %v", err)
	}
}

func TestMissingResolutionChoiceIsUnsupported(t *testing.T) {
	script := readScript(t, "modes-and-choices")
	for i, d := range script.Decisions {
		if d.Kind == "select" {
			script.Decisions = append(script.Decisions[:i], script.Decisions[i+1:]...)
			break
		}
	}
	trace := Run(script)
	if trace.Status != Unsupported || !strings.Contains(trace.Detail, "B requires select") {
		t.Fatalf("missing resolution choice = %s: %s", trace.Status, trace.Detail)
	}
}

func readScript(t *testing.T, name string) Script {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	script, err := ParseScript(data)
	if err != nil {
		t.Fatal(err)
	}
	return script
}

func readTrace(t *testing.T, name string) Trace {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name + ".xmage.json")
	if err != nil {
		t.Fatal(err)
	}
	trace, err := ParseTrace(data)
	if err != nil {
		t.Fatal(err)
	}
	return trace
}
