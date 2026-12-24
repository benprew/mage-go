package eval

import (
	"uuid"

	"github.com/benprew/mage-go/pkg/mage"
	"github.com/benprew/mage-go/pkg/mage/core"
)

// ThreatPerMana returns a permanent's threat-per-mana-spent ratio.
// Uses base stats only. Prefer ThreatPerManaInGame when a *Game is available.
func ThreatPerMana(perm *mage.Permanent) float64 {
	cmc := perm.Card.ManaCost().CMC()
	if cmc == 0 {
		return 0
	}
	return float64(EvalCreature(perm)) / float64(cmc)
}

// ThreatPerManaInGame returns a permanent's threat-per-mana-spent ratio,
// using CurrentPower/CurrentToughness for accurate continuous-effect-aware scoring.
func ThreatPerManaInGame(perm *mage.Permanent, g *mage.Game) float64 {
	cmc := perm.Card.ManaCost().CMC()
	if cmc == 0 {
		return 0
	}
	return float64(EvalCreatureInGame(perm, g)) / float64(cmc)
}

// SpellIsWorthless returns true if the spell requires at least one target but
// has no valid targets available right now.
func SpellIsWorthless(card *mage.Card, p mage.Player, g *mage.Game) bool {
	if mage.TargetsUseX(card.CastTargets()) {
		return len(g.SpellTargetOptions(p.PlayerID(), card)) == 0
	}
	playerID := p.PlayerID()
	for _, a := range card.AllAbilities() {
		sa, ok := a.(*mage.SpellAbility)
		if !ok || sa.Kind() != mage.ActionSpell {
			continue
		}
		for _, t := range sa.Targets() {
			if len(t.Possible(playerID, card, g)) == 0 {
				return true
			}
		}
	}
	for _, t := range card.CastTargets() {
		if len(t.Possible(playerID, card, g)) == 0 {
			return true
		}
	}
	return false
}

// SpellValue computes a context-sensitive score for a spell in the AI's hand.
// Board-relative: mass removal is worth more when behind, damage spells get
// lethal-enabling bonuses, and draw spells scale with hand emptiness.
func SpellValue(card *mage.Card, p mage.Player, g *mage.Game) int {
	playerID := p.PlayerID()
	cmc := card.ManaCost().CMC()
	manaValue := manaSourceSpellValue(card)

	if card.HasType(core.TypeCreature) {
		pw := card.Power()
		tg := card.Toughness()
		v := pw*2 + tg
		if v <= 0 {
			v = cmc
		}
		return v + manaValue
	}

	score := manaValue
	found := manaValue > 0

	opponent := g.GetOpponent(playerID)
	var oppID uuid.UUID
	if opponent != nil {
		oppID = opponent.PlayerID()
	}

	// Count creatures per side for board-relative scoring.
	myCreatures, oppCreatures := 0, 0
	var oppBestScore int
	for _, perm := range g.AllBattlefield() {
		if perm.PhasedOut || !perm.HasType(core.TypeCreature) {
			continue
		}
		switch perm.ControllerID() {
		case playerID:
			myCreatures++
		case oppID:
			oppCreatures++
			ts := EvalCreatureInGame(perm, g)
			if ts > oppBestScore {
				oppBestScore = ts
			}
		}
	}

	for _, a := range card.AllAbilities() {
		sa, ok := a.(*mage.SpellAbility)
		if !ok || sa.Kind() != mage.ActionSpell {
			continue
		}
		for _, hint := range sa.AIHints() {
			if hintScore := aiActionHintScore(hint, card, p, g); hintScore != 0 {
				score += hintScore
				found = true
			}
		}
		for _, e := range sa.Effects() {
			props := e.Properties()
			if hintScore := aiHintScore(props, card, p, g); hintScore != 0 {
				score += hintScore
				found = true
			}

			if props.DrawCount > 0 {
				drawScore := props.DrawCount * 3
				// Draw is more valuable when hand is empty.
				handSize := len(p.Hand())
				if handSize <= 2 {
					drawScore += props.DrawCount * 2
				} else if handSize <= 4 {
					drawScore += props.DrawCount
				}
				score += drawScore
				found = true
			}

			if props.DamageValue != nil && props.Outcome == mage.OutcomeDetriment {
				dmg := props.DamageValue.Resolve(mage.NewEffectContext(g, card.ID(), playerID, nil))
				score += dmg
				if opponent != nil {
					// Bonus for being able to kill an opponent creature.
					bestLethalBonus := 0
					for _, perm := range g.AllBattlefield() {
						if !perm.PhasedOut && perm.ControllerID() == oppID && perm.HasType(core.TypeCreature) {
							if dmg >= perm.CurrentToughness(g) {
								bonus := max(EvalCreatureInGame(perm, g)/2, 2)
								if bonus > bestLethalBonus {
									bestLethalBonus = bonus
								}
							}
						}
					}
					score += bestLethalBonus

					// Bonus if this spell enables lethal next attack.
					if dmg >= opponent.Life() {
						score += 15
					} else {
						// Check if burn to face + existing attackers = lethal.
						pushThrough, _ := estimatePushThroughDamage(g, playerID, oppID)
						if pushThrough+dmg >= opponent.Life() {
							score += 10
						}
					}
				}
				found = true
			}

			if props.Mass && props.Outcome == mage.OutcomeDetriment {
				// Board-relative: scale mass removal with board disadvantage.
				creatureDiff := oppCreatures - myCreatures
				if creatureDiff >= 3 {
					score += 25
				} else if creatureDiff >= 1 {
					score += 15 + creatureDiff*3
				} else if creatureDiff == 0 {
					score += 5
				} else {
					// We have more creatures — wrath hurts us.
					score -= 5 + (-creatureDiff)*3
				}
				found = true
			}

			if props.Outcome == mage.OutcomeDetriment && !props.Mass && props.DamageValue == nil {
				if oppBestScore > 0 {
					score += oppBestScore
					found = true
				}
			}

			if props.Outcome == mage.OutcomeBenefit && !props.Mass {
				if props.LifeGain > 0 {
					me := g.GetPlayer(playerID)
					if me != nil && me.Life() <= 10 {
						score += props.LifeGain
					} else {
						score += props.LifeGain / 2
					}
					found = true
				}
				if props.PowerBoost > 0 || props.ToughnessBoost > 0 {
					score += props.PowerBoost*2 + props.ToughnessBoost
					found = true
				}
				if props.TokenPower > 0 || props.TokenToughness > 0 {
					score += props.TokenPower*2 + props.TokenToughness
					found = true
				}
			}

			if props.IsBounce {
				if oppBestScore > 0 {
					// Bounce is worth slightly less than destroy (they can replay).
					score += oppBestScore * 3 / 4
					found = true
				}
			}
		}
	}

	if found {
		return score
	}
	if v, ok := auraSpellValue(card, playerID, g, oppBestScore); ok {
		return v
	}
	return cmc
}

func manaSourceSpellValue(card *mage.Card) int {
	cmc := card.ManaCost().CMC()
	isCreature := card.HasType(core.TypeCreature)
	best := 0
	colors := make(map[core.Color]struct{})
	hasAnyColor := false

	for _, ability := range card.AllAbilities() {
		productions := mage.ManaProductionsForAbility(ability)
		if len(productions) == 0 {
			continue
		}

		amount := 0
		hasColoredMana := false
		abilityHasAnyColor := false
		for _, production := range productions {
			produced := production.Amount
			if produced <= 0 {
				produced = 1
			}
			amount += produced
			switch production.Color {
			case core.AnyColor:
				hasAnyColor = true
				abilityHasAnyColor = true
			case core.Colorless:
			default:
				hasColoredMana = true
				colors[production.Color] = struct{}{}
			}
		}

		base := 3
		if isCreature {
			base = 2
		}
		value := base + amount*3
		if !isCreature && amount > cmc {
			value += (amount - cmc) * 3
		}
		if abilityHasAnyColor {
			value += 2
		} else if hasColoredMana {
			value++
		}
		best = max(best, value)
	}

	if !hasAnyColor && len(colors) > 1 {
		best++
	}
	return best
}

// auraSpellValue scores an aura whose effect comes from continuous static
// abilities (which carry no EffectProperties for SpellValue to read). It uses
// the card's AuraAIProfile so the AI values steal/debuff auras like removal and
// only values toughness-lowering buffs (Immolation) when they can kill.
func auraSpellValue(card *mage.Card, playerID uuid.UUID, g *mage.Game, oppBestScore int) (int, bool) {
	profile, ok := auraAIProfile(card)
	if !ok {
		return 0, false
	}
	switch {
	case profile.StealsControl:
		// Stealing is removal plus a gained creature.
		if oppBestScore > 0 {
			return oppBestScore + oppBestScore/2, true
		}
		return 0, true
	case profile.ToughnessBoost < 0 && profile.PowerBoost > 0:
		// Immolation-style: only worth casting when it kills something.
		best := 0
		for _, perm := range g.AllBattlefield() {
			if perm.PhasedOut || perm.ControllerID() == playerID || !perm.HasType(core.TypeCreature) {
				continue
			}
			if perm.CurrentToughness(g)+profile.ToughnessBoost-perm.Damage <= 0 {
				if v := EvalCreatureInGame(perm, g); v > best {
					best = v
				}
			}
		}
		return best, true
	case profile.Detrimental, profile.PowerBoost < 0 || profile.ToughnessBoost < 0:
		// Debuff or detrimental aura (Weakness, Paralyze, Wanderlust): score like removal.
		if oppBestScore > 0 {
			return oppBestScore, true
		}
		return 0, true
	case profile.PowerBoost > 0 || profile.ToughnessBoost > 0:
		return profile.PowerBoost*2 + profile.ToughnessBoost, true
	}
	return 0, false
}

// CardCastTargetIsDetrimental reports whether a permanent card's cast target
// should aim at opponent permanents rather than the caster's own permanents.
func CardCastTargetIsDetrimental(card *mage.Card) bool {
	if card == nil {
		return false
	}
	if profile, ok := auraAIProfile(card); ok {
		if profile.Detrimental || profile.StealsControl || profile.PowerBoost < 0 || profile.ToughnessBoost < 0 {
			return true
		}
		if profile.PowerBoost > 0 || profile.ToughnessBoost > 0 {
			return false
		}
	}
	hasDetrimentalTrigger := false
	hasBeneficialAbility := false
	for _, a := range card.AllAbilities() {
		switch ab := a.(type) {
		case *mage.ETBWithTargetsAbility:
			if ab.Effect != nil && ab.Effect.Properties().Outcome == mage.OutcomeDetriment {
				return true
			}
		case mage.TriggeredAbility:
			outcome := mage.SpellOutcome(ab.Effects())
			switch outcome {
			case mage.OutcomeDetriment:
				hasDetrimentalTrigger = true
			case mage.OutcomeBenefit:
				hasBeneficialAbility = true
			}
		case *mage.StaticAbilityHolder:
			hasBeneficialAbility = true
		}
	}
	return card.HasSubType("Aura") && hasDetrimentalTrigger && !hasBeneficialAbility
}

func auraAIProfile(card *mage.Card) (mage.AuraAIProfile, bool) {
	if card == nil {
		return mage.AuraAIProfile{}, false
	}
	return card.AuraAIProfile()
}

func aiHintScore(props mage.EffectProperties, card *mage.Card, p mage.Player, g *mage.Game) int {
	score := props.ValueBias
	for _, role := range props.AIRoles {
		score += aiRoleScore(role, props, card, p, g)
	}
	return score
}

func aiActionHintScore(hint mage.AIHint, card *mage.Card, p mage.Player, g *mage.Game) int {
	props := mage.EffectProperties{AIRoles: hint.Roles, ValueBias: hint.ValueBias}
	return aiHintScore(props, card, p, g)
}

func aiRoleScore(role mage.AIRole, props mage.EffectProperties, card *mage.Card, p mage.Player, g *mage.Game) int {
	switch role {
	case mage.AIRoleRemoval:
		return 7
	case mage.AIRoleBurn:
		if props.DamageValue != nil {
			return props.DamageValue.Resolve(mage.NewEffectContext(g, card.ID(), p.PlayerID(), nil))
		}
		return 5
	case mage.AIRolePump, mage.AIRoleCombatTrick:
		return 4
	case mage.AIRoleProtection:
		return 3
	case mage.AIRoleCardDraw:
		handSize := len(p.Hand())
		if handSize <= 2 {
			return 8
		}
		if handSize <= 4 {
			return 6
		}
		return 4
	case mage.AIRoleManaSink:
		return max(2, evalAvailableMana(g, p.PlayerID())-card.ManaCost().CMC())
	case mage.AIRoleFinisher:
		return 8
	case mage.AIRoleEngine:
		return 6
	default:
		return 0
	}
}

func evalAvailableMana(g mage.GameReader, playerID uuid.UUID) int {
	return CountAvailableMana(g, playerID)
}

// CountAvailableMana counts the total mana available from untapped sources a player controls.
func CountAvailableMana(g mage.GameReader, playerID uuid.UUID) int {
	return g.HypotheticalMana(playerID)
}

// HandCMCs returns the CMC of each non-land, non-instant card in a player's hand.
func HandCMCs(hand []*mage.Card) []int {
	var cmcs []int
	for _, c := range hand {
		if c.HasType(core.TypeLand) || c.HasType(core.TypeInstant) {
			continue
		}
		cmcs = append(cmcs, c.ManaCost().CMC())
	}
	return cmcs
}

// ManaCurveBonus scores a spell based on how well it uses available mana.
func ManaCurveBonus(cardCMC, availableMana int, handCMCs []int) float64 {
	if availableMana <= 0 || cardCMC <= 0 || cardCMC > availableMana {
		return 0
	}

	otherCMCs := make([]int, 0, len(handCMCs))
	cardFound := false
	for _, cmc := range handCMCs {
		if !cardFound && cmc == cardCMC {
			cardFound = true
			continue
		}
		if cmc > 0 && cmc <= availableMana {
			otherCMCs = append(otherCMCs, cmc)
		}
	}

	remMana := availableMana - cardCMC
	bestRem := bestSubsetSum(otherCMCs, remMana)
	bestWithCard := cardCMC + bestRem

	maxSingle := 0
	for _, cmc := range handCMCs {
		if cmc <= availableMana && cmc > maxSingle {
			maxSingle = cmc
		}
	}

	wastedMana := availableMana - bestWithCard
	if wastedMana == 0 {
		return 3.5
	}
	if bestWithCard >= maxSingle && wastedMana == 1 {
		return 2.0
	}
	if wastedMana >= 2 && bestWithCard < maxSingle {
		return -2.0
	}

	return 0
}

func bestSubsetSum(cmcs []int, capacity int) int {
	if capacity <= 0 || len(cmcs) == 0 {
		return 0
	}
	dp := make([]bool, capacity+1)
	dp[0] = true
	best := 0
	for _, c := range cmcs {
		if c <= 0 {
			continue
		}
		for v := capacity; v >= c; v-- {
			if dp[v-c] {
				dp[v] = true
				if v > best {
					best = v
				}
			}
		}
	}
	return best
}
