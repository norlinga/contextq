package fsstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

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
