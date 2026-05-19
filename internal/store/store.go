package store

import (
	"context"
	"errors"

	"github.com/norlinga/contextq/internal/domain"
)

var (
	ErrQueueNotFound          = errors.New("queue not found")
	ErrQueueNameAmbiguous     = errors.New("queue name ambiguous")
	ErrDuplicateAvailableKey  = errors.New("duplicate available key")
	ErrNoAvailableItems       = errors.New("no available items")
	ErrInvalidStateTransition = errors.New("invalid state transition")
	ErrNoActiveLifecycle      = errors.New("no active lifecycle")
	ErrForceRequired          = errors.New("force required")
)

type QueueRef struct {
	Value string
}

type CreateQueueInput struct {
	Name    string
	Context string
}

type ListQueuesFilter struct{}

type ListItemsFilter struct {
	State domain.ItemState
	Key   string
	Limit int
}

type Store interface {
	CreateQueue(ctx context.Context, input CreateQueueInput) (domain.Queue, error)
	ListQueues(ctx context.Context, filter ListQueuesFilter) ([]domain.Queue, error)
	GetQueue(ctx context.Context, ref QueueRef) (domain.QueueDetails, error)
	DestroyQueue(ctx context.Context, ref QueueRef) error

	PushItem(ctx context.Context, ref QueueRef, key string) (domain.Item, error)
	PopItem(ctx context.Context, ref QueueRef) (domain.Item, error)
	ListItems(ctx context.Context, ref QueueRef, filter ListItemsFilter) ([]domain.Item, error)
	GetItem(ctx context.Context, ref QueueRef, key string) (domain.ItemDetails, error)
	UpdateItemState(ctx context.Context, ref QueueRef, key string, nextState domain.ItemState) (domain.Item, error)
	GetItemHistory(ctx context.Context, ref QueueRef, key string) ([]domain.ItemEvent, error)
}
