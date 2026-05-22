package store

import (
	"errors"
	"testing"
)

func TestExpectedErrorsListsAllSentinels(t *testing.T) {
	want := []error{
		ErrQueueNotFound,
		ErrQueueNameAmbiguous,
		ErrDuplicateAvailableKey,
		ErrNoAvailableItems,
		ErrInvalidStateTransition,
		ErrNoActiveLifecycle,
		ErrForceRequired,
	}
	if len(ExpectedErrors) != len(want) {
		t.Fatalf("ExpectedErrors length = %d, want %d", len(ExpectedErrors), len(want))
	}
	for _, w := range want {
		var found bool
		for _, g := range ExpectedErrors {
			if errors.Is(g, w) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("ExpectedErrors missing %v", w)
		}
	}
}
