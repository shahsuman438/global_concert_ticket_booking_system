package booking

import (
	"context"
	"errors"
	"fmt"
	"strings"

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
		SELECT i.tier, i.display_name, i.price_cents, i.available_quantity, e.starts_at <= now()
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
		if err := rows.Scan(&code, &stock.DisplayName, &stock.PriceCents, &stock.Available, &inv.Started); err != nil {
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

// ─── Administration ──────────────────────────────────────────────────────────

type adminRepository struct {
	pool *pgxpool.Pool
}

// NewAdminRepository reads bookings for the admin from PostgreSQL.
func NewAdminRepository(pool *pgxpool.Pool) AdminRepository {
	return &adminRepository{pool: pool}
}

// likeEscaper makes LIKE treat its wildcards literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

const adminBookingSelect = `
	SELECT b.id::text, b.event_id::text, e.name, e.venue, e.starts_at, e.time_zone,
	       b.customer_email, b.total_price_cents, b.status, b.created_at
	FROM bookings b
	JOIN events e ON e.id = b.event_id`

// searchSQL builds the page query from only the filters in use. Newest first
// uses bookings_created_idx, or bookings_event_created_idx for one event; an ID
// prefix is a range on the primary key and an email part uses the trigram
// index.
func searchSQL(f SearchFilter) (string, []any) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	where := []string{"true"}
	if f.EventID != "" {
		where = append(where, "b.event_id = "+arg(f.EventID)+"::uuid")
	}
	if f.Status != "" {
		where = append(where, "b.status = "+arg(f.Status))
	}
	if m := f.Match; m != nil {
		var alts []string
		if m.ID != "" {
			alts = append(alts, "b.id = "+arg(m.ID)+"::uuid")
		}
		if m.IDFrom != "" {
			alts = append(alts, "b.id BETWEEN "+arg(m.IDFrom)+"::uuid AND "+arg(m.IDTo)+"::uuid")
		}
		if m.Email != "" {
			alts = append(alts, "lower(b.customer_email) LIKE "+arg("%"+likeEscaper.Replace(m.Email)+"%")+` ESCAPE '\'`)
		}
		where = append(where, "("+strings.Join(alts, " OR ")+")")
	}
	if f.After != nil {
		where = append(where, "(b.created_at, b.id) < ("+arg(f.After.CreatedAt)+", "+arg(f.After.ID)+"::uuid)")
	}
	return adminBookingSelect + `
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY b.created_at DESC, b.id DESC
		LIMIT ` + arg(f.Limit+1), args
}

func (r *adminRepository) SearchBookings(ctx context.Context, f SearchFilter) ([]AdminBooking, error) {
	sql, args := searchSQL(f)
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("search bookings: %w", err)
	}
	bookings, err := scanAdminBookings(rows)
	if err != nil {
		return nil, err
	}
	return bookings, r.addItems(ctx, bookings)
}

func (r *adminRepository) AdminBooking(ctx context.Context, id string) (AdminBooking, error) {
	rows, err := r.pool.Query(ctx, adminBookingSelect+` WHERE b.id = $1`, id)
	if err != nil {
		return AdminBooking{}, fmt.Errorf("load booking: %w", err)
	}
	bookings, err := scanAdminBookings(rows)
	if err != nil {
		return AdminBooking{}, err
	}
	if len(bookings) == 0 {
		return AdminBooking{}, ErrBookingNotFound
	}
	if err := r.addItems(ctx, bookings); err != nil {
		return AdminBooking{}, err
	}
	return bookings[0], nil
}

func scanAdminBookings(rows pgx.Rows) ([]AdminBooking, error) {
	defer rows.Close()
	bookings := []AdminBooking{}
	for rows.Next() {
		var b AdminBooking
		if err := rows.Scan(&b.ID, &b.EventID, &b.EventName, &b.Venue, &b.StartsAt, &b.TimeZone,
			&b.Email, &b.TotalPriceCents, &b.Status, &b.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan booking: %w", err)
		}
		b.Items = []AdminItem{}
		bookings = append(bookings, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read bookings: %w", err)
	}
	return bookings, nil
}

// addItems loads the items of all the bookings in one query.
func (r *adminRepository) addItems(ctx context.Context, bookings []AdminBooking) error {
	if len(bookings) == 0 {
		return nil
	}
	index := make(map[string]int, len(bookings))
	ids := make([]string, len(bookings))
	for i, b := range bookings {
		index[b.ID] = i
		ids[i] = b.ID
	}
	rows, err := r.pool.Query(ctx, `
		SELECT bi.booking_id::text, bi.tier, inv.display_name, bi.quantity, bi.unit_price_cents
		FROM booking_items bi
		JOIN ticket_inventory inv ON inv.event_id = bi.event_id AND inv.tier = bi.tier
		WHERE bi.booking_id = ANY($1::uuid[])`, ids)
	if err != nil {
		return fmt.Errorf("load booking items: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var it AdminItem
		if err := rows.Scan(&id, &it.Tier, &it.DisplayName, &it.Quantity, &it.UnitPriceCents); err != nil {
			return fmt.Errorf("scan booking item: %w", err)
		}
		it.LineTotalCents = it.Quantity * it.UnitPriceCents
		b := &bookings[index[id]]
		b.Items = append(b.Items, it)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read booking items: %w", err)
	}
	return nil
}
