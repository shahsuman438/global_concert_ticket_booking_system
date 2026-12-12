package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"concert-booking/server/internal/booking"
)

type paymentFailedBody struct {
	Error   errorDetail     `json:"error"`
	Booking booking.Booking `json:"booking"`
}

type confirmedBody struct {
	Booking booking.Booking `json:"booking"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Book runs one booking attempt (spec §5) in a single PostgreSQL transaction.
//
// Correctness guarantees:
//   - Idempotency: the (mock_user_id, idempotency_key) primary key is claimed
//     first. A retry with the same key gets the stored response back; nothing
//     else is written.
//   - No overselling: the ticket_inventory row is locked with SELECT ... FOR
//     UPDATE, so every booking for an event/tier runs one at a time, and the
//     availability check and the decrement happen under the same lock.
//   - Atomicity: the inventory decrement, the booking row and the stored
//     response commit together or not at all. Every early return rolls back.
//
// The request must already be normalized and validated.
func (s *Store) Book(ctx context.Context, req booking.Request, pay booking.PaymentSimulator) (booking.Result, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return booking.Result{}, fmt.Errorf("begin booking tx: %w", err)
	}
	// Rolls back on every path that does not reach Commit (a no-op after Commit).
	// For 404/409/500 this also releases the idempotency key claim, so the
	// client may retry with the same key.
	defer tx.Rollback(context.Background()) //nolint:errcheck

	hash := req.Hash()

	// Step 1: claim the idempotency key. If another transaction is inserting the
	// same key right now, this INSERT blocks on the primary key until that
	// transaction commits (we then see its row) or rolls back (we then insert).
	// So there is never an "in progress" record visible to us.
	tag, err := tx.Exec(ctx, `
		INSERT INTO idempotency_records (mock_user_id, idempotency_key, request_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (mock_user_id, idempotency_key) DO NOTHING`,
		req.MockUserID, req.IdempotencyKey, hash)
	if err != nil {
		return booking.Result{}, fmt.Errorf("claim idempotency key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return replay(ctx, tx, req, hash)
	}

	// Step 2: lock the inventory row. Concurrent bookings for this event/tier
	// wait here until we commit or roll back, then read the updated quantity.
	// Each transaction locks at most one inventory row, so it cannot deadlock.
	var priceCents, available int
	err = tx.QueryRow(ctx, `
		SELECT price_cents, available_quantity
		FROM ticket_inventory
		WHERE event_id = $1 AND tier = $2
		FOR UPDATE`,
		req.EventID, req.Tier).Scan(&priceCents, &available)
	if errors.Is(err, pgx.ErrNoRows) {
		return booking.Result{}, booking.ErrEventNotFound
	}
	if err != nil {
		return booking.Result{}, fmt.Errorf("lock inventory: %w", err)
	}

	// Step 3: re-check availability while holding the lock. All-or-nothing:
	// never book fewer tickets than requested.
	if available < req.Quantity {
		return booking.Result{}, booking.InsufficientInventory(req.Tier, available)
	}

	// Step 4: price comes from the database, never from the client.
	total := priceCents * req.Quantity
	status := booking.StatusConfirmed
	if err := pay.Charge(ctx, total, req.SimulatePaymentFailure); err != nil {
		if !errors.Is(err, booking.ErrPaymentDeclined) {
			return booking.Result{}, fmt.Errorf("charge payment: %w", err)
		}
		status = booking.StatusPaymentFailed
	}

	// Step 5: only a successful payment consumes inventory. The CHECK
	// constraint on available_quantity is a second line of defence.
	if status == booking.StatusConfirmed {
		if _, err := tx.Exec(ctx, `
			UPDATE ticket_inventory
			SET available_quantity = available_quantity - $3
			WHERE event_id = $1 AND tier = $2`,
			req.EventID, req.Tier, req.Quantity); err != nil {
			return booking.Result{}, fmt.Errorf("decrement inventory: %w", err)
		}
	}

	b := booking.Booking{
		EventID:         req.EventID,
		Tier:            req.Tier,
		Quantity:        req.Quantity,
		UnitPriceCents:  priceCents,
		TotalPriceCents: total,
		Status:          status,
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO bookings (id, event_id, tier, quantity, unit_price_cents, total_price_cents, status, mock_user_id)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, $5, $6, $7)
		RETURNING id::text, created_at`,
		b.EventID, b.Tier, b.Quantity, b.UnitPriceCents, b.TotalPriceCents, b.Status, req.MockUserID,
	).Scan(&b.ID, &b.CreatedAt); err != nil {
		return booking.Result{}, fmt.Errorf("insert booking: %w", err)
	}

	httpStatus := http.StatusCreated
	var body any = confirmedBody{Booking: b}
	if status == booking.StatusPaymentFailed {
		httpStatus = http.StatusPaymentRequired
		body = paymentFailedBody{
			Error:   errorDetail{Code: booking.CodePaymentFailed, Message: "The payment was declined. No tickets were booked."},
			Booking: b,
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return booking.Result{}, fmt.Errorf("marshal response: %w", err)
	}

	// Step 6: store the response for replays. We return the body as PostgreSQL
	// stored it (jsonb normalizes it), so the first response and every replay
	// are byte-for-byte identical.
	var stored []byte
	if err := tx.QueryRow(ctx, `
		UPDATE idempotency_records
		SET booking_id = $3, response_status = $4, response_body = $5
		WHERE mock_user_id = $1 AND idempotency_key = $2
		RETURNING response_body`,
		req.MockUserID, req.IdempotencyKey, b.ID, httpStatus, raw,
	).Scan(&stored); err != nil {
		return booking.Result{}, fmt.Errorf("store idempotent response: %w", err)
	}

	// Step 7: commit before responding. If the commit fails, the caller gets an
	// error (500), never a success-shaped body.
	if err := tx.Commit(ctx); err != nil {
		return booking.Result{}, fmt.Errorf("commit booking: %w", err)
	}
	return booking.Result{Status: httpStatus, Body: stored}, nil
}

// replay handles a key that is already claimed by a committed transaction.
func replay(ctx context.Context, tx pgx.Tx, req booking.Request, hash string) (booking.Result, error) {
	var storedHash string
	var status *int
	var body []byte
	if err := tx.QueryRow(ctx, `
		SELECT request_hash, response_status, response_body
		FROM idempotency_records
		WHERE mock_user_id = $1 AND idempotency_key = $2`,
		req.MockUserID, req.IdempotencyKey,
	).Scan(&storedHash, &status, &body); err != nil {
		return booking.Result{}, fmt.Errorf("load idempotency record: %w", err)
	}
	if storedHash != hash {
		return booking.Result{}, booking.ErrIdempotencyKeyReused
	}
	// Records are only committed with a response, so this is unexpected.
	if status == nil || body == nil {
		return booking.Result{}, errors.New("idempotency record has no stored response")
	}
	return booking.Result{Status: *status, Body: body, Replayed: true}, nil
}
