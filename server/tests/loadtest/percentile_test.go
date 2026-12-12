package loadtest_test

import (
	"testing"
	"time"

	"concert-booking/server/internal/stats"
)

func TestPercentile(t *testing.T) {
	hundred := make([]time.Duration, 100)
	for i := range hundred {
		hundred[i] = time.Duration(i + 1)
	}
	tests := []struct {
		name   string
		sorted []time.Duration
		p      int
		want   time.Duration
	}{
		{"empty", nil, 95, 0},
		{"one value", []time.Duration{7}, 95, 7},
		{"p50 of 1..100", hundred, 50, 50},
		{"p95 of 1..100", hundred, 95, 95},
		{"rounds the rank up", []time.Duration{1, 2, 3}, 50, 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := stats.Percentile(tc.sorted, tc.p); got != tc.want {
				t.Errorf("percentile(p=%d) = %d, want %d", tc.p, got, tc.want)
			}
		})
	}
}
