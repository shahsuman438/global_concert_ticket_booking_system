package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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

// lockTimeout bounds every lock wait in the booking transaction.
const lockTimeout = "3s"

// pgLockNotAvailable is the SQLSTATE for a lock_timeout expiry.
const pgLockNotAvailable = "55P03"

// Book runs one booking attempt in a single PostgreSQL transaction.
//
// Correctness guarantees:
//   - Idempotency: the (mock_user_id, idempotency_key) primary key is claimed
//     first. A retry with the same key gets the stored response back; nothing
//     else is written.
//   - No overselling: the ticket_inventory rows are locked with SELECT ... FOR
//     UPDATE, so bookings for an event/tier run one at a time, and the
//     availability check and the decrement happen under the same lock.
//   - No deadlocks: rows are always locked in tier order, whatever order the
//     request lists them in.
//   - Atomicity: every tier's decrement, the booking and the stored response
//     commit together or not at all. Every early return rolls back.
//
// A lock wait longer than lockTimeout returns booking.ErrServiceBusy.
// The request must already be normalized and validated.
func (s *Store) Book(ctx context.Context, req booking.Request, pay booking.PaymentSimulator) (booking.Result, error) {
	res, err := s.book(ctx, req, pay)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgLockNotAvailable {
		return booking.Result{}, booking.ErrServiceBusy
	}
	return res, err
}

func (s *Store) book(ctx context.Context, req booking.Request, pay booking.PaymentSimulator) (booking.Result, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return booking.Result{}, fmt.Errorf("begin booking tx: %w", err)
	}
	// Rolls back on every path that does not reach Commit (a no-op after Commit).
	// For 404/409/500/503 this also releases the idempotency key claim, so the
	// client may retry with the same key.
	defer tx.Rollback(context.Background()) //nolint:errcheck

	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+lockTimeout+`'`); err != nil {
		return booking.Result{}, fmt.Errorf("set lock timeout: %w", err)
	}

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

	// Step 2: lock the inventory rows, in tier order. Concurrent bookings for
	// any of these tiers wait here until we commit or roll back, then read the
	// updated quantities.
	lines := req.Lines()
	tiers := make([]string, len(lines))
	for i, l := range lines {
		tiers[i] = l.Tier
	}
	locked, started, err := lockInventory(ctx, tx, req.EventID, tiers)
	if err != nil {
		return booking.Result{}, err
	}
	if len(locked) != len(lines) {
		return booking.Result{}, booking.ErrEventNotFound
	}
	if started {
		return booking.Result{}, booking.ErrEventClosed
	}

	// Step 3: re-check availability while holding the locks. All-or-nothing
	// across tiers: report every short one and book none.
	var short []booking.Shortage
	for _, l := range lines {
		if row := locked[l.Tier]; row.available < l.Quantity {
			short = append(short, booking.Shortage{Tier: l.Tier, Available: row.available})
		}
	}
	if short != nil {
		return booking.Result{}, booking.InsufficientInventory(short...)
	}

	// Step 4: prices come from the database, never from the client.
	b := booking.Booking{EventID: req.EventID, Status: booking.StatusConfirmed}
	for _, l := range lines {
		price := locked[l.Tier].priceCents
		item := booking.BookingItem{
			Tier: l.Tier, Quantity: l.Quantity, UnitPriceCents: price, LineTotalCents: price * l.Quantity,
		}
		b.Items = append(b.Items, item)
		b.TotalPriceCents += item.LineTotalCents
	}
	if req.Legacy() {
		b.Tier, b.Quantity, b.UnitPriceCents = b.Items[0].Tier, b.Items[0].Quantity, b.Items[0].UnitPriceCents
	}
	if err := pay.Charge(ctx, b.TotalPriceCents, req.SimulatePaymentFailure); err != nil {
		if !errors.Is(err, booking.ErrPaymentDeclined) {
			return booking.Result{}, fmt.Errorf("charge payment: %w", err)
		}
		b.Status = booking.StatusPaymentFailed
	}

	// Step 5: only a successful payment consumes inventory. The CHECK
	// constraint on available_quantity is a second line of defence.
	if b.Status == booking.StatusConfirmed {
		for _, item := range b.Items {
			if _, err := tx.Exec(ctx, `
				UPDATE ticket_inventory
				SET available_quantity = available_quantity - $3
				WHERE event_id = $1 AND tier = $2`,
				req.EventID, item.Tier, item.Quantity); err != nil {
				return booking.Result{}, fmt.Errorf("decrement inventory: %w", err)
			}
		}
	}

	// Step 6: record the booking and its lines, for declined payments too.
	if err := tx.QueryRow(ctx, `
		INSERT INTO bookings (id, event_id, total_price_cents, status, mock_user_id, customer_email)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, NULLIF($5, ''))
		RETURNING id::text, created_at`,
		b.EventID, b.TotalPriceCents, b.Status, req.MockUserID, req.Email,
	).Scan(&b.ID, &b.CreatedAt); err != nil {
		return booking.Result{}, fmt.Errorf("insert booking: %w", err)
	}
	for _, item := range b.Items {
		if _, err := tx.Exec(ctx, `
			INSERT INTO booking_items (booking_id, event_id, tier, quantity, unit_price_cents)
			VALUES ($1, $2, $3, $4, $5)`,
			b.ID, b.EventID, item.Tier, item.Quantity, item.UnitPriceCents); err != nil {
			return booking.Result{}, fmt.Errorf("insert booking item: %w", err)
		}
	}

	httpStatus := http.StatusCreated
	var body any = confirmedBody{Booking: b}
	if b.Status == booking.StatusPaymentFailed {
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

	// Step 7: store the response for replays. We return the body as PostgreSQL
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

	// Step 8: commit before responding. If the commit fails, the caller gets an
	// error (500), never a success-shaped body.
	if err := tx.Commit(ctx); err != nil {
		return booking.Result{}, fmt.Errorf("commit booking: %w", err)
	}
	return booking.Result{Status: httpStatus, Body: stored}, nil
}

type lockedRow struct {
	priceCents int
	available  int
}

// lockInventory locks the event's rows for the given tiers and reports whether
// the event has already started. Tiers that do not exist are absent from the map.
func lockInventory(ctx context.Context, tx pgx.Tx, eventID string, tiers []string) (map[string]lockedRow, bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT i.tier, i.price_cents, i.available_quantity, e.starts_at <= now()
		FROM ticket_inventory i
		JOIN events e ON e.id = i.event_id
		WHERE i.event_id = $1 AND i.tier = ANY($2)
		ORDER BY i.tier
		FOR UPDATE OF i`,
		eventID, tiers)
	if err != nil {
		return nil, false, fmt.Errorf("lock inventory: %w", err)
	}
	defer rows.Close()

	locked := map[string]lockedRow{}
	started := false
	for rows.Next() {
		var tier string
		var row lockedRow
		if err := rows.Scan(&tier, &row.priceCents, &row.available, &started); err != nil {
			return nil, false, fmt.Errorf("scan inventory: %w", err)
		}
		locked[tier] = row
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("lock inventory: %w", err)
	}
	return locked, started, nil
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
