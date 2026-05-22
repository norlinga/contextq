package domain

import "testing"

func TestValidTransitionExhaustive(t *testing.T) {
	states := []ItemState{
		ItemStateAvailable,
		ItemStateClaimed,
		ItemStateDone,
		ItemStateFailed,
		ItemStateCanceled,
	}
	allowed := map[[2]ItemState]bool{
		{ItemStateAvailable, ItemStateClaimed}:  true,
		{ItemStateAvailable, ItemStateCanceled}: true,
		{ItemStateClaimed, ItemStateDone}:       true,
		{ItemStateClaimed, ItemStateFailed}:     true,
		{ItemStateClaimed, ItemStateCanceled}:   true,
	}

	for _, from := range states {
		for _, to := range states {
			want := allowed[[2]ItemState{from, to}]
			name := string(from) + "->" + string(to)
			t.Run(name, func(t *testing.T) {
				if got := ValidTransition(from, to); got != want {
					t.Fatalf("ValidTransition(%q, %q) = %v, want %v", from, to, got, want)
				}
			})
		}
	}
}
