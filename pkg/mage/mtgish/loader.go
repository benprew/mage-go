package mtgish

import (
	"bufio"
	"errors"
	"io"

	"github.com/benprew/mage-go/pkg/mage"
)

const maxJSONLRecordSize = 1 << 20

// LoadJSONL reads one card per line and registers the complete batch on success.
// The source identifies the input in diagnostics.
func LoadJSONL(input io.Reader, source string, registry *mage.Registry) error {
	scanner := bufio.NewScanner(input)
	scanner.Buffer(nil, maxJSONLRecordSize)
	var definitions []*mage.CardDefinition
	record := 0
	for scanner.Scan() {
		record++
		card, err := ParseMtgishJSON(scanner.Bytes())
		if err != nil {
			return atRecord(err, source, record)
		}
		definition, err := Compile(card)
		if err != nil {
			return atRecord(err, source, record)
		}
		definitions = append(definitions, definition)
	}
	if err := scanner.Err(); err != nil {
		code := IOError
		if errors.Is(err, bufio.ErrTooLong) {
			code = ResourceLimit
		}
		return &CompileError{Source: source, Record: record + 1, Code: code, Message: err.Error()}
	}
	if err := registry.RegisterDefinitions(definitions...); err != nil {
		return &CompileError{Source: source, Code: RegistrationConflict, Message: err.Error()}
	}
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
