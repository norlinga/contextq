// Package domain defines the queue, item, event, and state-transition types
// that form the contextq v1 data contract. It contains no I/O — see the
// store and fsstore packages for the persistence boundary.
package domain

import "time"

// ItemState is the lifecycle state of a single item enqueue.
type ItemState string

// The five item lifecycle states defined by v1.
const (
	ItemStateAvailable ItemState = "AVAILABLE"
	ItemStateClaimed   ItemState = "CLAIMED"
	ItemStateDone      ItemState = "DONE"
	ItemStateFailed    ItemState = "FAILED"
	ItemStateCanceled  ItemState = "CANCELED"
)

// Valid reports whether s is one of the five recognized item states.
func (s ItemState) Valid() bool {
	switch s {
	case ItemStateAvailable, ItemStateClaimed, ItemStateDone, ItemStateFailed, ItemStateCanceled:
		return true
	default:
		return false
	}
}

// Terminal reports whether s is a terminal state (DONE, FAILED, CANCELED)
// from which no further transitions are allowed.
func (s ItemState) Terminal() bool {
	switch s {
	case ItemStateDone, ItemStateFailed, ItemStateCanceled:
		return true
	default:
		return false
	}
}

// ValidTransition reports whether moving from "from" to "to" is permitted by
// the v1 state machine. The allowed transitions are AVAILABLE→CLAIMED,
// AVAILABLE→CANCELED, CLAIMED→DONE, CLAIMED→FAILED, and CLAIMED→CANCELED.
func ValidTransition(from, to ItemState) bool {
	switch from {
	case ItemStateAvailable:
		return to == ItemStateClaimed || to == ItemStateCanceled
	case ItemStateClaimed:
		return to == ItemStateDone || to == ItemStateFailed || to == ItemStateCanceled
	default:
		return false
	}
}

// EventType identifies a kind of recorded event in a queue's append-only
// journal.
type EventType string

// The recognized event types written to the journal.
const (
	EventTypeQueueCreated   EventType = "QUEUE_CREATED"
	EventTypeQueueDestroyed EventType = "QUEUE_DESTROYED"
	EventTypeItemPushed     EventType = "ITEM_PUSHED"
	EventTypeItemClaimed    EventType = "ITEM_CLAIMED"
	EventTypeItemDone       EventType = "ITEM_DONE"
	EventTypeItemFailed     EventType = "ITEM_FAILED"
	EventTypeItemCanceled   EventType = "ITEM_CANCELED"
)

// Queue is the metadata for a single named work queue.
type Queue struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Context   string    `json:"context"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// QueueSummary aggregates per-state item counts for a queue.
type QueueSummary struct {
	TotalItems int `json:"total_items"`
	Available  int `json:"available"`
	Claimed    int `json:"claimed"`
	Done       int `json:"done"`
	Failed     int `json:"failed"`
	Canceled   int `json:"canceled"`
}

// QueueDetails bundles a Queue with its derived item-state summary.
type QueueDetails struct {
	Queue
	Summary QueueSummary `json:"summary"`
}

// Item is a single enqueue lifecycle. The same key may have multiple Items
// over the lifetime of a queue; each Item has its own ID.
type Item struct {
	RequestID string    `json:"request_id,omitempty"`
	Worker    string    `json:"worker,omitempty"`
	Note      string    `json:"note,omitempty"`
	ID        string    `json:"id"`
	QueueID   string    `json:"queue_id"`
	Key       string    `json:"key"`
	State     ItemState `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ItemDetails returns the most recent lifecycle for a key along with every
// historical lifecycle and the raw event log for that key.
type ItemDetails struct {
	Current    Item        `json:"current"`
	Lifecycles []Item      `json:"lifecycles"`
	Events     []ItemEvent `json:"events"`
}

// ItemEvent is one entry in a queue's append-only journal.
type ItemEvent struct {
	ID        string         `json:"event_id"`
	Type      EventType      `json:"event_type"`
	QueueID   string         `json:"queue_id"`
	ItemID    string         `json:"item_id,omitempty"`
	Key       string         `json:"key,omitempty"`
	State     ItemState      `json:"state,omitempty"`
	CreatedAt time.Time      `json:"timestamp"`
	Metadata  map[string]any `json:"metadata,omitempty"`
}
