package interactive

import (
	"fmt"
	"slices"
	"strings"
	"uuid"
	"weak"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

type cardMetadata struct {
	manaCost string
	types    string
	subTypes string
}

type cardMetadataCache map[*mage.CardDefinition]cardMetadata

type snapshotMetadataCache struct {
	game  weak.Pointer[mage.Game]
	cards cardMetadataCache
}

func (cache *snapshotMetadataCache) forGame(g *mage.Game) cardMetadataCache {
	// A weak game reference lets completed game state be collected.
	if cache.game.Value() != g || cache.cards == nil {
		cache.game = weak.Make(g)
		cache.cards = make(cardMetadataCache)
	}
	return cache.cards
}

func (cache cardMetadataCache) metadata(c *mage.Card) cardMetadata {
	if metadata, ok := cache[c.CardDefinition]; ok {
		return metadata
	}
	types := c.Types()
	names := make([]string, len(types))
	for i, t := range types {
		names[i] = t.String()
	}
	metadata := cardMetadata{
		manaCost: c.ManaCost().String(),
		types:    strings.Join(names, " "),
		subTypes: strings.Join(c.SubTypes(), " "),
	}
	cache[c.CardDefinition] = metadata
	return metadata
}

func snapshotCard(c *mage.Card, cache cardMetadataCache) CardState {
	metadata := cache.metadata(c)
	return CardState{
		ID:        c.ID(),
		Name:      c.Name(),
		ManaCost:  metadata.manaCost,
		IsLand:    c.HasType(core.TypeLand),
		Power:     c.Power(),
		Toughness: c.Toughness(),
		Types:     metadata.types,
		SubTypes:  metadata.subTypes,
	}
}

// RevealOpponentHand, when true, includes the opponent's hand cards in the
// snapshot instead of redacting them. It is a debug aid for the test harnesses
// (e.g. cmd/duel_test, cmd/dungeon_test) and defaults to false so normal play
// keeps the opponent's hand hidden.
var RevealOpponentHand bool

// SnapshotGameState creates a read-only snapshot of the game for one player.
func SnapshotGameState(g *mage.Game, humanIndex int) *GameState {
	human := g.PlayerAt(humanIndex)
	aiIndex := (humanIndex + 1) % 2
	ai := g.PlayerAt(aiIndex)

	var cache cardMetadataCache
	if player, ok := human.(*HumanPlayer); ok {
		cache = player.snapshotCache.forGame(g)
	} else {
		cache = make(cardMetadataCache)
	}
	viewerID := human.PlayerID()
	return &GameState{
		Turn:         g.CurrentTurn(),
		Step:         g.GetStep().String(),
		ActivePlayer: g.ActivePlayerObj().Name(),
		You:          snapshotPlayer(g, human, viewerID, true, cache),
		Opponent:     snapshotPlayer(g, ai, viewerID, RevealOpponentHand, cache),
		StackItems:   snapshotStack(g),
	}
}

// snapshotPlayer builds a PlayerState for player p, redacting any private
// information that viewerID is not permitted to see (most importantly,
// face-down exiled cards owned by p that viewerID is not in the
// RevealedTo set for, per CR 707.2).
func snapshotPlayer(g *mage.Game, p mage.Player, viewerID uuid.UUID, showHand bool, cache cardMetadataCache) PlayerState {
	ps := PlayerState{
		ID:             p.PlayerID(),
		Name:           p.Name(),
		Life:           p.Life(),
		HandCount:      len(p.Hand()),
		GraveyardCount: len(p.Graveyard()),
		LibraryCount:   len(p.Library()),
		ManaPool:       snapshotManaPool(p.ManaPool()),
	}

	if showHand && len(p.Hand()) > 0 {
		ps.Hand = make([]CardState, len(p.Hand()))
		for i, c := range p.Hand() {
			ps.Hand[i] = snapshotCard(c, cache)
		}
	}
	if len(p.Graveyard()) > 0 {
		ps.Graveyard = make([]CardState, len(p.Graveyard()))
		for i, c := range p.Graveyard() {
			ps.Graveyard[i] = snapshotCard(c, cache)
		}
	}

	exile := g.GetExile()
	exileCount := 0
	for _, ec := range exile {
		if ec.Card.Owner() == p.PlayerID() {
			exileCount++
		}
	}
	if exileCount > 0 {
		ps.Exile = make([]CardState, 0, exileCount)
	}
	for i := range exile {
		ec := &exile[i]
		if ec.Card.Owner() != p.PlayerID() {
			continue
		}
		cs := CardState{
			ID:       ec.Card.ID(),
			FaceDown: ec.FaceDown,
		}
		if ec.VisibleTo(viewerID) {
			cs = snapshotCard(ec.Card, cache)
			cs.FaceDown = ec.FaceDown
		}
		ps.Exile = append(ps.Exile, cs)
	}

	if g.AnteEnabled() {
		anteCount := 0
		for _, pl := range g.AllPlayers() {
			for _, c := range pl.Ante() {
				if c.Owner() == p.PlayerID() {
					anteCount++
				}
			}
		}
		if anteCount > 0 {
			ps.Ante = make([]CardState, 0, anteCount)
			for _, pl := range g.AllPlayers() {
				for _, c := range pl.Ante() {
					if c.Owner() == p.PlayerID() {
						ps.Ante = append(ps.Ante, snapshotCard(c, cache))
					}
				}
			}
		}
	}

	battlefield := g.AllBattlefield()
	permanentCount := 0
	for _, perm := range battlefield {
		if perm.ControllerID() == p.PlayerID() {
			permanentCount++
		}
	}
	if permanentCount > 0 {
		ps.Battlefield = make([]PermanentState, 0, permanentCount)
	}
	for _, perm := range battlefield {
		if perm.ControllerID() != p.PlayerID() {
			continue
		}
		metadata := cache.metadata(perm.Card)
		permState := PermanentState{
			ID:         perm.ID(),
			Name:       perm.Name(),
			Power:      perm.CurrentPower(g),
			Toughness:  perm.CurrentToughness(g),
			Damage:     perm.Damage,
			Tapped:     perm.Tapped,
			SummonSick: perm.HasSummoningSickness(),
			FaceDown:   perm.FaceDown,
			PhasedOut:  perm.PhasedOut,
			IsCreature: perm.HasType(core.TypeCreature),
			IsLand:     perm.HasType(core.TypeLand),
			IsArtifact: perm.HasType(core.TypeArtifact),
			Attacking:  g.GetCombat().IsAttacking(perm.ID()),
			ManaCost:   metadata.manaCost,
			Types:      metadata.types,
			SubTypes:   strings.Join(perm.SubTypes(), " "),
		}
		for ct := range core.NumCounters {
			n := perm.Counters[ct]
			if n == 0 {
				continue
			}
			permState.RawCounters[ct] = n
			if permState.Counters == nil {
				permState.Counters = make(map[string]int)
			}
			permState.Counters[ct.String()] = int(n)
		}
		permState.Keywords = perm.KeywordNames()
		permState.AttachedTo = perm.AttachedTo
	outer:
		for _, group := range g.CombatGroups() {
			for _, bid := range group.BlockerIDs {
				if bid == perm.ID() {
					permState.Blocking = group.AttackerID
					break outer
				}
			}
		}
		ps.Battlefield = append(ps.Battlefield, permState)
	}

	return ps
}

func snapshotManaPool(mp *mage.ManaPool) ManaPoolState {
	return ManaPoolState{
		White:     mp.Count(core.White),
		Blue:      mp.Count(core.Blue),
		Black:     mp.Count(core.Black),
		Red:       mp.Count(core.Red),
		Green:     mp.Count(core.Green),
		Colorless: mp.Count(core.Colorless),
	}
}

func snapshotStack(g *mage.Game) []StackItemState {
	stackObjects := g.StackObjects()
	items := make([]StackItemState, 0, len(stackObjects))
	for _, obj := range stackObjects {
		name := "Ability"
		if obj.Card != nil {
			name = obj.Card.Name()
		}
		controller := ""
		p := g.GetPlayer(obj.Controller)
		if p != nil {
			controller = p.Name()
		}
		var targetNames []string
		var targetIDs []uuid.UUID
		if len(obj.Targets) > 0 {
			targetNames = make([]string, len(obj.Targets))
			targetIDs = slices.Clone(obj.Targets)
			for i, tid := range obj.Targets {
				targetNames[i] = resolveTargetName(g, tid)
			}
		}
		items = append(items, StackItemState{
			ID:          obj.SourceID.String(),
			Name:        name,
			Controller:  controller,
			IsAbility:   obj.IsAbility,
			Targets:     targetNames,
			TargetIDs:   targetIDs,
			XValue:      obj.XValue,
			EventAmount: obj.EventAmount,
		})
	}
	return items
}

// GetAvailableActions returns the actions available to a player right now.
func GetAvailableActions(g *mage.Game, playerID uuid.UUID) []ActionOption {
	return getAvailableActions(g, playerID, true)
}

// GetAvailableActionsWithoutLabels returns legal actions without details that
// only the UI uses.
func GetAvailableActionsWithoutLabels(g *mage.Game, playerID uuid.UUID) []ActionOption {
	return getAvailableActions(g, playerID, false)
}

func getAvailableActions(g *mage.Game, playerID uuid.UUID, includeLabels bool) []ActionOption {
	var options []ActionOption

	for _, c := range g.GetPlayableLands(playerID) {
		opt := ActionOption{
			Type:     ActionPlayLand,
			CardID:   c.ID(),
			CardName: c.Name(),
		}
		if includeLabels {
			opt.Label = fmt.Sprintf("Play %s", c.Name())
		}
		options = append(options, opt)
	}

	for _, card := range g.GetCastableSpells(playerID) {
		needsTarget := false
		var targetType mage.Target
		var validTargets []uuid.UUID
		var validLabels []string
		var xTargetOptions []mage.SpellTargetOption
		maxXFromTargets := -1
		if ct := card.CastTargets(); len(ct) > 0 {
			if mage.AllRandomTargets(ct) {
				if card.ManaCost().HasX || mage.TargetsUseX(ct) {
					opts := g.SpellTargetOptions(playerID, card)
					if len(opts) == 0 {
						continue
					}
					maxXFromTargets = opts[len(opts)-1].XValue
				} else if !hasLegalTargetsForSpecs(ct, playerID, card, g) {
					continue
				}
			} else {
				needsTarget = true
				targetType = ct[0]
				if mage.TargetsUseX(ct) {
					xTargetOptions = g.SpellTargetOptions(playerID, card)
					for _, option := range xTargetOptions {
						for _, id := range option.Candidates[0] {
							if !slices.Contains(validTargets, id) {
								validTargets = append(validTargets, id)
							}
						}
					}
				} else {
					validTargets = targetType.Possible(playerID, card, g)
				}
				if len(validTargets) == 0 {
					// MTG 601.2c: can't begin to cast a spell with no legal targets.
					continue
				}
				if includeLabels {
					validLabels = buildTargetLabels(g, validTargets)
				}
			}
		}
		mc := card.ManaCost()
		opt := ActionOption{
			Type:              ActionCastSpell,
			CardID:            card.ID(),
			CardName:          card.Name(),
			NeedsTarget:       needsTarget,
			TargetType:        targetType,
			ValidTargets:      validTargets,
			ValidTargetLabels: validLabels,
			XTargetOptions:    xTargetOptions,
		}
		if includeLabels {
			opt.Label = fmt.Sprintf("Cast %s %s", card.Name(), mc)
			opt.ManaCost = mc.String()
		}
		if mc.HasX {
			opt.NeedsX = true
			if includeLabels && needsTarget {
				opt.MaxXByTargetCount = g.SpellMaxXByTargetCount(playerID, card, validTargets)
			}
			switch {
			case len(xTargetOptions) > 0:
				opt.MaxXValue = xTargetOptions[len(xTargetOptions)-1].XValue
			case maxXFromTargets >= 0:
				opt.MaxXValue = maxXFromTargets
			default:
				opt.MaxXValue = g.MaxXValue(playerID, mc, mage.SpellContextForCard(card))
			}
		}
		options = append(options, opt)
	}

	for _, info := range g.GetActivatableAbilities(playerID) {
		opt := ActionOption{
			Type:         ActionActivateAbility,
			PermanentID:  info.PermanentID,
			AbilityIndex: info.AbilityIndex,
		}
		if includeLabels {
			opt.Label = fmt.Sprintf("Activate %s: %s", info.PermanentName, info.Description)
		}
		perm := g.FindPermanent(info.PermanentID)
		if perm != nil {
			aa, ok := perm.RuntimeAbilities[info.AbilityIndex].(mage.ActivatedAbility)
			if ok {
				if targets := aa.Targets(); len(targets) > 0 &&
					mage.ForcedActivationTargets(perm.ControllerID(), perm.Card, targets, g) == nil {
					if mage.AllRandomTargets(targets) {
						if !hasLegalTargetsForSpecs(targets, perm.ControllerID(), perm.Card, g) {
							continue
						}
					} else {
						// Only prompt when the targeting offers a real choice;
						// forced targets (e.g. "you") are auto-filled by the engine.
						opt.NeedsTarget = true
						opt.TargetType = targets[0]
						opt.ValidTargets = targets[0].Possible(perm.ControllerID(), perm.Card, g)
						if len(opt.ValidTargets) == 0 {
							// MTG 602.5b: can't begin to activate an ability with no legal targets.
							continue
						}
						if includeLabels {
							opt.ValidTargetLabels = buildTargetLabels(g, opt.ValidTargets)
						}
					}
				}
			}
		}
		options = append(options, opt)
	}

	options = append(options, ActionOption{
		Type: ActionPass,
	})
	if includeLabels {
		options[len(options)-1].Label = "Pass"
	}

	return options
}

func buildTargetLabels(g *mage.Game, ids []uuid.UUID) []string {
	labels := make([]string, len(ids))
	for i, id := range ids {
		for _, p := range g.AllPlayers() {
			if p.PlayerID() == id {
				labels[i] = fmt.Sprintf("%s (player)", p.Name())
				break
			}
		}
		if labels[i] != "" {
			continue
		}
		if perm := g.FindPermanent(id); perm != nil {
			if perm.HasType(core.TypeCreature) {
				labels[i] = fmt.Sprintf("%s %d/%d", perm.Name(), perm.CurrentPower(g), perm.CurrentToughness(g))
			} else {
				labels[i] = perm.Name()
			}
			continue
		}
		if card := g.FindCardAnywhere(id); card != nil {
			labels[i] = card.Name()
		}
	}
	return labels
}

func hasLegalTargetsForSpecs(specs []mage.Target, controller uuid.UUID, card *mage.Card, g *mage.Game) bool {
	for _, spec := range specs {
		minimum, _ := mage.TargetBounds(spec, 0)
		if len(spec.Possible(controller, card, g)) < minimum {
			return false
		}
	}
	return true
}
