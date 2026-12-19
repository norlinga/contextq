package fsstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

func (s *Store) PushItem(ctx context.Context, ref store.QueueRef, key string) (domain.Item, error) {
	items, err := s.PushMany(ctx, ref, []string{key})
	if err != nil {
		return domain.Item{}, err
	}
	return items[0], nil
}

// PushMany validates the entire batch under one lock before appending in input order.
func (s *Store) PushMany(ctx context.Context, ref store.QueueRef, keys []string) ([]domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("keys are required")
	}
	seen := make(map[string]bool, len(keys))
	for _, key := range keys {
		if strings.TrimSpace(key) == "" {
			return nil, fmt.Errorf("item key is required")
		}
		if len(key) > maxKeyBytes {
			return nil, fmt.Errorf("key exceeds %d bytes", maxKeyBytes)
		}
		if seen[key] {
			return nil, fmt.Errorf("%w: %s", store.ErrDuplicateAvailableKey, key)
		}
		seen[key] = true
	}
	q, unlock, err := s.openQueue(ctx, ref, exclusive)
	if err != nil {
		return nil, err
	}
	defer unlock()
	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return nil, err
	}
	for _, item := range materializeItems(q.ID, events) {
		if seen[item.Key] && item.State == domain.ItemStateAvailable {
			return nil, store.ErrDuplicateAvailableKey
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	now := s.now()
	items := make([]domain.Item, len(keys))
	batch := make([]domain.ItemEvent, len(keys))
	for i, key := range keys {
		id := uuid.NewString()
		items[i] = domain.Item{ID: id, QueueID: q.ID, Key: key, State: domain.ItemStateAvailable, CreatedAt: now, UpdatedAt: now}
		batch[i] = itemEvent(q.ID, id, key, domain.EventTypeItemPushed, domain.ItemStateAvailable, now)
	}
	if err := appendEvent(s.eventsPath(q.ID), batch...); err != nil {
		return nil, err
	}
	return items, s.touchQueue(q, now)
}

func (s *Store) PopItem(ctx context.Context, ref store.QueueRef) (domain.Item, error) {
	return s.PopAs(ctx, ref, "", "")
}

// PopAs records a descriptive worker label, never an authorization credential.
func (s *Store) PopAs(ctx context.Context, ref store.QueueRef, worker, requestID string) (domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	q, unlock, err := s.openQueue(ctx, ref, exclusive)
	if err != nil {
		return domain.Item{}, err
	}
	defer unlock()

	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.Item{}, err
	}
	items := materializeItems(q.ID, events)
	// Check prior success under the same lock as claiming, including after restart.
	if requestID != "" {
		for _, item := range items {
			if item.RequestID == requestID && item.Worker == worker {
				if item.State.Terminal() {
					return domain.Item{}, store.ErrNoActiveLifecycle
				}
				return item, nil
			}
		}
	}
	if len(worker) > maxWorkerBytes {
		return domain.Item{}, fmt.Errorf("worker exceeds %d bytes", maxWorkerBytes)
	}
	if len(requestID) > maxRequestIDBytes {
		return domain.Item{}, fmt.Errorf("request_id exceeds %d bytes", maxRequestIDBytes)
	}
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	for _, item := range items {
		if item.State != domain.ItemStateAvailable {
			continue
		}
		now := s.now()
		event := itemEvent(q.ID, item.ID, item.Key, domain.EventTypeItemClaimed, domain.ItemStateClaimed, now)
		if requestID != "" {
			event.Metadata["request_id"] = requestID
			item.RequestID = requestID
		}
		if worker != "" {
			event.Metadata["worker"] = worker
			item.Worker = worker
		}
		if err := appendEvent(s.eventsPath(q.ID), event); err != nil {
			return domain.Item{}, err
		}
		if err := s.touchQueue(q, now); err != nil {
			return domain.Item{}, err
		}
		item.State = domain.ItemStateClaimed
		item.UpdatedAt = now
		return item, nil
	}
	return domain.Item{}, store.ErrNoAvailableItems
}

func (s *Store) ListItems(ctx context.Context, ref store.QueueRef, filter store.ListItemsFilter) ([]domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q, unlock, err := s.openQueue(ctx, ref, shared)
	if err != nil {
		return nil, err
	}
	defer unlock()
	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return nil, err
	}
	items := materializeItems(q.ID, events)

	out := []domain.Item{}
	for _, item := range items {
		if filter.State != "" && item.State != filter.State {
			continue
		}
		if filter.Key != "" && item.Key != filter.Key {
			continue
		}
		out = append(out, item)
		if filter.Limit > 0 && len(out) >= filter.Limit {
			break
		}
	}
	return out, nil
}

func (s *Store) GetItem(ctx context.Context, ref store.QueueRef, key string) (domain.ItemDetails, error) {
	events, err := s.GetItemHistory(ctx, ref, key)
	if err != nil {
		return domain.ItemDetails{}, err
	}
	if len(events) == 0 {
		return domain.ItemDetails{}, store.ErrNoActiveLifecycle
	}
	lifecycles := materializeItems(events[0].QueueID, events)
	if len(lifecycles) == 0 {
		return domain.ItemDetails{}, store.ErrNoActiveLifecycle
	}
	return domain.ItemDetails{
		Current:    lifecycles[len(lifecycles)-1],
		Lifecycles: lifecycles,
		Events:     events,
	}, nil
}

func (s *Store) UpdateItemState(ctx context.Context, ref store.QueueRef, key string, nextState domain.ItemState) (domain.Item, error) {
	return s.update(ctx, ref, key, "", nextState, "")
}

// UpdateByID never falls back to a different lifecycle for the same key.
func (s *Store) UpdateByID(ctx context.Context, ref store.QueueRef, key, id string, state domain.ItemState, note string) (domain.Item, error) {
	if id == "" {
		return domain.Item{}, store.ErrNoActiveLifecycle
	}
	return s.update(ctx, ref, key, id, state, note)
}

func (s *Store) update(ctx context.Context, ref store.QueueRef, key, id string, nextState domain.ItemState, note string) (domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	if len(note) > maxNoteBytes {
		return domain.Item{}, fmt.Errorf("note exceeds %d bytes", maxNoteBytes)
	}
	if !nextState.Valid() {
		return domain.Item{}, store.ErrInvalidStateTransition
	}
	q, unlock, err := s.openQueue(ctx, ref, exclusive)
	if err != nil {
		return domain.Item{}, err
	}
	defer unlock()

	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.Item{}, err
	}
	active, ok := mostRecentActiveLifecycle(q.ID, events, key, id)
	if !ok {
		return domain.Item{}, store.ErrNoActiveLifecycle
	}
	if !domain.ValidTransition(active.State, nextState) {
		return domain.Item{}, store.ErrInvalidStateTransition
	}

	now := s.now()
	event := itemEvent(q.ID, active.ID, key, eventTypeForState(nextState), nextState, now)
	if note != "" {
		event.Metadata["note"] = note
		active.Note = note
	}
	if err := appendEvent(s.eventsPath(q.ID), event); err != nil {
		return domain.Item{}, err
	}
	if err := s.touchQueue(q, now); err != nil {
		return domain.Item{}, err
	}
	active.State = nextState
	active.UpdatedAt = now
	return active, nil
}

func (s *Store) GetItemHistory(ctx context.Context, ref store.QueueRef, key string) ([]domain.ItemEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	q, unlock, err := s.openQueue(ctx, ref, shared)
	if err != nil {
		return nil, err
	}
	defer unlock()
	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return nil, err
	}
	out := []domain.ItemEvent{}
	for _, event := range events {
		if event.Key == key {
			out = append(out, event)
		}
	}
	return out, nil
}

func eventTypeForState(state domain.ItemState) domain.EventType {
	switch state {
	case domain.ItemStateClaimed:
		return domain.EventTypeItemClaimed
	case domain.ItemStateDone:
		return domain.EventTypeItemDone
	case domain.ItemStateFailed:
		return domain.EventTypeItemFailed
	case domain.ItemStateCanceled:
		return domain.EventTypeItemCanceled
	default:
		return domain.EventType("")
	}
}
