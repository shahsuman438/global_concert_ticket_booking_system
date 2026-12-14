# CLAUDE.md

Concert ticket booking system: React + TypeScript frontend (`app/`), Go API (`server/`), PostgreSQL.

The specs of record are `.claude/specs/01_ticket_booking.md` and `.claude/specs/02_feature.md`, which extends it (`03` covers the module structure, `04` the task queue, `05` the admin dashboard); the plans are in `.claude/plan/`. `README.md` covers setup, the API and design trade-offs.

## Commands

```sh
# Whole stack: app :3000, API :8080, Postgres :5432
docker compose up --build

# Backend (from server/)
go run ./cmd/api
go vet ./...
go test ./...
go generate ./cmd/api   # rebuild Swagger docs (server/docs) after changing handler comments or API types
go test ./tests/booking -run TestConcurrentSameKeyBooksOnce -v   # one test
go run ./cmd/loadtest -urls …   # books tickets: throwaway DB with scripts/seed_load.sql only (see README)

# Frontend (from app/)
npm run dev          # :5173, proxies /api to :8080
npm test             # Vitest
npx vitest run tests/api/client.test.ts                             # one file
npm run lint
npm run build        # type-check + production build
```

- `go run` does not reload. Restart the server after Go changes, or an old build keeps answering on :8080.
- Tests live in `server/tests/` and `app/tests/`, not next to the code. Go tests there use only exported names.
- The `*_integration_test.go` tests and `tests/httpapi/contract_test.go` are **skipped unless `TEST_DATABASE_URL` is set**, so a passing `go test ./...` without it does not cover booking or concurrency. Run them after any change to `booking/`, `event/` or the migrations.
- Those tests write to whatever database the variable points at. They create and delete their own events; new tests should use `testdb.NewFixture` rather than the seeded event. Each test package passes its own scope to `testdb.Main`.
- `tests/httpapi/testdata/contract.golden` records every route's responses. Regenerate it (`-update`) only for an intended API change.
- `go test -race` needs a C compiler.

## Layout

| Path | Contents |
|------|----------|
| `server/cmd/api` | Entrypoint and dependency wiring |
| `server/docs` | Generated Swagger description, served at `/swagger/`; do not edit by hand |
| `server/internal/booking` | Bookings: `controller.go`, `service.go` (the transaction's steps), `repository.go` (its SQL), `data.go` (models and interfaces) |
| `server/internal/event` | Event catalog and its administration (create, sales figures), with the same four files plus `validate.go` |
| `server/internal/common` | Domain errors, response writers, route registration, generic `Create`/`Get`/`GetBy` handlers |
| `server/internal/tier` | Ticket tiers |
| `server/internal/tasks` | PostgreSQL task queue and the worker (`startProcessingTask`) |
| `server/internal/notification` | Confirmation email handler and simulated sender |
| `server/internal/httpapi` | Router, health check and middleware, including the admin login key check on `/api/admin/` |
| `server/internal/database` | pgx pool and embedded SQL migrations |
| `server/tests`, `app/tests` | All tests. Database fixtures are in `server/tests/testdb` |
| `app/src/api` | Typed API client |
| `server/cmd/loadtest`, `server/scripts` | Load and oversell checks, and their data |
| `app/src/router`, `app/src/pages` | History API router; home, booking and not-found pages |
| `app/src/hooks` | State, including idempotency keys (`useBooking.ts`) and the lazy list (`useEventList.ts`) |
| `app/src/components` | UI |
| `app/src/admin` | Admin dashboard, a lazy chunk: login key client, pages, ticket printing (`print.css`) |

`booking` and `event` never import each other, and `service.go` and `data.go` import neither `net/http` nor `pgx` (checked by `tests/architecture`).

## Invariants

Do not break these; the system is built around them.

- PostgreSQL is the only authority for inventory. No in-memory locks or cached counts in the booking path.
- A booking is one transaction: claim the idempotency key, lock every requested inventory row in one query (`ORDER BY tier … FOR UPDATE`, 3 s `lock_timeout`), check availability, simulate payment, write, commit. Respond only after the commit.
- No network calls while row locks are held.
- A task is enqueued in the transaction of the change that causes it (`tasks.Enqueue`), and runs after the commit. Handlers may run more than once. Task metadata and errors hold no personal data.
- A booking's lines are in `booking_items`. `bookings.tier`, `quantity` and `unit_price_cents` are unused, nullable leftovers of the first release.
- Bookings are all-or-nothing. A declined payment records a `payment_failed` booking and consumes no tickets.
- A replayed request returns the stored status and body byte for byte, plus `Idempotent-Replayed: true`. The first response is also written from the stored bytes.
- Only `201` and `402` are stored against a key. Other outcomes roll back the key claim so it can be reused.
- The request hash ignores item order, and a one-item request without email hashes as in the first release, so retries in flight during a deploy still replay.
- The email is personal data: never in logs, URLs, error messages or customer responses. Only admin responses (behind `ADMIN_LOGIN_KEY`, `no-store`) carry it; admin search sends it in a `POST` body.
- Admin routes are registered as `AdminControllers` and reached only through `requireAdmin`. With `ADMIN_LOGIN_KEY` unset or shorter than 12 characters they answer `404`, and startup logs why. Never log the `Authorization` header.
- Totals come from `ticket_inventory.price_cents`, never from the client. Money is integer cents.
- The frontend reuses an idempotency key only to retry the same request after a network error, timeout or `5xx`.
- `createBooking` in `app/src/api/client.ts` never throws; it returns a `BookingOutcome`.

## Conventions

- Until the first release's clients are gone, the API also accepts `tier`/`quantity`, treats `email` as optional and sends `tiers` in list items (spec 02 §4).
- API errors are `{"error":{"code","message"}}`. Domain errors are `*common.Error` (kind, code, message); each domain declares its own and `common/response.go` maps the kind to a status. Anything else becomes `500 INTERNAL_ERROR`.
- Schema changes go in a new numbered file in `server/internal/database/migrations/`. Applied files are recorded by name and never re-run, so editing an old one has no effect on existing databases.
- The server uses the standard library `net/http` router and `slog`; the frontend uses no UI library. Ask before adding dependencies.
- Ticket categories are data: `ticket_inventory.tier` is a code (`^[A-Z0-9_]{1,32}$`) with a `display_name`, created per event by the admin. `tier/tier.go` only holds the three original tiers, for seeds and for `CompareTiers`, which keeps their order first in `Request.Lines` so existing request hashes still match. Read names from `display_name`, not `tier.DisplayName`.

## Configuration

The server reads environment variables, falling back to `server/.env` (see `server/.env.example`). Docker Compose reads the root `.env` (see `.env.example`). Never print or commit `.env` contents.
