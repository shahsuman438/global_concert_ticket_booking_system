package booking

import (
	"context"
	"errors"
)

// ErrPaymentDeclined is returned by a PaymentSimulator when the charge fails.
var ErrPaymentDeclined = errors.New("payment declined")

// PaymentSimulator charges an amount. Implementations must be fast and local:
// Charge is called while the inventory row lock is held.
type PaymentSimulator interface {
	Charge(ctx context.Context, amountCents int, simulateFailure bool) error
}

// LocalSimulator is a deterministic, in-process payment simulator. It declines
// only when the request asks it to, and never makes a network call.
type LocalSimulator struct{}

func (LocalSimulator) Charge(_ context.Context, _ int, simulateFailure bool) error {
	if simulateFailure {
		return ErrPaymentDeclined
	}
	return nil
}
