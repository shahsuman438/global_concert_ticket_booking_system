# 03 — Modular backend: implementation plan and task list

Spec: `.claude/specs/03_modular_architecture.md`. Decisions D1–D5 are taken as proposed.

## Context

The backend is a layered monolith. The storage layer builds responses and picks status codes (P1), booking rules are mixed with SQL (P2), and handlers use storage types (P3). The goal is domain modules (`event`, `booking`) with controller, service, repository and data files, plus generic handlers, **with no change in API behaviour**. No new dependencies, migrations or frontend changes.

## Existing code to reuse (move, don't rewrite)

| What | From | To |
|------|------|----|
| `Book`, `lockInventory`, `replay` | `store/bookings.go` | `booking/service.go` (rules), `booking/repository.go` (SQL) |
| `listEventsSQL`, `scanEvents`, `GetEvent` | `store/events.go` | `event/repository.go` |
| `summarize` | `store/events.go` | `event/service.go` |
| `parseEventFilter`, cursor functions, cache headers | `httpapi/events.go` | `event/controller.go` |
| `decodeJSON`, `createBooking` | `httpapi/bookings.go` | `booking/controller.go` |
| `writeJSON`, `writeError`, `writeDomainError` | `httpapi/respond.go`, `bookings.go` | `common/response.go` |
| `Normalize`, `Validate`, `Hash` | `booking/request.go` | `booking/validate.go`, unchanged |
| `TierInfo`, `Tiers`, `LookupTier`, `DisplayName` | `booking/tiers.go` | `tier/tier.go` |
| `newFixture` and helpers | `store/helpers_integration_test.go` | `internal/testdb` (test support only) |

## Design

**Errors (`common/errors.go`).** `Error{Kind, Code, Message, Details}`, matched by code in `errors.Is` as today. Kinds map in `common/response.go`: invalid 400, not found 404, conflict 409, unprocessable 422, busy 503 (with `Retry-After: 1`). `booking` and `event` each declare their own errors, keeping the two "event not found" messages.

**Booking.**

```go
// data.go
type Encoder func(Booking) (status int, body []byte, err error)
type Service interface { Book(ctx context.Context, req Request, enc Encoder) (Result, error) }
type Repository interface { InTx(ctx context.Context, fn func(Tx) error) error }
type Tx interface { // ClaimKey, StoredResponse, LockInventory, DecrementInventory, InsertBooking, SaveResponse }
```

- `NewService(repo, payments)`. The service keeps the current step order and returns on the first error, which rolls back.
- `InTx` sets `lock_timeout`, rolls back with `context.Background()`, commits only on `nil`, and maps SQLSTATE `55P03` to `ErrServiceBusy`, including from commit.
- `SaveResponse` returns the bytes PostgreSQL stored. The service returns a result only after `InTx` returns `nil`.
- The `201`/`402` choice and both body structs move to the encoder in `controller.go`.

**Event.** `Repository.ListEvents` returns up to `Limit+1` events (documented on the interface). The service trims the extra one, reports `more`, summarises and sets display names. The controller keeps the cursor.

**Generic handlers (`common/handler.go`).** One private `handle` with a route description; `Create`, `Get` and `GetBy` are thin wrappers.

```go
type Endpoint[In, Out any] struct {
    Decode  func(http.ResponseWriter, *http.Request) (In, error) // includes validation
    Call    func(context.Context, In) (Out, error)
    Respond func(http.ResponseWriter, Out)
    Timeout time.Duration // 0 = none
    Logger  *slog.Logger
    LogMessage, FailureMessage string
}
```

The list route's `Out` carries the filter along with the page, so `Respond` can build the cursor.

**Router.** Each controller has `Register(*http.ServeMux)`. `httpapi` keeps health, the 404 fallback and middleware. `cmd/api/main.go` builds repository → service → controller.

## Two traps to handle

1. **Contract tests must survive the rewiring.** The current handler tests fake interfaces that will disappear. The new contract tests therefore go through the real router and database, with all wiring in one helper file. Only that file may change later.
2. **Parallel test packages share one database.** Today one `TestMain` sweeps all leftover fixtures. After the split, one package's sweep could delete another's live fixtures. `testdb` must mark venue and user prefix per package and sweep only its own.

## Task list

Every task ends with `go vet ./...` and `go test ./...` passing with `TEST_DATABASE_URL` set.

### Phase 0 — Safety net (before any refactor)
- [x] T1. Save this plan as `.claude/plan/03_modular_architecture.md`.
- [x] T2. Start Postgres (`docker compose up -d db`), create `concert_test`, and record a passing baseline.
- [x] T3. Add `internal/testdb` (connect, migrate, fixtures, per-package sweep) and switch the existing store tests to it.
- [x] T4. Add `httpapi/contract_test.go` plus `contract_setup_test.go` (the wiring). Cover each route's status, headers and body (IDs and times normalised), each error code, both request forms, and `500` via a closed pool.
- [x] T5. Pin known request hashes, and replay a hand-inserted pre-refactor idempotency record byte for byte.

### Phase 1 — Shared packages
- [x] T6. Add `tier/`; point `booking` and `store` at it.
- [x] T7. Add `common/errors.go` and `response.go`; remove HTTP status from domain errors.

### Phase 2 — Event domain
- [x] T8. Add `event/data.go` and `repository.go`; move its integration tests.
- [x] T9. Add `event/service.go` with unit tests (next page, minimum price, availability levels).
- [x] T10. Add `event/controller.go` with tests; wire it; delete `store/events.go` and `httpapi/events.go`.

### Phase 3 — Booking domain
- [x] T11. Split `request.go` into `data.go` and `validate.go`.
- [x] T12. Add `repository.go` (`InTx`, `Tx`).
- [x] T13. Add `service.go` with fake-repository unit tests: confirmed, declined, short, closed, replay, key reuse, commit failure.
- [x] T14. Add `controller.go` with the encoder and tests; wire it; move the integration, concurrency and privacy tests, keeping every assertion; delete `store/`.
- [x] T15. Run the concurrency tests repeatedly (`-count=5`) and `cmd/loadtest` against a throwaway database.

### Phase 4 — Generic handlers
- [x] T16. Add `common/handler.go` with its own tests.
- [x] T17. Switch the three routes to `Create`, `Get`, `GetBy`.

### Phase 5 — Finish
- [x] T18. Add the import-rule test (§4.1): no `net/http` or `pgx` in `service.go`/`data.go`, no import between domains.
- [x] T19. Update `README.md` (layout, booking transaction link, test paths) and `CLAUDE.md` (layout, invariant paths, tier location, fixtures).
- [x] T20. Run the full verification and check off the spec's §9.

## Verification

From `server/`, with `TEST_DATABASE_URL` pointing at `concert_test`:

```sh
go vet ./...
go test -count=1 ./...          # add -race if a C compiler is available
docker compose up --build       # from the repo root
```

- Confirm the tests are not reported as skipped (`go test -v`).
- In the app on :3000: list, search, load more, open an event, book, force a declined payment.
- `go run ./cmd/loadtest` only against a throwaway database seeded with `scripts/seed_load.sql` (see README).
- Nothing is committed unless you ask.
