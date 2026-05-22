// Package fsstore is the v1 filesystem implementation of store.Store. It
// keeps each queue in its own directory under root/queues/<id>/ with an
// append-only events.jsonl journal protected by an OS-level flock.
package fsstore

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/flock"
	"github.com/google/uuid"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

// Store is a filesystem-backed implementation of store.Store.
type Store struct {
	root string
	now  func() time.Time
}

// Option configures a Store at construction time.
type Option func(*Store)

// WithNow overrides the clock used to stamp queue and event timestamps. The
// returned function MUST be safe to call from inside the per-queue critical
// section.
func WithNow(fn func() time.Time) Option {
	return func(s *Store) { s.now = fn }
}

// New returns a Store rooted at root. Per-queue data lives under
// root/queues/<id>/. The default clock is time.Now().UTC; tests may override
// via WithNow.
func New(root string, opts ...Option) *Store {
	s := &Store{root: root}
	for _, opt := range opts {
		opt(s)
	}
	if s.now == nil {
		s.now = func() time.Time { return time.Now().UTC() }
	}
	return s
}

func (s *Store) CreateQueue(ctx context.Context, input store.CreateQueueInput) (domain.Queue, error) {
	if err := ctx.Err(); err != nil {
		return domain.Queue{}, err
	}
	if strings.TrimSpace(input.Context) == "" {
		return domain.Queue{}, fmt.Errorf("queue context is required")
	}

	now := s.now()
	q := domain.Queue{
		ID:        uuid.NewString(),
		Name:      input.Name,
		Context:   input.Context,
		CreatedAt: now,
		UpdatedAt: now,
	}
	dir := s.queueDir(q.ID)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return domain.Queue{}, err
	}

	unlock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return domain.Queue{}, err
	}
	defer unlock()

	if err := writeJSONFile(filepath.Join(dir, "queue.json"), q); err != nil {
		return domain.Queue{}, err
	}
	event := domain.ItemEvent{
		ID:        uuid.NewString(),
		Type:      domain.EventTypeQueueCreated,
		QueueID:   q.ID,
		CreatedAt: now,
	}
	if err := appendEvent(filepath.Join(dir, "events.jsonl"), event); err != nil {
		return domain.Queue{}, err
	}
	return q, nil
}

func (s *Store) ListQueues(ctx context.Context) ([]domain.Queue, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	queuesRoot := filepath.Join(s.root, "queues")
	entries, err := os.ReadDir(queuesRoot)
	if errors.Is(err, os.ErrNotExist) {
		return []domain.Queue{}, nil
	}
	if err != nil {
		return nil, err
	}

	var queues []domain.Queue
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		q, err := readQueue(filepath.Join(queuesRoot, entry.Name(), "queue.json"))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		queues = append(queues, q)
	}
	sort.SliceStable(queues, func(i, j int) bool {
		return queues[i].UpdatedAt.After(queues[j].UpdatedAt)
	})
	return queues, nil
}

func (s *Store) GetQueue(ctx context.Context, ref store.QueueRef) (domain.QueueDetails, error) {
	if err := ctx.Err(); err != nil {
		return domain.QueueDetails{}, err
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return domain.QueueDetails{}, err
	}
	unlock, err := rlockFile(filepath.Join(s.queueDir(q.ID), "lock"))
	if err != nil {
		return domain.QueueDetails{}, err
	}
	defer unlock()
	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.QueueDetails{}, err
	}
	items := materializeItems(q.ID, events)
	return domain.QueueDetails{Queue: q, Summary: summarize(items)}, nil
}

func (s *Store) DestroyQueue(ctx context.Context, ref store.QueueRef) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return err
	}
	dir := s.queueDir(q.ID)
	unlock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return err
	}
	defer unlock()
	return os.RemoveAll(dir)
}

func (s *Store) PushItem(ctx context.Context, ref store.QueueRef, key string) (domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	if strings.TrimSpace(key) == "" {
		return domain.Item{}, fmt.Errorf("item key is required")
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return domain.Item{}, err
	}

	dir := s.queueDir(q.ID)
	unlock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return domain.Item{}, err
	}
	defer unlock()

	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.Item{}, err
	}
	for _, item := range materializeItems(q.ID, events) {
		if item.Key == key && item.State == domain.ItemStateAvailable {
			return domain.Item{}, store.ErrDuplicateAvailableKey
		}
	}

	now := s.now()
	item := domain.Item{
		ID:        uuid.NewString(),
		QueueID:   q.ID,
		Key:       key,
		State:     domain.ItemStateAvailable,
		CreatedAt: now,
		UpdatedAt: now,
	}
	event := itemEvent(q.ID, item.ID, key, domain.EventTypeItemPushed, domain.ItemStateAvailable, now)
	if err := appendEvent(s.eventsPath(q.ID), event); err != nil {
		return domain.Item{}, err
	}
	if err := s.touchQueue(q, now); err != nil {
		return domain.Item{}, err
	}
	return item, nil
}

func (s *Store) PopItem(ctx context.Context, ref store.QueueRef) (domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return domain.Item{}, err
	}

	dir := s.queueDir(q.ID)
	unlock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return domain.Item{}, err
	}
	defer unlock()

	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.Item{}, err
	}
	items := materializeItems(q.ID, events)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
	for _, item := range items {
		if item.State != domain.ItemStateAvailable {
			continue
		}
		now := s.now()
		event := itemEvent(q.ID, item.ID, item.Key, domain.EventTypeItemClaimed, domain.ItemStateClaimed, now)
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
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return nil, err
	}
	unlock, err := rlockFile(filepath.Join(s.queueDir(q.ID), "lock"))
	if err != nil {
		return nil, err
	}
	defer unlock()
	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return nil, err
	}
	items := materializeItems(q.ID, events)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})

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
	if err := ctx.Err(); err != nil {
		return domain.ItemDetails{}, err
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return domain.ItemDetails{}, err
	}
	events, err := s.GetItemHistory(ctx, store.QueueRef(q.ID), key)
	if err != nil {
		return domain.ItemDetails{}, err
	}
	lifecycles := materializeItems(q.ID, events)
	if len(lifecycles) == 0 {
		return domain.ItemDetails{}, store.ErrNoActiveLifecycle
	}
	sort.SliceStable(lifecycles, func(i, j int) bool {
		return lifecycles[i].CreatedAt.Before(lifecycles[j].CreatedAt)
	})
	return domain.ItemDetails{
		Current:    lifecycles[len(lifecycles)-1],
		Lifecycles: lifecycles,
		Events:     events,
	}, nil
}

func (s *Store) UpdateItemState(ctx context.Context, ref store.QueueRef, key string, nextState domain.ItemState) (domain.Item, error) {
	if err := ctx.Err(); err != nil {
		return domain.Item{}, err
	}
	if !nextState.Valid() {
		return domain.Item{}, store.ErrInvalidStateTransition
	}
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return domain.Item{}, err
	}

	dir := s.queueDir(q.ID)
	unlock, err := lockFile(filepath.Join(dir, "lock"))
	if err != nil {
		return domain.Item{}, err
	}
	defer unlock()

	events, err := readEvents(s.eventsPath(q.ID))
	if err != nil {
		return domain.Item{}, err
	}
	active, ok := mostRecentActiveLifecycle(q.ID, events, key)
	if !ok {
		return domain.Item{}, store.ErrNoActiveLifecycle
	}
	if !domain.ValidTransition(active.State, nextState) {
		return domain.Item{}, store.ErrInvalidStateTransition
	}

	now := s.now()
	event := itemEvent(q.ID, active.ID, key, eventTypeForState(nextState), nextState, now)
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
	q, err := s.resolveQueue(ctx, ref)
	if err != nil {
		return nil, err
	}
	unlock, err := rlockFile(filepath.Join(s.queueDir(q.ID), "lock"))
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

func (s *Store) resolveQueue(ctx context.Context, ref store.QueueRef) (domain.Queue, error) {
	if string(ref) == "" {
		return domain.Queue{}, store.ErrQueueNotFound
	}
	if q, err := readQueue(s.queuePath(string(ref))); err == nil {
		return q, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return domain.Queue{}, err
	}

	queues, err := s.ListQueues(ctx)
	if err != nil {
		return domain.Queue{}, err
	}
	var matches []domain.Queue
	for _, q := range queues {
		if q.Name == string(ref) {
			matches = append(matches, q)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return domain.Queue{}, store.ErrQueueNotFound
	default:
		return domain.Queue{}, store.ErrQueueNameAmbiguous
	}
}

func (s *Store) touchQueue(q domain.Queue, t time.Time) error {
	q.UpdatedAt = t
	return writeJSONFile(s.queuePath(q.ID), q)
}

func (s *Store) queueDir(id string) string {
	return filepath.Join(s.root, "queues", id)
}

func (s *Store) queuePath(id string) string {
	return filepath.Join(s.queueDir(id), "queue.json")
}

func (s *Store) eventsPath(id string) string {
	return filepath.Join(s.queueDir(id), "events.jsonl")
}

func lockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	l := flock.New(path)
	if err := l.Lock(); err != nil {
		return nil, err
	}
	return func() {
		_ = l.Unlock()
		_ = l.Close()
	}, nil
}

func rlockFile(path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	l := flock.New(path)
	if err := l.RLock(); err != nil {
		return nil, err
	}
	return func() {
		_ = l.Unlock()
		_ = l.Close()
	}, nil
}

func readQueue(path string) (domain.Queue, error) {
	var q domain.Queue
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.Queue{}, err
	}
	if err := json.Unmarshal(data, &q); err != nil {
		return domain.Queue{}, err
	}
	return q, nil
}

func writeJSONFile(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	return syncDir(dir)
}

func appendEvent(path string, event domain.ItemEvent) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	createdFile := false
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		createdFile = true
	} else if err != nil {
		return err
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(data, '\n')); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if createdFile {
		return syncDir(dir)
	}
	return nil
}

// syncDir fsyncs a directory so file creations and renames within it survive
// a host crash. Linux requires this — fsyncing a renamed file alone does not
// flush the parent directory's updated entry.
func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func readEvents(path string) ([]domain.ItemEvent, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var events []domain.ItemEvent
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event domain.ItemEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func itemEvent(queueID, itemID, key string, typ domain.EventType, state domain.ItemState, t time.Time) domain.ItemEvent {
	return domain.ItemEvent{
		ID:        uuid.NewString(),
		Type:      typ,
		QueueID:   queueID,
		ItemID:    itemID,
		Key:       key,
		State:     state,
		CreatedAt: t,
		Metadata: map[string]any{
			"state": string(state),
		},
	}
}

func materializeItems(queueID string, events []domain.ItemEvent) []domain.Item {
	byID := make(map[string]domain.Item)
	for _, event := range events {
		if event.QueueID != queueID || event.ItemID == "" {
			continue
		}
		item := byID[event.ItemID]
		if item.ID == "" {
			item = domain.Item{
				ID:        event.ItemID,
				QueueID:   event.QueueID,
				Key:       event.Key,
				CreatedAt: event.CreatedAt,
			}
		}
		item.State = event.State
		item.UpdatedAt = event.CreatedAt
		byID[event.ItemID] = item
	}

	items := make([]domain.Item, 0, len(byID))
	for _, item := range byID {
		items = append(items, item)
	}
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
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

func mostRecentActiveLifecycle(queueID string, events []domain.ItemEvent, key string) (domain.Item, bool) {
	items := materializeItems(queueID, events)
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
	for i := len(items) - 1; i >= 0; i-- {
		item := items[i]
		if item.Key == key && !item.State.Terminal() {
			return item, true
		}
	}
	return domain.Item{}, false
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
