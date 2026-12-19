package fsstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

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
