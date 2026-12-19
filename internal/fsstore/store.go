// Package fsstore is the v1 filesystem implementation of store.Store. It
// keeps each queue in its own directory under root/queues/<id>/ with an
// append-only events.jsonl journal protected by an OS-level flock.
package fsstore

import "time"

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
