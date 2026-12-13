package booking

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"concert-booking/server/internal/tasks"
)

// lockTimeout bounds every lock wait in the booking transaction.
const lockTimeout = "3s"

// pgLockNotAvailable is the SQLSTATE for a lock_timeout expiry.
const pgLockNotAvailable = "55P03"

type repository struct {
	pool *pgxpool.Pool
}

// NewRepository stores bookings in PostgreSQL.
func NewRepository(pool *pgxpool.Pool) Repository {
	return &repository{pool: pool}
}

func (r *repository) InTx(ctx context.Context, fn func(Tx) error) error {
	err := r.inTx(ctx, fn)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == pgLockNotAvailable {
		return ErrServiceBusy
	}
	return err
}

func (r *repository) inTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin booking tx: %w", err)
	}
	// Rolls back on every path that does not reach Commit (a no-op after Commit),
	// even if ctx has been cancelled.
	defer tx.Rollback(context.Background()) //nolint:errcheck

	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '`+lockTimeout+`'`); err != nil {
		return fmt.Errorf("set lock timeout: %w", err)
	}
	if err := fn(&transaction{tx: tx}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit booking: %w", err)
	}
	return nil
}

type transaction struct {
	tx pgx.Tx
}

// ClaimKey inserts on the (mock_user_id, idempotency_key) primary key. If
// another transaction is inserting the same key, this blocks until it commits
// (we then see its row) or rolls back (we then insert). So there is never an
// "in progress" record visible to us.
func (t *transaction) ClaimKey(ctx context.Context, userID, key, requestHash string) (bool, error) {
	tag, err := t.tx.Exec(ctx, `
		INSERT INTO idempotency_records (mock_user_id, idempotency_key, request_hash)
		VALUES ($1, $2, $3)
		ON CONFLICT (mock_user_id, idempotency_key) DO NOTHING`,
		userID, key, requestHash)
	if err != nil {
		return false, fmt.Errorf("claim idempotency key: %w", err)
	}
	return tag.RowsAffected() > 0, nil
}

func (t *transaction) StoredResponse(ctx context.Context, userID, key string) (StoredResponse, error) {
	var rec StoredResponse
	var status *int
	if err := t.tx.QueryRow(ctx, `
		SELECT request_hash, response_status, response_body
		FROM idempotency_records
		WHERE mock_user_id = $1 AND idempotency_key = $2`,
		userID, key,
	).Scan(&rec.RequestHash, &status, &rec.Body); err != nil {
		return StoredResponse{}, fmt.Errorf("load idempotency record: %w", err)
	}
	if status != nil {
		rec.Status = *status
	}
	return rec, nil
}

// LockInventory is where double-booking is prevented. It reads the requested
// tiers' rows and takes a row lock on each (FOR UPDATE) in one statement.
//
// The race it closes: two requests want the last VIP ticket. Without the lock,
// both read available_quantity = 1, both pass the check and both decrement, so
// two tickets are sold. With it:
//
//	A: SELECT … FOR UPDATE   -> locks the VIP row, reads 1
//	B: SELECT … FOR UPDATE   -> blocks: A holds the row
//	A: check 1 >= 1, decrement to 0, insert booking, COMMIT -> lock released
//	B: wakes up and, under READ COMMITTED, re-reads the committed row: 0
//	B: check 0 >= 1 fails -> 409 INSUFFICIENT_INVENTORY, ROLLBACK
//
// So the check and the decrement always see the same number, and it is the
// latest committed one. Notes on the query:
//   - FOR UPDATE OF i locks only inventory rows, not the shared events row, so
//     bookings for different tiers of one event do not wait for each other.
//   - ORDER BY i.tier takes the locks in the same order in every transaction,
//     so a VIP+GA booking and a GA+VIP booking cannot deadlock.
//   - A waiter gives up after lock_timeout (see inTx) with 503 SERVICE_BUSY,
//     having changed nothing.
//   - This works across any number of API instances, because the lock lives in
//     PostgreSQL, not in process memory.
func (t *transaction) LockInventory(ctx context.Context, eventID string, tiers []string) (Inventory, error) {
	rows, err := t.tx.Query(ctx, `
		SELECT i.tier, i.price_cents, i.available_quantity, e.starts_at <= now()
		FROM ticket_inventory i
		JOIN events e ON e.id = i.event_id
		WHERE i.event_id = $1 AND i.tier = ANY($2)
		ORDER BY i.tier
		FOR UPDATE OF i`,
		eventID, tiers)
	if err != nil {
		return Inventory{}, fmt.Errorf("lock inventory: %w", err)
	}
	defer rows.Close()

	inv := Inventory{Tiers: map[string]Stock{}}
	for rows.Next() {
		var code string
		var stock Stock
		if err := rows.Scan(&code, &stock.PriceCents, &stock.Available, &inv.Started); err != nil {
			return Inventory{}, fmt.Errorf("scan inventory: %w", err)
		}
		inv.Tiers[code] = stock
	}
	if err := rows.Err(); err != nil {
		return Inventory{}, fmt.Errorf("lock inventory: %w", err)
	}
	return inv, nil
}

// DecrementInventory runs only after LockInventory has locked this row and the
// availability check has passed, in the same transaction, so the quantity it
// subtracts from is the one that was checked. If that ordering were ever broken,
// the CHECK (available_quantity >= 0) constraint fails the statement and the
// whole booking rolls back: a second line of defence against overselling.
func (t *transaction) DecrementInventory(ctx context.Context, eventID, tier string, quantity int) error {
	if _, err := t.tx.Exec(ctx, `
		UPDATE ticket_inventory
		SET available_quantity = available_quantity - $3
		WHERE event_id = $1 AND tier = $2`,
		eventID, tier, quantity); err != nil {
		return fmt.Errorf("decrement inventory: %w", err)
	}
	return nil
}

func (t *transaction) InsertBooking(ctx context.Context, b *Booking, userID, email string) error {
	if err := t.tx.QueryRow(ctx, `
		INSERT INTO bookings (id, event_id, total_price_cents, status, mock_user_id, customer_email)
		VALUES (gen_random_uuid(), $1, $2, $3, $4, NULLIF($5, ''))
		RETURNING id::text, created_at`,
		b.EventID, b.TotalPriceCents, b.Status, userID, email,
	).Scan(&b.ID, &b.CreatedAt); err != nil {
		return fmt.Errorf("insert booking: %w", err)
	}
	for _, item := range b.Items {
		if _, err := t.tx.Exec(ctx, `
			INSERT INTO booking_items (booking_id, event_id, tier, quantity, unit_price_cents)
			VALUES ($1, $2, $3, $4, $5)`,
			b.ID, b.EventID, item.Tier, item.Quantity, item.UnitPriceCents); err != nil {
			return fmt.Errorf("insert booking item: %w", err)
		}
	}
	return nil
}

func (t *transaction) EnqueueConfirmation(ctx context.Context, bookingID string) error {
	return tasks.Enqueue(ctx, t.tx, tasks.BookingConfirmationEmail, tasks.BookingData{BookingID: bookingID})
}

func (t *transaction) SaveResponse(ctx context.Context, userID, key, bookingID string, status int, body []byte) ([]byte, error) {
	var stored []byte
	if err := t.tx.QueryRow(ctx, `
		UPDATE idempotency_records
		SET booking_id = $3, response_status = $4, response_body = $5
		WHERE mock_user_id = $1 AND idempotency_key = $2
		RETURNING response_body`,
		userID, key, bookingID, status, body,
	).Scan(&stored); err != nil {
		return nil, fmt.Errorf("store idempotent response: %w", err)
	}
	return stored, nil
}
