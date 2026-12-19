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

// JSON can escape one byte as six. Even with maximum metadata, new
// events leave 4 KiB for the envelope within the original 64 KiB limit.
// Allow larger lines for transitions on keys written by older releases.
const (
	maxKeyBytes       = 8192
	maxWorkerBytes    = 1024
	maxRequestIDBytes = 1024
	maxNoteBytes      = 2048
	maxLineBytes      = 128 * 1024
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

	unlock, err := s.lock(ctx, q.ID, exclusive)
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

	queues := []domain.Queue{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		unlock, err := s.lock(ctx, entry.Name(), shared)
		if err != nil {
			return nil, err
		}
		q, err := readQueue(s.queuePath(entry.Name()))
		unlock()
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
	q, unlock, err := s.openQueue(ctx, ref, shared)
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
	q, unlock, err := s.openQueue(ctx, ref, exclusive)
	if err != nil {
		return err
	}
	defer unlock()
	return os.RemoveAll(s.queueDir(q.ID))
}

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

func (s *Store) resolveQueueID(ctx context.Context, ref store.QueueRef) (string, error) {
	if string(ref) == "" {
		return "", store.ErrQueueNotFound
	}
	if _, err := uuid.Parse(string(ref)); err == nil && len(ref) == 36 {
		if _, err := os.Stat(s.queuePath(string(ref))); err == nil {
			return string(ref), nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	queues, err := s.ListQueues(ctx)
	if err != nil {
		return "", err
	}
	var matches []domain.Queue
	for _, q := range queues {
		if q.Name == string(ref) {
			matches = append(matches, q)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0].ID, nil
	case 0:
		return "", store.ErrQueueNotFound
	default:
		return "", store.ErrQueueNameAmbiguous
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

type lockMode int

const (
	shared lockMode = iota
	exclusive
)

// Keep the lock inode alive across deletion, including while waiters hold it.
func (s *Store) lock(ctx context.Context, id string, mode lockMode) (func(), error) {
	dir := filepath.Join(s.root, "locks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	l := flock.New(filepath.Join(dir, id+".lock"))
	acquire := l.TryLockContext
	if mode == shared {
		acquire = l.TryRLockContext
	}
	unlock := func() { _ = l.Close() }
	_, err := acquire(ctx, 10*time.Millisecond)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func (s *Store) openQueue(ctx context.Context, ref store.QueueRef, mode lockMode) (domain.Queue, func(), error) {
	id, err := s.resolveQueueID(ctx, ref)
	if err != nil {
		return domain.Queue{}, nil, err
	}
	unlock, err := s.lock(ctx, id, mode)
	if err != nil {
		return domain.Queue{}, nil, err
	}
	// A destroy may have won the lock after resolution. Never redirect a
	// pending operation to a new queue that happens to have the same name.
	q, err := readQueue(s.queuePath(id))
	if err != nil {
		unlock()
		if errors.Is(err, os.ErrNotExist) {
			err = store.ErrQueueNotFound
		}
		return domain.Queue{}, nil, err
	}
	return q, unlock, nil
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
	if _, err := uuid.Parse(q.ID); err != nil || q.ID != filepath.Base(filepath.Dir(path)) {
		return domain.Queue{}, fmt.Errorf("invalid queue ID in metadata")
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

func appendEvent(path string, events ...domain.ItemEvent) error {
	var data strings.Builder
	encoder := json.NewEncoder(&data)
	for _, event := range events {
		start := data.Len()
		if err := encoder.Encode(event); err != nil {
			return err
		}
		if data.Len()-start >= maxLineBytes {
			return fmt.Errorf("event exceeds journal line limit")
		}
	}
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

	if _, err := f.WriteString(data.String()); err != nil {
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
	scanner.Buffer(nil, maxLineBytes)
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
