package notification

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"time"
)

// Simulator stands in for an email provider. It sends nothing; it logs the
// message without its address.
type Simulator struct {
	Logger *slog.Logger
	// Delay imitates the time a provider takes.
	Delay time.Duration
	// FailureRate is the share of sends, from 0 to 1, that fail.
	FailureRate float64
}

// Send implements Sender.
func (s Simulator) Send(ctx context.Context, m Message) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(s.Delay):
	}
	if rand.Float64() < s.FailureRate {
		return errors.New("simulated email provider failure")
	}
	s.Logger.Info("simulated email sent", "dedupeKey", m.DedupeKey, "subject", m.Subject, "body", m.Body)
	return nil
}
