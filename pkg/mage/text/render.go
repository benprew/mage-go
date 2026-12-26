package text

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Renderer turns messages into strings for one medium.
type Renderer interface {
	Render(m Message) string
	Lines(ms []Message) string
	renderPart(p Part) string
}

// Screen renders messages for reading, keeping Oracle symbols such as {R}.
var Screen Renderer = screen{}

// Speech renders messages for text-to-speech: symbols become words ("1 red",
// "tap") and power/toughness is spelled out.
var Speech Renderer = speech{}

// Tagged wraps a renderer so that card names and turn headings are marked
// for interfaces that style them: <card>Lightning Bolt</card> and
// <turn>Turn 2, Bob's turn.</turn>. Screen and Speech never add tags.
func Tagged(r Renderer) Renderer { return tagged{r} }

type screen struct{}

func (s screen) Render(m Message) string   { return render(s, m) }
func (s screen) Lines(ms []Message) string { return lines(s, ms) }

func (screen) renderPart(p Part) string {
	switch p := p.(type) {
	case Text:
		return string(p)
	case CardName:
		return string(p)
	case Cost:
		if p == "" {
			return "no mana cost"
		}
		return string(p)
	case Rules:
		return string(p)
	case PT:
		return p.Power + "/" + p.Toughness
	case Counter:
		return counter(p, p.Kind)
	case Copies:
		return fmt.Sprintf(" ×%d", int(p))
	case Turn:
		return p.String()
	}
	return ""
}

type speech struct{}

func (s speech) Render(m Message) string   { return render(s, m) }
func (s speech) Lines(ms []Message) string { return lines(s, ms) }

func (speech) renderPart(p Part) string {
	switch p := p.(type) {
	case Text:
		return string(p)
	case CardName:
		return string(p)
	case Cost:
		return spokenCost(string(p))
	case Rules:
		return spokenRules(string(p))
	case PT:
		return fmt.Sprintf("power %s, toughness %s", spokenValue(p.Power), spokenValue(p.Toughness))
	case Counter:
		return counter(p, spokenStats(p.Kind))
	case Copies:
		return fmt.Sprintf(", %d of them", int(p))
	case Turn:
		return p.String()
	}
	return ""
}

type tagged struct{ inner Renderer }

func (t tagged) Render(m Message) string   { return render(t, m) }
func (t tagged) Lines(ms []Message) string { return lines(t, ms) }

func (t tagged) renderPart(p Part) string {
	switch p.(type) {
	case CardName:
		return "<card>" + t.inner.renderPart(p) + "</card>"
	case Turn:
		return "<turn>" + t.inner.renderPart(p) + "</turn>"
	}
	return t.inner.renderPart(p)
}

func render(r Renderer, m Message) string {
	var b strings.Builder
	for _, p := range m {
		b.WriteString(r.renderPart(p))
	}
	return b.String()
}

func lines(r Renderer, ms []Message) string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = r.Render(m)
	}
	return strings.Join(out, "\n")
}

func counter(c Counter, kind string) string {
	if c.N == 1 {
		return "a " + kind + " counter"
	}
	return fmt.Sprintf("%d %s counters", c.N, kind)
}

func spokenValue(v string) string {
	if v == "*" {
		return "star"
	}
	return v
}

var symbol = regexp.MustCompile(`\{[^}]+\}`)

// spokenCost reads a mana cost: X first, then generic, colored, colorless,
// and hybrid or Phyrexian mana, joined as a list.
func spokenCost(cost string) string {
	if cost == "" {
		return "no mana cost"
	}
	symbols := symbol.FindAllString(cost, -1)
	var items []string
	generic := 0
	hasGeneric := false
	colored := map[string]int{}
	var colorOrder []string
	add := func(name string) {
		if colored[name] == 0 {
			colorOrder = append(colorOrder, name)
		}
		colored[name]++
	}
	for _, s := range symbols {
		inner := strings.Trim(s, "{}")
		if n, err := strconv.Atoi(inner); err == nil {
			generic += n
			hasGeneric = true
			continue
		}
		switch {
		case inner == "X" || inner == "Y" || inner == "Z":
			items = append(items, inner)
		case colorNames[inner] != "":
			add(colorNames[inner])
		case strings.HasSuffix(inner, "/P"):
			items = append(items, "1 "+colorNames[strings.TrimSuffix(inner, "/P")]+" or 2 life")
		case strings.HasPrefix(inner, "2/"):
			items = append(items, "2 generic or 1 "+colorNames[strings.TrimPrefix(inner, "2/")])
		case strings.Contains(inner, "/"):
			halves := strings.SplitN(inner, "/", 2)
			add(colorNames[halves[0]] + " or " + colorNames[halves[1]])
		default:
			items = append(items, inner)
		}
	}
	if hasGeneric {
		switch {
		case generic == 0 && len(items) == 0 && len(colorOrder) == 0:
			return "0"
		case generic > 0:
			items = append(items, fmt.Sprintf("%d generic", generic))
		}
	}
	for _, name := range colorOrder {
		items = append(items, fmt.Sprintf("%d %s", colored[name], name))
	}
	return list(items)
}

var colorNames = map[string]string{
	"W": "white", "U": "blue", "B": "black", "R": "red", "G": "green",
	"C": "colorless", "S": "snow",
}

func list(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	}
	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}

var (
	symbolRun   = regexp.MustCompile(`(\{[^}]+\})+`)
	signed      = regexp.MustCompile(`([+-])(\d+|[XYZ*])/([+-])(\d+|[XYZ*])`)
	unsigned    = regexp.MustCompile(`\b(\d+)/(\d+)\b`)
	lineEndDash = regexp.MustCompile(` ?—[ \t]*(\n|$)`)
	dashes      = strings.NewReplacer(" — ", ", ", "—", ", ")
)

// spokenRules reads Oracle text: runs of symbols become costs or tap words,
// stat changes are spelled out, and dashes become pauses.
func spokenRules(rules string) string {
	var b strings.Builder
	last := 0
	for _, loc := range symbolRun.FindAllStringIndex(rules, -1) {
		b.WriteString(spokenStats(rules[last:loc[0]]))
		run := rules[loc[0]:loc[1]]
		before := b.String()
		word := spokenSymbols(run)
		if atSentenceStart(before) {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		b.WriteString(word)
		last = loc[1]
	}
	b.WriteString(spokenStats(rules[last:]))
	return spokenModes(lineEndDash.ReplaceAllString(b.String(), ":${1}"))
}

// spokenModes numbers modal bullets ("• Draw a card." becomes "Mode 1: Draw a
// card.") and turns the remaining dashes into pauses.
func spokenModes(s string) string {
	mode := 0
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		if rest, ok := strings.CutPrefix(line, "• "); ok {
			mode++
			lines[i] = fmt.Sprintf("Mode %d: %s", mode, rest)
		}
	}
	return dashes.Replace(strings.Join(lines, "\n"))
}

func spokenSymbols(run string) string {
	switch run {
	case "{T}":
		return "tap"
	case "{Q}":
		return "untap symbol"
	case "{E}":
		return "energy"
	}
	return spokenCost(run)
}

func atSentenceStart(before string) bool {
	trimmed := strings.TrimRight(before, " ")
	return trimmed == "" || strings.HasSuffix(trimmed, "\n") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(trimmed, "(")
}

func spokenStats(s string) string {
	s = signed.ReplaceAllStringFunc(s, func(m string) string {
		parts := signed.FindStringSubmatch(m)
		return sign(parts[1]) + " " + parts[2] + " " + sign(parts[3]) + " " + parts[4]
	})
	return unsigned.ReplaceAllString(s, "$1 by $2")
}

func sign(s string) string {
	if s == "+" {
		return "plus"
	}
	return "minus"
}
