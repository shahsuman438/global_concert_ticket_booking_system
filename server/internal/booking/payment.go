package booking

import "context"

// LocalSimulator is a deterministic, in-process payment simulator. It declines
// only when the request asks it to, and never makes a network call.
type LocalSimulator struct{}

func (LocalSimulator) Charge(_ context.Context, _ int, simulateFailure bool) error {
	if simulateFailure {
		return ErrPaymentDeclined
	}
	return nil
}
