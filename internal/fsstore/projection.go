package fsstore

import (
	"github.com/norlinga/contextq/internal/domain"
)

func materializeItems(queueID string, events []domain.ItemEvent) []domain.Item {
	// First appearance is journal enqueue order, even for identical timestamps.
	items := []domain.Item{}
	indices := make(map[string]int)
	for _, event := range events {
		if event.QueueID != queueID || event.ItemID == "" {
			continue
		}
		i, ok := indices[event.ItemID]
		if !ok {
			i = len(items)
			indices[event.ItemID] = i
			items = append(items, domain.Item{ID: event.ItemID, QueueID: queueID, Key: event.Key, CreatedAt: event.CreatedAt})
		}
		item := &items[i]
		item.State = event.State
		item.UpdatedAt = event.CreatedAt
		if requestID, ok := event.Metadata["request_id"].(string); ok {
			item.RequestID = requestID
		}
		if worker, ok := event.Metadata["worker"].(string); ok {
			item.Worker = worker
		}
		if note, ok := event.Metadata["note"].(string); ok {
			item.Note = note
		}
	}
	return items
}

func summarize(items []domain.Item) domain.QueueSummary {
	summary := domain.QueueSummary{TotalItems: len(items)}
	for _, item := range items {
		switch item.State {
		case domain.ItemStateAvailable:
			summary.Available++
		case domain.ItemStateClaimed:
			summary.Claimed++
		case domain.ItemStateDone:
			summary.Done++
		case domain.ItemStateFailed:
			summary.Failed++
		case domain.ItemStateCanceled:
			summary.Canceled++
		}
	}
	return summary
}

func mostRecentActiveLifecycle(queueID string, events []domain.ItemEvent, key, id string) (domain.Item, bool) {
	items := materializeItems(queueID, events)
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		if item.Key == key && (id == "" || item.ID == id) && !item.State.Terminal() {
			return item, true
		}
	}
	return domain.Item{}, false
}
