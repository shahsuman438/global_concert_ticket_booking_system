# CLAUDE.md

Concert ticket booking system: React + TypeScript frontend (`app/`), Go API (`server/`), PostgreSQL.

The spec of record is `.claude/specs/01_ticket_booking.md`; the implementation plan is `.claude/plan/01ticket_booking_plan.md`. `README.md` covers setup, the API and design trade-offs.

## Commands

```sh
# Whole stack: app :3000, API :8080, Postgres :5432
docker compose up --build

# Backend (from server/)
go run ./cmd/api
go vet ./...
go test ./...
go test ./internal/store -run TestConcurrentSameKeyBooksOnce -v   # one test

# Frontend (from app/)
npm run dev          # :5173, proxies /api to :8080
npm test             # Vitest
npx vitest run src/api/client.test.ts                             # one file
npm run lint
npm run build        # type-check + production build
```

- `go run` does not reload. Restart the server after Go changes, or an old build keeps answering on :8080.
- The tests in `server/internal/store/*_integration_test.go` are **skipped unless `TEST_DATABASE_URL` is set**, so a passing `go test ./...` without it does not cover booking or concurrency. Run them after any change to `store/` or the migrations.
- Those tests write to whatever database the variable points at. They create and delete their own events; new tests should use `newFixture` rather than the seeded event.
- `go test -race` needs a C compiler.

## Layout

| Path | Contents |
|------|----------|
| `server/cmd/api` | Entrypoint and dependency wiring |
| `server/internal/booking` | Domain: tiers, validation, request hash, payment simulator, errors. No HTTP or SQL |
| `server/internal/store` | PostgreSQL access, including the booking transaction (`bookings.go`) |
| `server/internal/httpapi` | Routes, handlers, middleware. Depends on small interfaces, faked in tests |
| `server/internal/database` | pgx pool and embedded SQL migrations |
| `app/src/api` | Typed API client |
| `app/src/hooks` | State, including idempotency keys (`useBooking.ts`) |
| `app/src/components` | UI |

## Invariants

Do not break these; the system is built around them.

- PostgreSQL is the only authority for inventory. No in-memory locks or cached counts in the booking path.
- A booking is one transaction: claim the idempotency key, lock the inventory row (`SELECT … FOR UPDATE`), check availability, simulate payment, write, commit. Respond only after the commit.
- No network calls while the row lock is held.
- Bookings are all-or-nothing. A declined payment records a `payment_failed` booking and consumes no tickets.
- A replayed request returns the stored status and body byte for byte, plus `Idempotent-Replayed: true`. The first response is also written from the stored bytes.
- Only `201` and `402` are stored against a key. Other outcomes roll back the key claim so it can be reused.
- Totals come from `ticket_inventory.price_cents`, never from the client. Money is integer cents.
- The frontend reuses an idempotency key only to retry the same request after a network error, timeout or `5xx`.
- `createBooking` in `app/src/api/client.ts` never throws; it returns a `BookingOutcome`.

## Conventions

- API errors are `{"error":{"code","message"}}`. Domain errors are `*booking.Error` (status, code, message), defined in `server/internal/booking/errors.go`; anything else becomes `500 INTERNAL_ERROR`.
- Schema changes go in a new numbered file in `server/internal/database/migrations/`. Applied files are recorded by name and never re-run, so editing an old one has no effect on existing databases.
- The server uses the standard library `net/http` router and `slog`; the frontend uses no UI library. Ask before adding dependencies.
- Changing tiers touches `booking/tiers.go`, the `CHECK` constraint and seed (via a new migration), and `TierCode` in `app/src/api/types.ts`.

## Configuration

The server reads environment variables, falling back to `server/.env` (see `server/.env.example`). Docker Compose reads the root `.env` (see `.env.example`). Never print or commit `.env` contents.
