package text

import (
	"strconv"
	"strings"
	"uuid"
)

// choice is something a player can name: names are what they may say, line
// is how it is described in a list, and owner tells apart objects that
// different players control.
type choice struct {
	names []string
	line  Message
	owner uuid.UUID
}

// matchNames returns the indexes of the choices that typed names. An exact
// name wins; otherwise each typed word must begin a word of the name, in
// order, so "bolt" names Lightning Bolt and "grizzly" names Grizzly Bears.
func matchNames(typed string, choices []choice, among []int) []int {
	want := normalize(typed)
	if want == "" {
		return nil
	}
	var exact, partial []int
	for _, i := range among {
		for _, name := range choices[i].names {
			have := normalize(name)
			if have == want {
				exact = append(exact, i)
				break
			}
			if wordsStart(have, want) {
				partial = append(partial, i)
				break
			}
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return partial
}

func normalize(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.Trim(s, ".!?")
	for _, article := range []string{"the ", "a ", "an "} {
		s = strings.TrimPrefix(s, article)
	}
	return strings.TrimSpace(s)
}

func wordsStart(name, typed string) bool {
	have, want := words(name), words(typed)
	pos := 0
	for _, w := range want {
		for pos < len(have) && !strings.HasPrefix(have[pos], w) {
			pos++
		}
		if pos == len(have) {
			return false
		}
		pos++
	}
	return len(want) > 0
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool {
		return r == ' ' || r == '-' || r == ',' || r == '\'' || r == '’' || r == ':'
	})
}

func all(choices []choice) []int {
	idx := make([]int, len(choices))
	for i := range choices {
		idx[i] = i
	}
	return idx
}

var numberWords = map[string]int{
	"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10,
	"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5, "sixth": 6, "seventh": 7, "eighth": 8, "ninth": 9, "tenth": 10,
	"zero": 0, "none": 0,
}

// parseNumber reads "2", "two", "second", "number 2", or "#2".
func parseNumber(s string) (int, bool) {
	s = normalize(s)
	s = strings.TrimPrefix(s, "number ")
	s = strings.TrimPrefix(s, "#")
	s = strings.TrimSpace(strings.TrimSuffix(s, " one"))
	if n, err := strconv.Atoi(s); err == nil {
		return n, true
	}
	n, ok := numberWords[s]
	return n, ok
}
