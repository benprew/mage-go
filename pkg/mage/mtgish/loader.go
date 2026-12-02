package mtgish

import (
	"bufio"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"

	"github.com/benprew/mage-go/pkg/mage"
)

const maxJSONLRecordSize = 1 << 20

// Loader compiles card records for one registry.
// It reuses definitions when later files contain identical records.
type Loader struct {
	mu       sync.Mutex
	registry *mage.Registry
	loaded   map[[sha256.Size]byte]string
}

// NewLoader creates a loader for the supplied registry.
func NewLoader(registry *mage.Registry) *Loader {
	return &Loader{registry: registry, loaded: make(map[[sha256.Size]byte]string)}
}

// DefaultLoader loads the embedded set records for the default registry.
var DefaultLoader = NewLoader(mage.DefaultRegistry)

// LoadJSONL reads one card per line and registers the complete batch on success.
// The source identifies the input in diagnostics.
func LoadJSONL(input io.Reader, source string, registry *mage.Registry) error {
	return NewLoader(registry).LoadJSONL(input, source)
}

// LoadJSONL reads and registers a batch of card records.
// Use the same loader for each batch that can contain reprints.
func (l *Loader) LoadJSONL(input io.Reader, source string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	scanner := bufio.NewScanner(input)
	scanner.Buffer(nil, maxJSONLRecordSize)
	var definitions []*mage.CardDefinition
	batch := make(map[[sha256.Size]byte]string)
	record := 0
	for scanner.Scan() {
		record++
		data := scanner.Bytes()
		hash := sha256.Sum256(data)
		if name := batch[hash]; name != "" {
			return &CompileError{Source: source, Code: RegistrationConflict, Message: fmt.Sprintf("card already registered: %s", name)}
		}
		if name := l.loaded[hash]; name != "" {
			batch[hash] = name
			continue
		}
		card, err := ParseMtgishJSON(data)
		if err != nil {
			return atRecord(err, source, record)
		}
		definition, err := Compile(card)
		if err != nil {
			return atRecord(err, source, record)
		}
		batch[hash] = definition.Name()
		definitions = append(definitions, definition)
	}
	if err := scanner.Err(); err != nil {
		code := IOError
		if errors.Is(err, bufio.ErrTooLong) {
			code = ResourceLimit
		}
		return &CompileError{Source: source, Record: record + 1, Code: code, Message: err.Error()}
	}
	if len(definitions) == 0 {
		return nil
	}
	if err := l.registry.RegisterDefinitions(definitions...); err != nil {
		return &CompileError{Source: source, Code: RegistrationConflict, Message: err.Error()}
	}
	maps.Copy(l.loaded, batch)
	return nil
}

func atRecord(err error, source string, record int) error {
	if diagnostic, ok := errors.AsType[*CompileError](err); ok {
		located := *diagnostic
		located.Source, located.Record = source, record
		return &located
	}
	return &CompileError{Source: source, Record: record, Code: InvalidInput, Message: err.Error()}
}
