// Package store defines the backend-independent storage interface used by
// the contextq CLI. The fsstore package provides the v1 filesystem
// implementation; future backends (e.g. SQLite) consume the same interface.
package store

import (
	"context"
	"errors"

	"github.com/norlinga/contextq/internal/domain"
)

// Sentinel errors returned by Store implementations. Callers should compare
// with errors.Is; the set is enumerated by ExpectedErrors.
var (
	ErrQueueNotFound          = errors.New("queue not found")
	ErrQueueNameAmbiguous     = errors.New("queue name ambiguous")
	ErrDuplicateAvailableKey  = errors.New("duplicate available key")
	ErrNoAvailableItems       = errors.New("no available items")
	ErrInvalidStateTransition = errors.New("invalid state transition")
	ErrNoActiveLifecycle      = errors.New("no active lifecycle")
	ErrForceRequired          = errors.New("force required")
)

// ExpectedErrors enumerates the sentinel errors that are part of the v1
// storage contract. External callers should treat these as a closed set; any
// other error returned from a Store method indicates an unexpected condition.
var ExpectedErrors = []error{
	ErrQueueNotFound,
	ErrQueueNameAmbiguous,
	ErrDuplicateAvailableKey,
	ErrNoAvailableItems,
	ErrInvalidStateTransition,
	ErrNoActiveLifecycle,
	ErrForceRequired,
}

// QueueRef identifies a queue by either its UUID or its (unique) name.
// Resolution semantics are defined by the Store implementation.
type QueueRef string

// CreateQueueInput is the payload accepted by Store.CreateQueue.
type CreateQueueInput struct {
	Name    string
	Context string
}

// ListItemsFilter narrows the results of Store.ListItems. A zero-value
// filter returns every item in the queue.
type ListItemsFilter struct {
	State domain.ItemState
	Key   string
	Limit int
}

// Store is the backend-independent contextq storage contract. Implementations
// MUST preserve the agent race-protection guarantees documented in the
// fsstore sidecar: serialize mutations under a per-queue lock, never create
// duplicate AVAILABLE lifecycles for the same key, and pop in FIFO order.
type Store interface {
	CreateQueue(ctx context.Context, input CreateQueueInput) (domain.Queue, error)
	ListQueues(ctx context.Context) ([]domain.Queue, error)
	GetQueue(ctx context.Context, ref QueueRef) (domain.QueueDetails, error)
	DestroyQueue(ctx context.Context, ref QueueRef) error

	PushMany(ctx context.Context, ref QueueRef, keys []string) ([]domain.Item, error)
	PopAs(ctx context.Context, ref QueueRef, worker, requestID string) (domain.Item, error)
	UpdateByID(ctx context.Context, ref QueueRef, key, id string, state domain.ItemState, note string) (domain.Item, error)
	PushItem(ctx context.Context, ref QueueRef, key string) (domain.Item, error)
	PopItem(ctx context.Context, ref QueueRef) (domain.Item, error)
	ListItems(ctx context.Context, ref QueueRef, filter ListItemsFilter) ([]domain.Item, error)
	GetItem(ctx context.Context, ref QueueRef, key string) (domain.ItemDetails, error)
	UpdateItemState(ctx context.Context, ref QueueRef, key string, nextState domain.ItemState) (domain.Item, error)
	GetItemHistory(ctx context.Context, ref QueueRef, key string) ([]domain.ItemEvent, error)
}

// ErrorCode maps expected errors to the public CLI and MCP codes.
func ErrorCode(err error) string {
	switch {
	case errors.Is(err, ErrQueueNotFound):
		return "queue_not_found"
	case errors.Is(err, ErrQueueNameAmbiguous):
		return "queue_name_ambiguous"
	case errors.Is(err, ErrDuplicateAvailableKey):
		return "duplicate_available_key"
	case errors.Is(err, ErrNoAvailableItems):
		return "no_available_items"
	case errors.Is(err, ErrInvalidStateTransition):
		return "invalid_state_transition"
	case errors.Is(err, ErrNoActiveLifecycle):
		return "no_active_lifecycle"
	case errors.Is(err, ErrForceRequired):
		return "force_required"
	default:
		return "error"
	}
}
