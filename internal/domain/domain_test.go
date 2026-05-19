package domain

import "testing"

func TestValidTransition(t *testing.T) {
	tests := []struct {
		name string
		from ItemState
		to   ItemState
		want bool
	}{
		{"available to claimed", ItemStateAvailable, ItemStateClaimed, true},
		{"claimed to done", ItemStateClaimed, ItemStateDone, true},
		{"available to done rejected", ItemStateAvailable, ItemStateDone, false},
		{"terminal to claimed rejected", ItemStateFailed, ItemStateClaimed, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidTransition(tt.from, tt.to); got != tt.want {
				t.Fatalf("ValidTransition(%q, %q) = %v, want %v", tt.from, tt.to, got, tt.want)
			}
		})
	}
}
