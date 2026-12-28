package mage

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/benprew/mage-go/pkg/mage/core"
)

const maxFuzzManaSources = 4

const (
	fuzzCostColorless byte = iota
	fuzzCostWhite
	fuzzCostBlue
	fuzzCostBlack
	fuzzCostRed
	fuzzCostGreen
	fuzzCostGeneric
	fuzzCostWhiteBlue
	fuzzCostBlueRed
)

const (
	fuzzScoreMask = 3
	fuzzDouble    = 1 << 2
	fuzzCombine   = 1 << 3
	fuzzCostsC    = 1 << 4
)

type fuzzManaCounts [core.AnyColor]int

// FuzzSolveMana compares the solver with an exhaustive search of small mana pools and tap plans.
func FuzzSolveMana(f *testing.F) {
	const (
		c = byte(core.Colorless)
		w = byte(core.White)
		u = byte(core.Blue)
		r = byte(core.Red)
		g = byte(core.Green)
	)
	var empty []byte
	f.Add([]byte{fuzzCostGeneric, fuzzCostRed}, empty, []byte{1 << r, 1, 1 << g, 1})
	f.Add([]byte{fuzzCostRed}, empty, empty)
	f.Add([]byte{fuzzCostWhite, fuzzCostBlue}, empty, []byte{1<<w | 1<<u, 0, 1 << w, 1})
	f.Add([]byte{fuzzCostWhite, fuzzCostBlue, fuzzCostGreen}, empty, []byte{1<<w | 1<<u, 0, 1<<u | 1<<g, 0, 1 << w, 1})
	f.Add(empty, empty, []byte{1 << w, 0})

	for _, manaType := range []byte{c, w, u, byte(core.Black), r, g} {
		f.Add([]byte{fuzzCostGeneric}, []byte{manaType}, empty)
	}
	f.Add([]byte{fuzzCostGeneric, fuzzCostRed}, []byte{r, c}, empty)
	f.Add([]byte{fuzzCostColorless}, []byte{r}, empty)
	f.Add([]byte{fuzzCostRed}, []byte{c}, empty)
	f.Add([]byte{fuzzCostColorless, fuzzCostGeneric}, []byte{c}, empty)
	f.Add([]byte{fuzzCostColorless, fuzzCostGeneric}, []byte{c, r}, empty)
	f.Add([]byte{fuzzCostColorless, fuzzCostGeneric}, []byte{c, c}, empty)
	f.Add([]byte{fuzzCostColorless, fuzzCostColorless}, empty, []byte{1 << c, fuzzDouble})
	f.Add([]byte{fuzzCostColorless, fuzzCostWhite}, empty, []byte{1<<c | 1<<w, 0, 1 << c, 1})
	f.Add([]byte{fuzzCostColorless, fuzzCostWhite}, empty, []byte{1<<c | 1<<w, fuzzCombine})
	f.Add([]byte{fuzzCostColorless}, empty, []byte{0, 0})

	f.Add([]byte{fuzzCostColorless, fuzzCostBlueRed, fuzzCostWhiteBlue}, []byte{c, r, u}, empty)
	f.Add([]byte{fuzzCostWhite, fuzzCostBlue}, empty, []byte{0, fuzzDouble})
	f.Add([]byte{fuzzCostWhite, fuzzCostBlue}, empty, []byte{0, fuzzDouble | fuzzCombine})
	f.Add([]byte{fuzzCostRed}, empty, []byte{1 << r, fuzzCostsC, 1 << c, 0})
	f.Add([]byte{fuzzCostColorless, fuzzCostRed}, empty, []byte{1 << r, fuzzCostsC, 1 << c, 0})
	f.Add([]byte{fuzzCostGeneric, fuzzCostGeneric}, empty, []byte{1 << c, fuzzDouble | 2, 1 << r, 0, 1 << r, 0})

	f.Fuzz(func(t *testing.T, costData, poolData, sourceData []byte) {
		cost := fuzzManaCost(t, costData)
		var pool fuzzManaCounts
		for _, data := range poolData[:min(len(poolData), 8)] {
			pool[data%byte(core.AnyColor)]++
		}
		in := ManaSolverInputs{Pool: NewManaPool(), Cost: cost}
		for color, amount := range pool {
			in.Pool.Add(core.Color(color), amount)
		}
		in.Sources, in.Scores = fuzzManaSources(sourceData)
		options := fuzzManaOptions(in.Sources)
		want, payable := exhaustiveFuzzManaPlan(options, in.Scores, pool, cost)

		before := in.Pool.SnapshotPool()
		solution, err := SolveMana(in)
		if (err == nil) != payable {
			t.Fatalf("SolveMana for %s with pool %v, sources %+v, and scores %v: error = %v, want payable = %t",
				cost, pool, in.Sources, in.Scores, err, payable)
		}
		if payable {
			if got := checkFuzzManaPlan(t, in, options, solution, pool); got != want {
				t.Fatalf("tap plan %+v has score %d and %d taps, want score %d and %d taps",
					solution.SourcesToTap, got.score, got.taps, want.score, want.taps)
			}
		} else if solution != nil {
			t.Fatalf("SolveMana returned a plan for unpayable cost %s: %+v", cost, solution)
		}
		if got := CanSolveMana(in); got != payable {
			t.Fatalf("CanSolveMana for %s with pool %v = %t, want %t", cost, pool, got, payable)
		}
		if !slices.Equal(in.Pool.SnapshotPool(), before) {
			t.Fatal("solver changed the input mana pool")
		}
	})
}

func fuzzManaCost(t *testing.T, data []byte) core.ManaCost {
	t.Helper()
	symbols := [...]string{
		fuzzCostColorless: "{C}",
		fuzzCostWhite:     "{W}",
		fuzzCostBlue:      "{U}",
		fuzzCostBlack:     "{B}",
		fuzzCostRed:       "{R}",
		fuzzCostGreen:     "{G}",
		fuzzCostGeneric:   "{1}",
		fuzzCostWhiteBlue: "{W/U}",
		fuzzCostBlueRed:   "{U/R}",
	}
	var counts [len(symbols)]int
	var raw strings.Builder
	var hybrid []core.HybridSymbol
	for _, value := range data[:min(len(data), 8)] {
		pip := value % byte(len(symbols))
		counts[pip]++
		raw.WriteString(symbols[pip])
		switch pip {
		case fuzzCostWhiteBlue:
			hybrid = append(hybrid, core.HybridSymbol{A: core.White, B: core.Blue})
		case fuzzCostBlueRed:
			hybrid = append(hybrid, core.HybridSymbol{A: core.Blue, B: core.Red})
		}
	}
	want := core.ManaCost{
		Generic:   counts[fuzzCostGeneric],
		Colorless: counts[fuzzCostColorless],
		White:     counts[fuzzCostWhite],
		Blue:      counts[fuzzCostBlue],
		Black:     counts[fuzzCostBlack],
		Red:       counts[fuzzCostRed],
		Green:     counts[fuzzCostGreen],
		Hybrid:    hybrid,
	}
	cost := core.ParseManaCost(raw.String())
	if !reflect.DeepEqual(cost, want) {
		t.Fatalf("ParseManaCost(%q) = %#v, want %#v", raw.String(), cost, want)
	}
	if roundTrip := core.ParseManaCost(cost.String()); !reflect.DeepEqual(roundTrip, want) {
		t.Fatalf("ParseManaCost(%q) after formatting %q = %#v, want %#v", cost.String(), raw.String(), roundTrip, want)
	}
	return cost
}

func fuzzManaSources(data []byte) ([]manaSourceInfo, []int) {
	var sources []manaSourceInfo
	var scores []int
	for i := 0; i < min(len(data), 2*maxFuzzManaSources); i += 2 {
		// The first byte selects mana types. The second byte selects the amount, ability, cost, and score.
		var flags byte
		if i+1 < len(data) {
			flags = data[i+1]
		}
		amount := 1
		if flags&fuzzDouble != 0 {
			amount = 2
		}
		source := manaSourceInfo{PermanentID: uuid.UUID{byte(len(sources) + 1)}}
		var productions []ManaProduction
		for color := range core.AnyColor {
			if data[i]&(1<<color) != 0 {
				productions = append(productions, ManaProduction{Color: color, Amount: amount})
				source.Colors = append(source.Colors, color)
			}
		}
		if len(productions) == 0 {
			productions = []ManaProduction{{Color: core.AnyColor, Amount: amount, AnyCombination: flags&fuzzCombine != 0}}
			source.Colors = core.Colors()
		}
		addAbility := func(productions []ManaProduction) {
			ability := manaSourceAbility{
				AbilityIndex:    2*len(source.Abilities) + 1,
				Productions:     productions,
				Interchangeable: true,
			}
			if flags&fuzzCostsC != 0 {
				ability.ManaCost.Colorless = 1
			}
			source.Abilities = append(source.Abilities, ability)
		}
		if flags&fuzzCombine != 0 {
			addAbility(productions)
		} else {
			for _, production := range productions {
				addAbility([]ManaProduction{production})
			}
		}
		sources = append(sources, source)
		scores = append(scores, int(flags&fuzzScoreMask))
	}
	return sources, scores
}

type fuzzManaOption struct {
	abilityIndex  int
	output        fuzzManaCounts
	colorlessCost int
}

func (option fuzzManaOption) activate(pool fuzzManaCounts) (fuzzManaCounts, bool) {
	if pool[core.Colorless] < option.colorlessCost {
		return pool, false
	}
	pool[core.Colorless] -= option.colorlessCost
	for color, amount := range option.output {
		pool[color] += amount
	}
	return pool, true
}

func fuzzManaOptions(sources []manaSourceInfo) [][]fuzzManaOption {
	options := make([][]fuzzManaOption, len(sources))
	for i, source := range sources {
		for _, ability := range source.Abilities {
			for _, output := range fuzzManaOutputs(ability.Productions) {
				options[i] = append(options[i], fuzzManaOption{
					abilityIndex:  ability.AbilityIndex,
					output:        output,
					colorlessCost: ability.ManaCost.Colorless,
				})
			}
		}
	}
	return options
}

func fuzzManaOutputs(productions []ManaProduction) []fuzzManaCounts {
	// Each generated ability has fixed outputs or one choice of color.
	production := productions[0]
	if production.Color != core.AnyColor {
		var output fuzzManaCounts
		for _, production := range productions {
			output[production.Color] += production.Amount
		}
		return []fuzzManaCounts{output}
	}
	var outputs []fuzzManaCounts
	for color := core.White; color < core.AnyColor; color++ {
		if production.AnyCombination && production.Amount == 2 {
			for second := color; second < core.AnyColor; second++ {
				var output fuzzManaCounts
				output[color]++
				output[second]++
				outputs = append(outputs, output)
			}
		} else {
			var output fuzzManaCounts
			output[color] = production.Amount
			outputs = append(outputs, output)
		}
	}
	return outputs
}

type fuzzManaRank struct {
	score int
	taps  int
}

func (rank fuzzManaRank) less(other fuzzManaRank) bool {
	return rank.score < other.score || rank.score == other.score && rank.taps < other.taps
}

// exhaustiveFuzzManaPlan tries each unused source and each legal output.
func exhaustiveFuzzManaPlan(options [][]fuzzManaOption, scores []int, pool fuzzManaCounts, cost core.ManaCost) (fuzzManaRank, bool) {
	type state struct {
		pool fuzzManaCounts
		used uint8
	}
	var best fuzzManaRank
	found := false
	seen := make(map[state]bool)
	var search func(fuzzManaCounts, uint8, fuzzManaRank)
	search = func(pool fuzzManaCounts, used uint8, rank fuzzManaRank) {
		if found && !rank.less(best) {
			return
		}
		if pool.covers(cost) {
			best, found = rank, true
			return
		}
		key := state{pool: pool, used: used}
		if seen[key] {
			return
		}
		seen[key] = true
		for index, choices := range options {
			bit := uint8(1 << index)
			if used&bit != 0 {
				continue
			}
			for _, choice := range choices {
				next, ok := choice.activate(pool)
				if ok {
					search(next, used|bit, fuzzManaRank{score: rank.score + scores[index], taps: rank.taps + 1})
				}
			}
		}
	}
	search(pool, 0, fuzzManaRank{})
	return best, found
}

func (pool fuzzManaCounts) covers(cost core.ManaCost) bool {
	fixed := fuzzManaCounts{
		core.Colorless: cost.Colorless,
		core.White:     cost.White,
		core.Blue:      cost.Blue,
		core.Black:     cost.Black,
		core.Red:       cost.Red,
		core.Green:     cost.Green,
	}
	remaining := 0
	for manaType, need := range fixed {
		if pool[manaType] < need {
			return false
		}
		pool[manaType] -= need
		remaining += pool[manaType]
	}
	// Any mana left after the fixed and hybrid requirements can pay the generic cost.
	return remaining-len(cost.Hybrid) >= cost.Generic && pool.coversHybrids(cost.Hybrid)
}

func (pool fuzzManaCounts) coversHybrids(hybrids []core.HybridSymbol) bool {
	if len(hybrids) == 0 {
		return true
	}
	for _, color := range [...]core.Color{hybrids[0].A, hybrids[0].B} {
		if pool[color] == 0 {
			continue
		}
		pool[color]--
		if pool.coversHybrids(hybrids[1:]) {
			return true
		}
		pool[color]++
	}
	return false
}

func checkFuzzManaPlan(t *testing.T, in ManaSolverInputs, options [][]fuzzManaOption, solution *ManaSolution, pool fuzzManaCounts) fuzzManaRank {
	t.Helper()
	if solution == nil {
		t.Fatal("SolveMana returned no tap plan for a payable cost")
	}
	var tapped [maxFuzzManaSources]bool
	rank := fuzzManaRank{taps: len(solution.SourcesToTap)}
	for _, tap := range solution.SourcesToTap {
		index := slices.IndexFunc(in.Sources, func(source manaSourceInfo) bool {
			return source.PermanentID == tap.PermanentID
		})
		if index < 0 || tapped[index] {
			t.Fatalf("tap plan uses an unknown or previously tapped source: %+v", tap)
		}
		tapped[index] = true
		rank.score += in.Scores[index]

		var output fuzzManaCounts
		for _, production := range tap.Productions {
			if production.Color < core.Colorless || production.Color >= core.AnyColor ||
				production.Amount <= 0 || production.AnyCombination || production.Restriction != nil {
				t.Fatalf("tap plan has invalid production: %+v", production)
			}
			output[production.Color] += production.Amount
		}
		choiceIndex := slices.IndexFunc(options[index], func(option fuzzManaOption) bool {
			return option.abilityIndex == tap.AbilityIndex && option.output == output
		})
		if choiceIndex < 0 || len(tap.BonusColors) != 0 {
			t.Fatalf("tap plan uses an ability with invalid output: %+v", tap)
		}
		next, ok := options[index][choiceIndex].activate(pool)
		if !ok {
			t.Fatalf("tap plan cannot activate %+v with pool %v", tap, pool)
		}
		pool = next
	}
	if !pool.covers(in.Cost) {
		t.Fatalf("tap plan %+v produces pool %v, which cannot pay %s", solution.SourcesToTap, pool, in.Cost)
	}
	return rank
}
