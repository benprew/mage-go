package mage

import (
	"testing"

	. "github.com/benprew/mage-go/pkg/mage/core"
)

func TestOnEventSeesEventsWithStateBeforeSimultaneousMoves(t *testing.T) {
	g, a, b := invariantTestGame()
	bear := addInvariantPermanent(g, a, NewCreature("Bear", "{1}{G}", 2, 2))
	wolf := addInvariantPermanent(g, b, NewCreature("Wolf", "{1}{G}", 2, 2))

	type seen struct {
		evt        GameEvent
		beforeName string
	}
	var events []seen
	g.SetOnEvent(func(_ *Game, evt GameEvent, before *Game) {
		s := seen{evt: evt}
		if before != nil {
			if perm := before.FindPermanent(evt.SourceID); perm != nil {
				s.beforeName = perm.Name()
			}
		}
		events = append(events, s)
	})
	g.FireEvent(GameEvent{Type: EvtLifeGained, PlayerID: a.PlayerID(), Amount: 3})
	g.DestroyPermanents([]*Permanent{bear, wolf})

	if len(events) == 0 || events[0].evt.Type != EvtLifeGained {
		t.Fatalf("first event = %+v, want the life gain", events)
	}
	died := map[string]bool{}
	for _, s := range events {
		if s.evt.Type == EvtZoneChange && s.evt.FromZone == ZoneBattlefield {
			died[s.beforeName] = true
		}
	}
	if !died["Bear"] || !died["Wolf"] {
		t.Errorf("leave-battlefield events named %v from the state before; want Bear and Wolf", died)
	}
}

func TestOnEventIsNotCopiedToClones(t *testing.T) {
	g, a, _ := invariantTestGame()
	calls := 0
	g.SetOnEvent(func(*Game, GameEvent, *Game) { calls++ })
	g.Clone().FireEvent(GameEvent{Type: EvtLifeGained, PlayerID: a.PlayerID(), Amount: 1})
	if calls != 0 {
		t.Errorf("observer saw %d events from a clone, want 0", calls)
	}
}
