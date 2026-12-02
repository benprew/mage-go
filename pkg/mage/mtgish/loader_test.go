package mtgish

import (
	"errors"
	"io"
	"strings"
	"testing"
	"testing/iotest"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
)

const (
	loadTestSource = "test/mtgish.jsonl"
	loadTestRecord = `{"_OracleCard":"Card","Name":"Élan","Typeline":{"Cardtypes":["Artifact"]},"ManaCost":[{"_ManaSymbol":"ManaCostGeneric","args":0}]}`
)

func TestLoadJSONL(t *testing.T) {
	registry := mage.NewRegistry()
	second := strings.Replace(loadTestRecord, "Élan", "Lantern", 1)
	input := strings.NewReader(loadTestRecord + "\r\n" + second)
	if err := LoadJSONL(input, loadTestSource, registry); err != nil {
		t.Fatal(err)
	}
	if !registry.CardRegistered("Lantern") {
		t.Fatal("last record is missing")
	}
	card, err := registry.CreateCard("Élan")
	if err != nil {
		t.Fatal(err)
	}
	owner := uuid.New()
	instance, err := registry.CreateInstance("Elan", owner)
	if err != nil {
		t.Fatal(err)
	}
	if instance.Owner() != owner || instance.ID() == card.ID() || instance.Definition() != card.Definition() {
		t.Fatal("exact and folded lookups must create separate instances from the same definition")
	}
}

func TestLoaderReusesReprints(t *testing.T) {
	registry := mage.NewRegistry()
	loader := NewLoader(registry)
	if err := loader.LoadJSONL(strings.NewReader(loadTestRecord), "first/mtgish.jsonl"); err != nil {
		t.Fatal(err)
	}
	original, err := registry.CreateCard("Élan")
	if err != nil {
		t.Fatal(err)
	}
	second := strings.Replace(loadTestRecord, "Élan", "Lantern", 1)
	if err := loader.LoadJSONL(strings.NewReader(loadTestRecord+"\n"+second), "second/mtgish.jsonl"); err != nil {
		t.Fatal(err)
	}
	reprint, err := registry.CreateInstance("Elan", uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if reprint.ID() == original.ID() || reprint.Definition() != original.Definition() || !registry.CardRegistered("Lantern") {
		t.Fatal("both set files must load with one shared definition for the reprint")
	}

	third := strings.Replace(loadTestRecord, "Élan", "Pendant", 1)
	conflict := strings.Replace(loadTestRecord, `"args":0`, `"args":1`, 1)
	for _, badRecords := range []string{conflict, loadTestRecord + "\n" + loadTestRecord} {
		err := loader.LoadJSONL(strings.NewReader(third+"\n"+badRecords), "third/mtgish.jsonl")
		diagnostic, ok := errors.AsType[*CompileError](err)
		if !ok || diagnostic.Code != RegistrationConflict || !strings.Contains(diagnostic.Message, "Élan") {
			t.Fatalf("expected a registration conflict for Élan, got %v", err)
		}
		if registry.CardRegistered("Pendant") {
			t.Fatal("the conflicting file published a new definition")
		}
	}
	if err := loader.LoadJSONL(strings.NewReader(third+"\n"+loadTestRecord), "third/mtgish.jsonl"); err != nil {
		t.Fatal(err)
	}
	if !registry.CardRegistered("Pendant") {
		t.Fatal("the new definition is missing after a successful retry")
	}
}

func TestLoadJSONLFailureIsAtomic(t *testing.T) {
	unsupported := `{"_OracleCard":"Card","Name":"Unsupported","Typeline":{"Cardtypes":["Instant"]},"ManaCost":[{"_ManaSymbol":"ManaCostW"}],"Rules":[{"_Rule":"SpellActions","args":{"_Actions":"ActionList","args":[{"_Action":"Scry","args":{"_GameNumber":"Integer","args":1}}]}}]}`
	readErr := errors.New("read failed")
	for _, tt := range []struct {
		name    string
		tail    io.Reader
		code    DiagnosticCode
		record  int
		card    string
		path    string
		message string
	}{
		{name: "malformed record", tail: strings.NewReader("{"), code: InvalidInput, record: 2},
		{name: "unsupported child", tail: strings.NewReader(unsupported), code: UnsupportedConstruct, record: 2, card: "Unsupported", path: "/Rules/0/args/args/0"},
		{name: "duplicate name", tail: strings.NewReader(loadTestRecord), code: RegistrationConflict, message: "Élan"},
		{name: "folded factory conflict", tail: strings.NewReader(strings.Replace(loadTestRecord, "Élan", "Ríng", 1)), code: RegistrationConflict, message: "Ring"},
		{name: "long record", tail: strings.NewReader(strings.Repeat(" ", 1<<20)), code: ResourceLimit, record: 2},
		{name: "read error", tail: iotest.ErrReader(readErr), code: IOError, record: 2, message: readErr.Error()},
	} {
		t.Run(tt.name, func(t *testing.T) {
			registry := mage.NewRegistry()
			registry.Register("Ring", func() *mage.Card { return mage.NewArtifact("Ring", "{1}") })
			input := io.MultiReader(strings.NewReader(loadTestRecord+"\n"), tt.tail)
			err := LoadJSONL(input, loadTestSource, registry)
			diagnostic, ok := errors.AsType[*CompileError](err)
			if !ok {
				t.Fatalf("got %v, want *CompileError", err)
			}
			if diagnostic.Source != loadTestSource || diagnostic.Code != tt.code || diagnostic.Record != tt.record ||
				diagnostic.Card != tt.card || diagnostic.Path != tt.path || !strings.Contains(diagnostic.Message, tt.message) {
				t.Fatalf("unexpected diagnostic: %+v", diagnostic)
			}
			if names := registry.RegisteredCardNames(); len(names) != 1 || names[0] != "Ring" {
				t.Fatalf("registry changed after failed load: %v", names)
			}
		})
	}
}
