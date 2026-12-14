package booking

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

type service struct {
	repo     Repository
	payments PaymentSimulator
}

// NewService returns the booking service.
func NewService(repo Repository, payments PaymentSimulator) Service {
	return &service{repo: repo, payments: payments}
}

// Book runs one booking attempt in a single transaction.
//
// Correctness guarantees:
//   - Idempotency: the (user, idempotency key) pair is claimed first. A retry
//     with the same key gets the stored response back; nothing else is written.
//   - No overselling: the inventory rows are locked, so bookings for an
//     event/tier run one at a time, and the availability check and the
//     decrement happen under the same lock.
//   - No deadlocks: rows are always locked in tier order, whatever order the
//     request lists them in.
//   - Atomicity: every tier's decrement, the booking and the stored response
//     commit together or not at all. Every error rolls back, which also
//     releases the key claim so the client may retry with the same key.
//
// A result is returned only after the commit.
func (s *service) Book(ctx context.Context, req Request, encode Encoder) (Result, error) {
	var res Result
	err := s.repo.InTx(ctx, func(tx Tx) (err error) {
		res, err = s.book(ctx, tx, req, encode)
		return err
	})
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// book is the work done inside the transaction, one step per call.
func (s *service) book(ctx context.Context, tx Tx, req Request, encode Encoder) (Result, error) {
	hash := req.Hash()

	// Step 1: claim the idempotency key.
	claimed, err := tx.ClaimKey(ctx, req.MockUserID, req.IdempotencyKey, hash)
	if err != nil {
		return Result{}, err
	}
	if !claimed {
		return replay(ctx, tx, req, hash)
	}

	// Step 2: lock the inventory rows. From here until commit or rollback, no
	// other booking can read-then-change these tiers; concurrent requests queue
	// on the row locks (see repository.LockInventory for the race this closes).
	inv, err := lockInventory(ctx, tx, req.EventID, req.Lines())
	if err != nil {
		return Result{}, err
	}

	// Step 3: check availability while holding the locks. The quantities in inv
	// cannot change before we decrement them, so check-then-act is safe here.
	if err := checkAvailability(req.Lines(), inv); err != nil {
		return Result{}, err
	}

	// Step 4: price the booking and take payment. The payment is simulated in
	// process: a network call here would hold the row locks for its duration
	// and make every other booking for these tiers wait.
	booking := price(req, inv)
	booking.Status, err = s.charge(ctx, booking.TotalPriceCents, req.SimulatePaymentFailure)
	if err != nil {
		return Result{}, err
	}

	// Step 5: write the booking.
	if err := record(ctx, tx, req, &booking); err != nil {
		return Result{}, err
	}

	// Step 6: store the response for replays.
	return saveResponse(ctx, tx, req, booking, encode)
}

// lockInventory locks the rows of the requested tiers and checks that the event
// can be booked. Concurrent bookings for any of these tiers wait until this
// transaction ends, then read the updated quantities.
func lockInventory(ctx context.Context, tx Tx, eventID string, lines []Item) (Inventory, error) {
	tiers := make([]string, len(lines))
	for i, line := range lines {
		tiers[i] = line.Tier
	}

	inv, err := tx.LockInventory(ctx, eventID, tiers)
	if err != nil {
		return Inventory{}, err
	}
	if len(inv.Tiers) != len(lines) {
		return Inventory{}, ErrEventNotFound
	}
	if inv.Started {
		return Inventory{}, ErrEventClosed
	}
	return inv, nil
}

// checkAvailability is all-or-nothing across tiers: it reports every tier that
// is short, and then nothing is booked.
func checkAvailability(lines []Item, inv Inventory) error {
	var short []Shortage
	for _, line := range lines {
		stock := inv.Tiers[line.Tier]
		if stock.Available < line.Quantity {
			short = append(short, Shortage{Tier: line.Tier, Available: stock.Available, DisplayName: stock.DisplayName})
		}
	}
	if len(short) > 0 {
		return InsufficientInventory(short...)
	}
	return nil
}

// price builds the booking. Prices come from the database, never the client.
func price(req Request, inv Inventory) Booking {
	booking := Booking{EventID: req.EventID}
	for _, line := range req.Lines() {
		unitPrice := inv.Tiers[line.Tier].PriceCents
		item := BookingItem{
			Tier:           line.Tier,
			Quantity:       line.Quantity,
			UnitPriceCents: unitPrice,
			LineTotalCents: unitPrice * line.Quantity,
		}
		booking.Items = append(booking.Items, item)
		booking.TotalPriceCents += item.LineTotalCents
	}

	// The previous release reads its single tier from the top level.
	if req.Legacy() {
		first := booking.Items[0]
		booking.Tier = first.Tier
		booking.Quantity = first.Quantity
		booking.UnitPriceCents = first.UnitPriceCents
	}
	return booking
}

// charge takes payment and returns the status of the booking. A declined
// payment is not an error: it is recorded as a failed booking.
func (s *service) charge(ctx context.Context, amountCents int, simulateFailure bool) (string, error) {
	err := s.payments.Charge(ctx, amountCents, simulateFailure)
	if errors.Is(err, ErrPaymentDeclined) {
		return StatusPaymentFailed, nil
	}
	if err != nil {
		return "", fmt.Errorf("charge payment: %w", err)
	}
	return StatusConfirmed, nil
}

// record writes the booking and its lines, for declined payments too. Only a
// confirmed booking consumes inventory and gets a confirmation email.
func record(ctx context.Context, tx Tx, req Request, booking *Booking) error {
	confirmed := booking.Status == StatusConfirmed

	if confirmed {
		for _, item := range booking.Items {
			if err := tx.DecrementInventory(ctx, req.EventID, item.Tier, item.Quantity); err != nil {
				return err
			}
		}
	}

	if err := tx.InsertBooking(ctx, booking, req.MockUserID, req.Email); err != nil {
		return err
	}

	// The email is queued in this transaction, so a committed booking cannot
	// lose it, and it is sent after the commit.
	if confirmed && req.Email != "" {
		return tx.EnqueueConfirmation(ctx, booking.ID)
	}
	return nil
}

// saveResponse stores the response against the idempotency key. The stored
// bytes are returned, so the first response and every replay are byte-for-byte
// identical.
func saveResponse(ctx context.Context, tx Tx, req Request, booking Booking, encode Encoder) (Result, error) {
	status, body, err := encode(booking)
	if err != nil {
		return Result{}, fmt.Errorf("marshal response: %w", err)
	}
	stored, err := tx.SaveResponse(ctx, req.MockUserID, req.IdempotencyKey, booking.ID, status, body)
	if err != nil {
		return Result{}, err
	}
	return Result{Status: status, Body: stored}, nil
}

// replay handles a key that is already claimed by a committed transaction.
func replay(ctx context.Context, tx Tx, req Request, hash string) (Result, error) {
	rec, err := tx.StoredResponse(ctx, req.MockUserID, req.IdempotencyKey)
	if err != nil {
		return Result{}, err
	}
	if rec.RequestHash != hash {
		return Result{}, ErrIdempotencyKeyReused
	}
	// Records are only committed with a response, so this is unexpected.
	if rec.Status == 0 || rec.Body == nil {
		return Result{}, errors.New("idempotency record has no stored response")
	}
	return Result{Status: rec.Status, Body: rec.Body, Replayed: true}, nil
}

type adminService struct {
	repo AdminRepository
}

// NewAdminService returns the service of the admin booking pages.
func NewAdminService(repo AdminRepository) AdminService {
	return &adminService{repo: repo}
}

func (s *adminService) Search(ctx context.Context, f SearchFilter) (SearchPage, error) {
	bookings, err := s.repo.SearchBookings(ctx, f)
	if err != nil {
		return SearchPage{}, err
	}
	page := SearchPage{Bookings: bookings, More: len(bookings) > f.Limit}
	if page.More {
		page.Bookings = bookings[:f.Limit]
	}
	for i := range page.Bookings {
		completeAdminBooking(&page.Bookings[i])
	}
	return page, nil
}

func (s *adminService) Get(ctx context.Context, id string) (AdminBooking, error) {
	b, err := s.repo.AdminBooking(ctx, id)
	if err != nil {
		return AdminBooking{}, err
	}
	completeAdminBooking(&b)
	return b, nil
}

// completeAdminBooking puts the items in the order of Lines, which is the order
// printed tickets are numbered in, so a reprint is identical.
func completeAdminBooking(b *AdminBooking) {
	slices.SortFunc(b.Items, func(x, y AdminItem) int { return CompareTiers(x.Tier, y.Tier) })
	b.TicketCount = TicketCount(b.Items)
}
