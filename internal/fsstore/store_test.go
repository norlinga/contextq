package fsstore

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/flock"
	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

func TestInjectedClockIsUsedForTimestamps(t *testing.T) {
	fixed := time.Date(2026, 5, 21, 12, 0, 0, 0, time.UTC)
	s := New(t.TempDir(), WithNow(func() time.Time { return fixed }))
	q, err := s.CreateQueue(context.Background(), store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if !q.CreatedAt.Equal(fixed) {
		t.Fatalf("CreatedAt = %v, want %v", q.CreatedAt, fixed)
	}
	if !q.UpdatedAt.Equal(fixed) {
		t.Fatalf("UpdatedAt = %v, want %v", q.UpdatedAt, fixed)
	}

	later := fixed.Add(2 * time.Hour)
	*timeForTest(s) = func() time.Time { return later }
	item, err := s.PushItem(context.Background(), store.QueueRef(q.ID), "k")
	if err != nil {
		t.Fatalf("PushItem() error = %v", err)
	}
	if !item.CreatedAt.Equal(later) {
		t.Fatalf("item CreatedAt = %v, want %v", item.CreatedAt, later)
	}
}

func timeForTest(s *Store) *func() time.Time { return &s.now }

func TestPushPopAndCompleteItem(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())

	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work on files", Name: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("PushItem() error = %v", err)
	}

	popped, err := s.PopItem(ctx, store.QueueRef("work"))
	if err != nil {
		t.Fatalf("PopItem() error = %v", err)
	}
	if popped.Key != "pkg/foo.go" || popped.State != domain.ItemStateClaimed {
		t.Fatalf("PopItem() = (%q, %q), want key pkg/foo.go state CLAIMED", popped.Key, popped.State)
	}

	done, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateDone)
	if err != nil {
		t.Fatalf("UpdateItemState() error = %v", err)
	}
	if done.State != domain.ItemStateDone {
		t.Fatalf("UpdateItemState() state = %q, want DONE", done.State)
	}
}

func TestDuplicateAvailableKeyRejectedUntilTerminal(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("PushItem() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); !errors.Is(err, store.ErrDuplicateAvailableKey) {
		t.Fatalf("duplicate PushItem() error = %v, want ErrDuplicateAvailableKey", err)
	}

	if _, err := s.PopItem(ctx, store.QueueRef(q.ID)); err != nil {
		t.Fatalf("PopItem() error = %v", err)
	}
	if _, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateFailed); err != nil {
		t.Fatalf("UpdateItemState() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("re-enqueue PushItem() error = %v", err)
	}
}

func TestPopUsesFIFOOrder(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "first"); err != nil {
		t.Fatalf("PushItem(first) error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "second"); err != nil {
		t.Fatalf("PushItem(second) error = %v", err)
	}
	popped, err := s.PopItem(ctx, store.QueueRef(q.ID))
	if err != nil {
		t.Fatalf("PopItem() error = %v", err)
	}
	if popped.Key != "first" {
		t.Fatalf("PopItem() key = %q, want first", popped.Key)
	}
}

func TestStoreReloadsJournalState(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	s := New(root)
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work", Name: "reload"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("PushItem() error = %v", err)
	}
	if _, err := s.PopItem(ctx, store.QueueRef(q.ID)); err != nil {
		t.Fatalf("PopItem() error = %v", err)
	}

	reloaded := New(root)
	details, err := reloaded.GetQueue(ctx, store.QueueRef("reload"))
	if err != nil {
		t.Fatalf("GetQueue() after reload error = %v", err)
	}
	if details.Summary.TotalItems != 1 || details.Summary.Claimed != 1 {
		t.Fatalf("summary after reload = %+v, want total=1 claimed=1", details.Summary)
	}

	item, err := reloaded.GetItem(ctx, store.QueueRef(q.ID), "pkg/foo.go")
	if err != nil {
		t.Fatalf("GetItem() after reload error = %v", err)
	}
	if item.Current.State != domain.ItemStateClaimed {
		t.Fatalf("current state after reload = %q, want CLAIMED", item.Current.State)
	}
}

func TestAmbiguousQueueNameRejected(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	for i := 0; i < 2; i++ {
		if _, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work", Name: "duplicate"}); err != nil {
			t.Fatalf("CreateQueue(%d) error = %v", i, err)
		}
	}

	if _, err := s.GetQueue(ctx, store.QueueRef("duplicate")); !errors.Is(err, store.ErrQueueNameAmbiguous) {
		t.Fatalf("GetQueue(duplicate) error = %v, want ErrQueueNameAmbiguous", err)
	}
}

func TestInvalidTransitionsRejected(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("PushItem() error = %v", err)
	}

	if _, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateDone); !errors.Is(err, store.ErrInvalidStateTransition) {
		t.Fatalf("AVAILABLE -> DONE error = %v, want ErrInvalidStateTransition", err)
	}
	if _, err := s.PopItem(ctx, store.QueueRef(q.ID)); err != nil {
		t.Fatalf("PopItem() error = %v", err)
	}
	if _, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateCanceled); err != nil {
		t.Fatalf("CLAIMED -> CANCELED error = %v", err)
	}
	if _, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateDone); !errors.Is(err, store.ErrNoActiveLifecycle) {
		t.Fatalf("terminal update error = %v, want ErrNoActiveLifecycle", err)
	}
}

func TestHistoryIncludesAllLifecyclesForKey(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if _, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go"); err != nil {
		t.Fatalf("PushItem(first) error = %v", err)
	}
	first, err := s.PopItem(ctx, store.QueueRef(q.ID))
	if err != nil {
		t.Fatalf("PopItem(first) error = %v", err)
	}
	if _, err := s.UpdateItemState(ctx, store.QueueRef(q.ID), "pkg/foo.go", domain.ItemStateFailed); err != nil {
		t.Fatalf("UpdateItemState(first) error = %v", err)
	}
	second, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go")
	if err != nil {
		t.Fatalf("PushItem(second) error = %v", err)
	}

	history, err := s.GetItemHistory(ctx, store.QueueRef(q.ID), "pkg/foo.go")
	if err != nil {
		t.Fatalf("GetItemHistory() error = %v", err)
	}
	if len(history) != 4 {
		t.Fatalf("history length = %d, want 4", len(history))
	}
	if first.ID == second.ID {
		t.Fatalf("re-enqueue reused item id %q", first.ID)
	}
	details, err := s.GetItem(ctx, store.QueueRef(q.ID), "pkg/foo.go")
	if err != nil {
		t.Fatalf("GetItem() error = %v", err)
	}
	if details.Current.ID != second.ID || details.Current.State != domain.ItemStateAvailable {
		t.Fatalf("current lifecycle = (%q, %q), want second AVAILABLE", details.Current.ID, details.Current.State)
	}
}

func TestResolveQueueByNamePropagatesCanceledContext(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.CreateQueue(context.Background(), store.CreateQueueInput{Context: "work", Name: "named"}); err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.resolveQueue(ctx, store.QueueRef("named")); !errors.Is(err, context.Canceled) {
		t.Fatalf("resolveQueue(canceled, named) error = %v, want context.Canceled", err)
	}
}

func TestReadBlocksWhileExclusiveLockHeld(t *testing.T) {
	s := New(t.TempDir())
	q, err := s.CreateQueue(context.Background(), store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	lockPath := filepath.Join(s.queueDir(q.ID), "lock")
	holder := flock.New(lockPath)
	if err := holder.Lock(); err != nil {
		t.Fatalf("acquire exclusive lock: %v", err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := s.ListItems(context.Background(), store.QueueRef(q.ID), store.ListItemsFilter{})
		done <- err
	}()

	select {
	case err := <-done:
		t.Fatalf("ListItems returned (err=%v) while exclusive lock held; reader is not honoring the lock", err)
	case <-time.After(150 * time.Millisecond):
	}

	if err := holder.Unlock(); err != nil {
		t.Fatalf("release exclusive lock: %v", err)
	}
	_ = holder.Close()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ListItems error after lock released: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ListItems did not unblock within 2s after exclusive lock released")
	}
}

func TestDestroyQueueRemovesData(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work", Name: "delete-me"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}
	if err := s.DestroyQueue(ctx, store.QueueRef(q.ID)); err != nil {
		t.Fatalf("DestroyQueue() error = %v", err)
	}
	if _, err := s.GetQueue(ctx, store.QueueRef(q.ID)); !errors.Is(err, store.ErrQueueNotFound) {
		t.Fatalf("GetQueue() after destroy error = %v, want ErrQueueNotFound", err)
	}
}

func TestConcurrentDuplicatePushAllowsOnlyOneAvailableLifecycle(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	const workers = 16
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.PushItem(ctx, store.QueueRef(q.ID), "pkg/foo.go")
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	var successes int
	var duplicates int
	for err := range errs {
		switch {
		case err == nil:
			successes++
		case errors.Is(err, store.ErrDuplicateAvailableKey):
			duplicates++
		default:
			t.Fatalf("unexpected PushItem error = %v", err)
		}
	}
	if successes != 1 || duplicates != workers-1 {
		t.Fatalf("successes=%d duplicates=%d, want 1 and %d", successes, duplicates, workers-1)
	}
	items, err := s.ListItems(ctx, store.QueueRef(q.ID), store.ListItemsFilter{})
	if err != nil {
		t.Fatalf("ListItems() error = %v", err)
	}
	if len(items) != 1 || items[0].State != domain.ItemStateAvailable {
		t.Fatalf("items = %+v, want one AVAILABLE lifecycle", items)
	}
}

func TestConcurrentPopClaimsEachItemOnce(t *testing.T) {
	ctx := context.Background()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "work"})
	if err != nil {
		t.Fatalf("CreateQueue() error = %v", err)
	}

	const workers = 12
	for i := 0; i < workers; i++ {
		if _, err := s.PushItem(ctx, store.QueueRef(q.ID), fmt.Sprintf("key-%02d", i)); err != nil {
			t.Fatalf("PushItem(%d) error = %v", i, err)
		}
	}

	var wg sync.WaitGroup
	results := make(chan domain.Item, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := s.PopItem(ctx, store.QueueRef(q.ID))
			if err != nil {
				errs <- err
				return
			}
			results <- item
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("unexpected PopItem error = %v", err)
	}
	claimed := make(map[string]bool)
	for item := range results {
		if item.State != domain.ItemStateClaimed {
			t.Fatalf("popped state = %q, want CLAIMED", item.State)
		}
		if claimed[item.ID] {
			t.Fatalf("item %q was claimed more than once", item.ID)
		}
		claimed[item.ID] = true
	}
	if len(claimed) != workers {
		t.Fatalf("claimed count = %d, want %d", len(claimed), workers)
	}
	details, err := s.GetQueue(ctx, store.QueueRef(q.ID))
	if err != nil {
		t.Fatalf("GetQueue() error = %v", err)
	}
	if details.Summary.Claimed != workers || details.Summary.Available != 0 {
		t.Fatalf("summary = %+v, want claimed=%d available=0", details.Summary, workers)
	}
}

func TestBatchValidationPreservesJournal(t *testing.T) {
	ctx := t.Context()
	s := New(t.TempDir())
	q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ref := store.QueueRef(q.ID)
	for _, keys := range [][]string{nil, {"a", "a"}, {"a", " "}, {"a", strings.Repeat("x", 65536)}} {
		if _, err := s.PushMany(ctx, ref, keys); err == nil {
			t.Fatal("accepted invalid batch")
		}
	}
	if _, err := s.PushItem(ctx, ref, "valid"); err != nil {
		t.Fatal(err)
	}
	item, err := s.PopItem(ctx, ref)
	if err != nil || item.Key != "valid" {
		t.Fatal(item, err)
	}
}

func TestQueueNamesAreNeverPaths(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	q, err := s.CreateQueue(t.Context(), store.CreateQueueInput{Context: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetQueue(t.Context(), store.QueueRef("../queues/"+q.ID)); !errors.Is(err, store.ErrQueueNotFound) {
		t.Fatal(err)
	}
}
