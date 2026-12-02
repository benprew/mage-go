package mage

import (
	"fmt"
	"slices"
	"uuid"

	"github.com/benprew/mage-go/pkg/catalog"
	. "github.com/benprew/mage-go/pkg/mage/core"
)

// LivePermanentFilter applies a predicate that needs live battlefield state.
func LivePermanentFilter(label string, predicate func(*Permanent, GameReader) bool) ObjectFilter {
	return CharacteristicFilter(label, func(o ObjectView, g GameReader) bool {
		view, ok := o.(livePermanentView)
		return ok && predicate(view.p, g)
	})
}

// AnyPermanent matches live permanents and last-known permanent views.
var AnyPermanent = CharacteristicFilter("permanent", func(o ObjectView, _ GameReader) bool {
	_, ok := o.(LKIView)
	return ok
})

// Common type filters.
var (
	IsCreature     = ObjectHasType(TypeCreature)
	IsArtifact     = ObjectHasType(TypeArtifact)
	IsEnchantment  = ObjectHasType(TypeEnchantment)
	IsLand         = ObjectHasType(TypeLand)
	IsPlaneswalker = ObjectHasType(TypePlaneswalker)
)

// IsLegendary tests the printed supertype of the card that represents a permanent.
var IsLegendary = LivePermanentFilter("legendary", func(p *Permanent, _ GameReader) bool {
	return p.Card.HasSuperType(SuperLegendary)
})

// ControlledBy tests the controller against the given player.
func ControlledBy(playerID uuid.UUID) ObjectFilter {
	return CharacteristicFilter("you control", func(o ObjectView, _ GameReader) bool {
		return o.ViewController() == playerID
	})
}

// NotControlledBy tests for a different controller.
func NotControlledBy(playerID uuid.UUID) ObjectFilter {
	return CharacteristicFilter("opponent controls", func(o ObjectView, _ GameReader) bool {
		return o.ViewController() != playerID
	})
}

// OwnedBy tests the owner against the given player.
func OwnedBy(playerID uuid.UUID) ObjectFilter {
	return CharacteristicFilter("you own", func(o ObjectView, _ GameReader) bool {
		return o.ViewOwner() == playerID
	})
}

// NotOwnedBy tests for a different owner.
func NotOwnedBy(playerID uuid.UUID) ObjectFilter {
	return CharacteristicFilter("an opponent owns", func(o ObjectView, _ GameReader) bool {
		return o.ViewOwner() != playerID
	})
}

// HasColorFilter tests the current color, including changes from layer 5.
func HasColorFilter(color Color) ObjectFilter { return ObjectHasColor(color) }

// NotID excludes the object with the given ID.
func NotID(id uuid.UUID) ObjectFilter { return Not(IsID(id)) }

// HasSubType tests for the given subtype.
func HasSubType(subType string) ObjectFilter { return ObjectHasSubtype(subType) }

// Named tests for the given name.
func Named(name string) ObjectFilter { return ObjectNamed(name) }

// IsTapped and IsUntapped test the tap status of a permanent.
var (
	IsTapped   = tapStatusFilter("tapped", true)
	IsUntapped = tapStatusFilter("untapped", false)
)

func tapStatusFilter(label string, tapped bool) ObjectFilter {
	return CharacteristicFilter(label, func(o ObjectView, _ GameReader) bool {
		permanent := permanentState(o)
		return permanent != nil && permanent.Tapped == tapped
	})
}

func permanentState(o ObjectView) *Permanent {
	switch view := o.(type) {
	case livePermanentView:
		return view.p
	case *PermanentLKI:
		return view.Snapshot
	default:
		return nil
	}
}

// IsEnchanted tests for an attached Aura on the battlefield.
var IsEnchanted = LivePermanentFilter("enchanted", func(p *Permanent, g GameReader) bool {
	for _, attachmentID := range p.Attachments {
		attachment := g.FindPermanent(attachmentID)
		if attachment != nil && attachment.HasType(TypeEnchantment) && attachment.HasSubType("Aura") {
			return true
		}
	}
	return false
})

// IsAttacking tests whether combat has the permanent as an attacker.
var IsAttacking = LivePermanentFilter("attacking", func(p *Permanent, g GameReader) bool {
	return g.IsAttackingInCombat(p.ID())
})

// IsAttackingAlone tests whether the permanent is attacking alone.
var IsAttackingAlone = LivePermanentFilter("attacking alone", func(p *Permanent, g GameReader) bool {
	game, ok := g.(*Game)
	return ok && game.combat.IsAttackingAlone(p.ID())
})

// IsBlocking tests whether combat has the permanent as a blocker.
var IsBlocking = LivePermanentFilter("blocking", func(p *Permanent, g GameReader) bool {
	return g.IsBlockingInCombat(p.ID())
})

// IsBlocked tests whether the permanent is a blocked attacking creature in combat.
var IsBlocked = LivePermanentFilter("blocked", func(p *Permanent, g GameReader) bool {
	group := g.CombatGroupFor(p.ID())
	return group != nil && group.Blocked
})

// IsBlockingAttacker tests whether combat has the permanent blocking a selected attacker.
func IsBlockingAttacker(attacker ObjectSelector) ObjectFilter {
	return ContextObjectFilter("blocking "+attacker.Text(), func(o ObjectView, ctx AbilityContext, g GameReader) bool {
		if g == nil {
			return false
		}
		for _, atkID := range attacker.Select(filterEffectContext(ctx, g)) {
			group := g.CombatGroupFor(atkID)
			if group != nil && slices.Contains(group.BlockerIDs, o.ViewID()) {
				return true
			}
		}
		return false
	})
}

// HasKeywordFilter tests for the given keyword.
func HasKeywordFilter(kw Keyword) ObjectFilter {
	filter := ObjectHasKeyword(kw)
	filter.label = "with " + filter.label
	return filter
}

// NotHasKeywordFilter tests for the absence of the given keyword.
func NotHasKeywordFilter(kw Keyword) ObjectFilter {
	filter := ObjectNot(ObjectHasKeyword(kw))
	filter.label = "without " + kw.String()
	return filter
}

// IsID tests for the given object ID.
func IsID(id uuid.UUID) ObjectFilter {
	return CharacteristicFilter("", func(o ObjectView, _ GameReader) bool {
		return o.ViewID() == id
	})
}

// IsBandedWith tests whether two permanents are in the same band in combat.
func IsBandedWith(id uuid.UUID) ObjectFilter {
	return LivePermanentFilter("", func(p *Permanent, g GameReader) bool {
		game, ok := g.(*Game)
		return ok && game.IsBandedWith(p.ID(), id)
	})
}

// PrintedInSet tests whether the object's name occurs in the set.
func PrintedInSet(setCode string) ObjectFilter {
	return CharacteristicFilter(fmt.Sprintf("printed in %s", setCode), func(o ObjectView, _ GameReader) bool {
		return catalog.Global().CardInSet(setCode, o.ViewName())
	})
}

// HasPowerLTE tests for power less than or equal to n.
func HasPowerLTE(n int) ObjectFilter {
	return CharacteristicFilter(fmt.Sprintf("with power %d or less", n), func(o ObjectView, _ GameReader) bool {
		return o.ViewPower() <= n
	})
}

// HasPowerGTE tests for power greater than or equal to n.
func HasPowerGTE(n int) ObjectFilter {
	return CharacteristicFilter(fmt.Sprintf("with power %d or greater", n), func(o ObjectView, _ GameReader) bool {
		return o.ViewPower() >= n
	})
}

// IsAuraOnLand tests for an enchantment attached to a land on the battlefield.
var IsAuraOnLand = LivePermanentFilter("Aura attached to a land", func(p *Permanent, g GameReader) bool {
	if !p.HasType(TypeEnchantment) || !p.IsAttached() {
		return false
	}
	host := g.FindPermanent(p.AttachedTo)
	return host != nil && host.HasType(TypeLand)
})

// IsToken tests whether a permanent is a token.
var IsToken = CharacteristicFilter("token", func(o ObjectView, _ GameReader) bool {
	view, ok := o.(LKIView)
	return ok && view.ViewIsToken()
})

// WasDealtDamageThisTurn tests whether a permanent received damage this turn.
var WasDealtDamageThisTurn = LivePermanentFilter("dealt damage this turn", func(p *Permanent, g GameReader) bool {
	game, ok := g.(*Game)
	return ok && game.PermanentDamageReceivedThisTurn(p.ID()) > 0
})

// CreatedByFilter tests the permanent ID that created the token.
func CreatedByFilter(id uuid.UUID) ObjectFilter {
	return CharacteristicFilter("created by source", func(o ObjectView, _ GameReader) bool {
		permanent := permanentState(o)
		return permanent != nil && permanent.CreatedBy == id
	})
}
