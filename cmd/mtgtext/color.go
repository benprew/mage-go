package main

import (
	"io"
	"os"
	"strings"
)

const (
	cardColor  = "\x1b[1;36m"
	turnColor  = "\x1b[1;33m"
	resetColor = "\x1b[0m"
)

var colors = strings.NewReplacer(
	"<card>", cardColor, "</card>", resetColor,
	"<turn>", turnColor, "</turn>", resetColor,
)

// colorWriter turns the tags of text.Tagged into terminal colors.
type colorWriter struct{ out io.Writer }

func (w colorWriter) Write(p []byte) (int, error) {
	if _, err := io.WriteString(w.out, colors.Replace(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}

// useColor decides whether to color output: "always", "never", or "auto",
// which colors an interactive terminal unless NO_COLOR is set.
func useColor(mode string, interactive bool) bool {
	switch mode {
	case "always":
		enableColor()
		return true
	case "auto":
		return interactive && os.Getenv("NO_COLOR") == "" && enableColor()
	}
	return false
}
