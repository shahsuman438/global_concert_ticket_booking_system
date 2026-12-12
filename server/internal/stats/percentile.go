// Package stats has the statistics used by the load checks.
package stats

import "time"

// Percentile returns the p-th percentile of sorted, by the nearest-rank method.
func Percentile(sorted []time.Duration, p int) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	rank := (p*len(sorted) + 99) / 100
	return sorted[max(rank, 1)-1]
}
