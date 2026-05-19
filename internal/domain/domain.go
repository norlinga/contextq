package domain

import "time"

type ItemState string

const (
	ItemStateAvailable ItemState = "AVAILABLE"
	ItemStateClaimed   ItemState = "CLAIMED"
	ItemStateDone      ItemState = "DONE"
	ItemStateFailed    ItemState = "FAILED"
	ItemStateCanceled  ItemState = "CANCELED"
)

func (s ItemState) Valid() bool {
	switch s {
	case ItemStateAvailable, ItemStateClaimed, ItemStateDone, ItemStateFailed, ItemStateCanceled:
		return true
	default:
		return false
	}
}

func (s ItemState) Terminal() bool {
	switch s {
	case ItemStateDone, ItemStateFailed, ItemStateCanceled:
		return true
	default:
		return false
	}
}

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

type EventType string

const (
	EventTypeQueueCreated   EventType = "QUEUE_CREATED"
	EventTypeQueueDestroyed EventType = "QUEUE_DESTROYED"
	EventTypeItemPushed     EventType = "ITEM_PUSHED"
	EventTypeItemClaimed    EventType = "ITEM_CLAIMED"
	EventTypeItemDone       EventType = "ITEM_DONE"
	EventTypeItemFailed     EventType = "ITEM_FAILED"
	EventTypeItemCanceled   EventType = "ITEM_CANCELED"
)

type Queue struct {
	ID        string    `json:"id"`
	Name      string    `json:"name,omitempty"`
	Context   string    `json:"context"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type QueueSummary struct {
	TotalItems int `json:"total_items"`
	Available  int `json:"available"`
	Claimed    int `json:"claimed"`
	Done       int `json:"done"`
	Failed     int `json:"failed"`
	Canceled   int `json:"canceled"`
}

type QueueDetails struct {
	Queue
	Summary QueueSummary `json:"summary"`
}

type Item struct {
	ID        string    `json:"id"`
	QueueID   string    `json:"queue_id"`
	Key       string    `json:"key"`
	State     ItemState `json:"state"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type ItemDetails struct {
	Current    Item        `json:"current"`
	Lifecycles []Item      `json:"lifecycles"`
	Events     []ItemEvent `json:"events"`
}

type ItemEvent struct {
	ID        string                 `json:"event_id"`
	Type      EventType              `json:"event_type"`
	QueueID   string                 `json:"queue_id"`
	ItemID    string                 `json:"item_id,omitempty"`
	Key       string                 `json:"key,omitempty"`
	State     ItemState              `json:"state,omitempty"`
	CreatedAt time.Time              `json:"timestamp"`
	Metadata  map[string]interface{} `json:"metadata,omitempty"`
}
