package tasks

import (
	"math/rand/v2"
	"time"
)

// Backoff is exponential backoff with equal jitter: half of each delay is fixed
// and half is random. The fixed half stops a task from using up its few
// attempts within seconds; the random half spreads tasks that failed together.
type Backoff struct {
	Base time.Duration
	Cap  time.Duration
	// Rand returns a number in [0, 1). Nil means math/rand.
	Rand func() float64
}

// DefaultBackoff waits about 100 s, then about 200 s.
var DefaultBackoff = Backoff{Base: defaultBackoffBase, Cap: defaultBackoffCap}

// Delay returns how long to wait after the given failed attempt (1 or more).
func (b Backoff) Delay(attempt int) time.Duration {
	ceiling := b.Base
	for i := 1; i < attempt && ceiling < b.Cap; i++ {
		ceiling *= 2
	}
	ceiling = min(ceiling, b.Cap)

	random := b.Rand
	if random == nil {
		random = rand.Float64
	}
	half := ceiling / 2
	return half + time.Duration(random()*float64(half))
}
