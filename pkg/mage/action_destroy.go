package mage

import "uuid"

// DestroyPermanentAction represents a permanent about to be destroyed.
type DestroyPermanentAction struct {
	source         uuid.UUID
	permanentID    uuid.UUID
	noRegeneration bool
}

func NewDestroyPermanentAction(source, permanentID uuid.UUID) *DestroyPermanentAction {
	return &DestroyPermanentAction{
		source:      source,
		permanentID: permanentID,
	}
}

func (a *DestroyPermanentAction) ActionSource() uuid.UUID { return a.source }
func (a *DestroyPermanentAction) PermanentID() uuid.UUID  { return a.permanentID }
