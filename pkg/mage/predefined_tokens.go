package mage

import (
	. "github.com/benprew/mage-go/pkg/mage/core"
)

// Predefined tokens are tokens whose characteristics are defined by CR 111.10.

func createPredefinedTokens(name string, count int, ability Ability) Effect {
	return &createTokenEffect{
		name:       name,
		types:      []CardType{TypeArtifact},
		subTypes:   []string{name},
		colors:     []Color{Colorless},
		abilities:  []Ability{ability},
		count:      max(1, count),
		predefined: true,
	}
}

// CreateTreasureToken creates an effect that puts one Treasure token onto the battlefield.
func CreateTreasureToken() Effect {
	return CreateTreasureTokens(1)
}

// CreateTreasureTokens creates an effect that puts count Treasure tokens onto the battlefield.
func CreateTreasureTokens(count int) Effect {
	return createPredefinedTokens("Treasure", count, NewActivatedAbility(
		AddAnyMana(1, Colorless),
		Tap(),
		WithCost(SacrificeSourceCost()),
	))
}

// CreateFoodToken creates an effect that puts one Food token onto the battlefield.
func CreateFoodToken() Effect {
	return CreateFoodTokens(1)
}

// CreateFoodTokens creates an effect that puts count Food tokens onto the battlefield.
func CreateFoodTokens(count int) Effect {
	return createPredefinedTokens("Food", count, NewActivatedAbility(
		GainLife(3),
		GenericCost(2),
		WithCost(Tap()),
		WithCost(SacrificeSourceCost()),
	))
}
