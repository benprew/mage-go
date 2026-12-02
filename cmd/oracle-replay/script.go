package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/benprew/mage-go/internal/oracle"
)

func runScript(scriptPath, referencePath, outputPath string) int {
	if outputPath != "" && (outputPath == scriptPath || outputPath == referencePath) {
		fmt.Fprintln(os.Stderr, "trace output needs a separate path")
		return 2
	}
	data, err := os.ReadFile(scriptPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read script: %v\n", err)
		return 2
	}
	script, err := oracle.ParseScript(data)
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid script: %v\n", err)
		return 2
	}

	var reference oracle.Trace
	if referencePath != "" {
		data, err = os.ReadFile(referencePath)
		if err == nil {
			reference, err = oracle.ParseTrace(data)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "read reference trace: %v\n", err)
			return 2
		}
	}

	actual := oracle.Run(script)
	if outputPath != "" {
		if err := writeTrace(outputPath, actual); err != nil {
			fmt.Fprintf(os.Stderr, "write trace: %v\n", err)
			return 2
		}
	}
	if referencePath != "" {
		err := oracle.Compare(script, actual, reference)
		switch {
		case errors.Is(err, oracle.ErrInvalidTrace):
			fmt.Fprintf(os.Stderr, "INVALID TRACE: %v\n", err)
			return 2
		case errors.Is(err, oracle.ErrUnsupported):
			fmt.Fprintf(os.Stderr, "UNSUPPORTED: %v\n", err)
			return 3
		case err != nil:
			fmt.Fprintf(os.Stderr, "DIVERGENCE: %v\n", err)
			return 1
		}
		fmt.Printf("OK — %d checkpoints matched %s %s\n", len(actual.Checkpoints), reference.Engine, reference.Revision)
		return 0
	}
	switch actual.Status {
	case oracle.Complete:
		fmt.Printf("Wrote %d checkpoints to %s\n", len(actual.Checkpoints), outputPath)
		return 0
	case oracle.Unsupported:
		fmt.Fprintf(os.Stderr, "UNSUPPORTED: %s\n", actual.Detail)
		return 3
	default:
		fmt.Fprintf(os.Stderr, "REJECTED: %s\n", actual.Detail)
		return 1
	}
}

func writeTrace(path string, trace oracle.Trace) error {
	data, err := json.MarshalIndent(trace, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
