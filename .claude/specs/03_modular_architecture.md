# 03 — Modular, layered backend architecture

A refactor of `server/`. [01_ticket_booking.md](01_ticket_booking.md) and [02_feature.md](02_feature.md) still apply in full: this spec changes how the code is organised, not what the API does.

## 1. Objective

Organise the backend into domain modules that separate request handling, business logic and data definitions, to improve maintainability, testability and reuse.

## 2. Current state

The backend is a layered monolith: `httpapi` (HTTP), `store` (SQL and the booking transaction) and `booking` (rules and errors). The weak points this spec addresses:

| # | Problem | Where |
|---|---------|-------|
| P1 | The storage layer chooses `201` or `402` and builds response JSON; domain errors carry HTTP status codes | `store/bookings.go`, `booking/errors.go` |
| P2 | Availability checks, totals and payment handling are mixed with SQL in one long function, so they cannot be tested without a database | `store/bookings.go` |
| P3 | Handlers use `store.Event` and `store.EventFilter` directly, and those types define the JSON shape | `httpapi`, `store/events.go` |

## 3. Scope

In scope: the Go packages under `server/internal/`, their tests, and the layout descriptions in `README.md` and `CLAUDE.md`.

Out of scope: API changes, schema migrations, the frontend, `cmd/loadtest`, new dependencies, and new features.

### 3.1 Decisions to confirm

The spec is written using the proposed answer to each.

| # | Question | Proposed answer |
|---|----------|-----------------|
| D1 | What are the domains? | `event` (catalog, read only) and `booking`. Payment has no API of its own, so it stays inside `booking`. |
| D2 | Where does SQL go? The suggested structure has no file for it. | A `repository.go` in each domain, behind an interface in `data.go`. Without it, services cannot be tested without a database. |
| D3 | Where do ticket tiers go? Both domains use them. | A small `internal/tier` package with no internal imports. |
| D4 | Is `/healthz` a domain? | No. It stays with the router. |
| D5 | Build generic handlers although each has only one caller today? | Yes, as requested. They must stay small; a route's special needs are passed in as functions, not added as flags. |

## 4. Target structure

```
server/internal/
├── common/
│   ├── handler.go      generic Create, Get and GetBy handlers
│   ├── errors.go       domain error type with no HTTP knowledge
│   └── response.go     JSON and error writers, error-to-status mapping
├── tier/
│   └── tier.go         tier codes, display names, lookup
├── booking/
│   ├── controller.go   request parsing and response formatting
│   ├── service.go      booking rules and orchestration
│   ├── repository.go   SQL and the transaction
│   ├── data.go         interfaces and data models
│   ├── validate.go     normalise, validate, request hash
│   └── payment.go      payment simulator
├── event/
│   ├── controller.go   query parameters, cursor, cache headers
│   ├── service.go      paging and availability summary
│   ├── repository.go   catalog queries
│   └── data.go         interfaces and data models
├── httpapi/            router and middleware only
├── config/             unchanged
└── database/           unchanged
```

`store/` is removed once both domains have their repositories.

### 4.1 Dependency rules

- `booking` and `event` never import each other.
- Domains may import `common` and `tier`. `common` and `tier` import no other internal package.
- `httpapi` imports the domains to register their routes. `cmd/api` builds repository → service → controller.
- A controller depends on its domain's service interface; a service depends on the repository and payment interfaces. All are declared in `data.go`.
- `service.go` and `data.go` import neither `net/http` nor `pgx`. A test checks these imports, because files in one Go package cannot enforce it themselves.

The two domains share tables: `booking` reads `events.starts_at` and `ticket_inventory`, and writes `ticket_inventory.available_quantity`. This is deliberate, because the booking must check and change inventory in one transaction. `event` only reads.

## 5. Requirements

### R1 — Controllers

A controller parses input, calls validation, calls its service and formats the response. It contains no SQL, availability checks, price arithmetic, payment handling or summary rules. Validation rules live in the domain's `validate.go`; the controller only calls them.

### R2 — Services

| Service | Business logic it owns |
|---------|------------------------|
| `booking` | Request hash and replay decision, key reuse, event closed, availability, totals, payment, what is written |
| `event` | Deciding whether a next page exists, minimum price, `available` / `few_left` / `sold_out` |

The booking service drives the transaction through a repository interface, so the steps stay visible in one place:

```go
type Repository interface {
    // InTx runs fn in one transaction. It commits if fn returns nil and rolls back otherwise.
    InTx(ctx context.Context, fn func(Tx) error) error
}
```

`Tx` offers only the operations a booking needs: claim the key, load the stored response, lock inventory, decrement inventory, insert the booking and its items, and save the response. The repository sets `lock_timeout` and turns its expiry into the "service busy" error.

### R3 — Response building (fixes P1)

The response body must be stored inside the booking transaction, but building it is the controller's job. The controller therefore gives the service an encoder:

```go
// Encoder turns a finished booking into the status and body to store and send.
type Encoder func(Booking) (status int, body []byte, err error)
```

The service calls it before saving the response, and returns the bytes the database gives back. A replay returns the stored status and body without calling it.

Domain errors carry a kind (such as not found or conflict), code, message and details. `common/response.go` maps the kind to the status, and adds `Retry-After: 1` to `503`.

### R4 — Generic handlers

`common/handler.go` provides:

| Handler | Used by | Route |
|---------|---------|-------|
| `Create` | booking | `POST /api/bookings` |
| `Get` (list) | event | `GET /api/events` |
| `GetBy` | event | `GET /api/events/{id}` |

Each handles decoding, validation, the service call, error handling and response formatting. A route supplies:

| Supplied by the route | Needed because |
|-----------------------|----------------|
| Decode function | Body, header, query string and path input differ |
| Service call | Each service method differs |
| Response writer | Booking writes stored bytes and `Idempotent-Replayed`; reads write JSON with their own `Cache-Control` |
| Timeout | Reads are limited to 2 s; booking has no handler timeout |
| Log and `500` message | They differ per route and must not change |

`Create` must not impose a status or re-encode a booking body.

## 6. Behaviour that must not change

- Every status code, header, JSON field, error code and error message, including the two different "event not found" messages for reading and booking.
- The order of validation errors, and the single-tier and optional-email forms (spec 02 §4).
- A booking is one transaction, claims the key first, locks all rows in one `ORDER BY tier … FOR UPDATE` query with a 3 s `lock_timeout`, and responds only after the commit.
- Only `201` and `402` are stored against a key. Any other outcome rolls back the claim.
- The request hash is identical for every input, and records written before the deployment still replay byte for byte.
- The email never appears in logs, errors or responses.
- No network calls while row locks are held.
- Cursors issued before the deployment still work.

## 7. Implementation order

Each step leaves the build and all tests passing.

1. Add tests that record the current status, headers and body of each route and error case, plus known request hashes.
2. Add `common` and `tier`; move the error type and response writers.
3. Move the catalog into `event`.
4. Move booking into `booking`, splitting the service from the repository.
5. Add the generic handlers and switch the three routes to them.
6. Remove `store` and the old handlers; update `README.md` and `CLAUDE.md`.

## 8. Testing

All tests live in `server/tests/` (one folder per package) and `app/tests/`, apart from the source.

- Service unit tests use a fake repository and payment simulator, with no HTTP or database. They cover confirmed, declined, short inventory, event closed, replay, key reuse and availability summaries.
- Controller tests use a fake service.
- The integration and concurrency tests move to their domain's test folder and keep every existing assertion. Run them with `TEST_DATABASE_URL` set after steps 4 and 6: without it they are skipped and `go test ./...` still passes.
- Run `cmd/loadtest` against a throwaway database after step 4 to check for overselling.

## 9. Acceptance criteria

- [x] `booking` and `event` each have `controller.go`, `service.go` and `data.go`.
- [x] No controller contains business logic or SQL.
- [x] The three routes use the generic `Create`, `Get` and `GetBy` handlers.
- [x] Services have unit tests that run without HTTP or a database.
- [x] The dependency rules in §4.1 hold.
- [x] P1, P2 and P3 are resolved.
- [x] The tests from step 1 pass unchanged after the refactor.
- [x] `go vet ./...` and `go test ./...` pass, with the integration tests run.
