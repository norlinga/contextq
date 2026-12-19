package fsstore

import (
	"fmt"
	"os"
	"testing"

	"github.com/norlinga/contextq/internal/domain"
	"github.com/norlinga/contextq/internal/store"
)

// Keep one available item behind a growing history of completed work.
// All sub-benchmarks use the same journal, normally hot in the OS cache.
func BenchmarkJournal(b *testing.B) {
	for _, completed := range []int{0, 100, 1000} {
		b.Run(fmt.Sprintf("completed=%d", completed), func(b *testing.B) {
			ctx := b.Context()
			s := New(b.TempDir())
			q, err := s.CreateQueue(ctx, store.CreateQueueInput{Context: "benchmark"})
			if err != nil {
				b.Fatal(err)
			}
			ref := store.QueueRef(q.ID)
			keys := make([]string, completed+1)
			for i := range keys {
				keys[i] = fmt.Sprintf("pkg/file-%06d.go", i)
			}
			items, err := s.PushMany(ctx, ref, keys)
			if err != nil {
				b.Fatal(err)
			}
			// Seed the history in one batch to avoid quadratic setup time.
			path := s.eventsPath(q.ID)
			if completed > 0 {
				events := make([]domain.ItemEvent, 0, 2*completed)
				for _, item := range items[:completed] {
					events = append(events,
						itemEvent(q.ID, item.ID, item.Key, domain.EventTypeItemClaimed, domain.ItemStateClaimed, s.now()),
						itemEvent(q.ID, item.ID, item.Key, domain.EventTypeItemDone, domain.ItemStateDone, s.now()))
				}
				if err := appendEvent(path, events...); err != nil {
					b.Fatal(err)
				}
			}
			info, err := os.Stat(path)
			if err != nil {
				b.Fatal(err)
			}
			b.Run("Replay", func(b *testing.B) {
				b.SetBytes(info.Size())
				b.ReportAllocs()
				for b.Loop() {
					events, err := readEvents(path)
					if err != nil {
						b.Fatal(err)
					}
					if len(materializeItems(q.ID, events)) != len(keys) {
						b.Fatal("incomplete replay")
					}
				}
			})
			b.Run("ListAvailable", func(b *testing.B) {
				filter := store.ListItemsFilter{State: domain.ItemStateAvailable, Limit: 1}
				b.ReportAllocs()
				for b.Loop() {
					got, err := s.ListItems(ctx, ref, filter)
					if err != nil || len(got) != 1 || got[0].Key != keys[completed] {
						b.Fatalf("list returned %v, error %v", got, err)
					}
				}
			})
			b.Run("Pop", func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					got, err := s.PopAs(ctx, ref, "worker", "request")
					if err != nil || got.Key != keys[completed] {
						b.Fatalf("pop returned %v, error %v", got, err)
					}
					// Undo only the claim outside the timer. Every iteration
					// performs a fresh claim, including file sync and rename.
					b.StopTimer()
					if err := os.Truncate(path, info.Size()); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
			})
		})
	}
}
