# Plan — Admin dashboard, events, bookings and printed tickets (spec 05)

## Context
Admins need to create events with their own ticket categories and prices, see each event's bookings and revenue, search all bookings by ID or email, and print standard concert tickets. Spec [.claude/specs/05_admin_dashboard.md](.claude/specs/05_admin_dashboard.md) is the source of truth; its §1.1 decisions are taken as proposed (shared `ADMIN_TOKEN`, free-form categories, no editing, email only on admin routes and searched by POST, keyset Next/Previous, one ticket per admission, no QR, event time zone, 5.5×2 in tickets).

On approval, also save this plan as `.claude/plan/05_admin_dashboard.md`. No commits unless asked. No new dependencies (Go or npm).

> **Update (after implementation):** at the user's request the shared secret was renamed from `ADMIN_TOKEN` to `ADMIN_LOGIN_KEY` ("Login key" on the sign-in page), and its minimum length lowered from 32 to 12 characters. A key that is too short is logged at startup. Mentions of the token below describe the original plan.

## Phase 1 — Free-form categories in the booking path (spec §4, §5)
- `server/internal/database/migrations/0007_admin.sql`: exactly spec §5 (`events.time_zone`, `events.created_at`, drop `ticket_inventory_tier_check` — the auto-generated name of the column CHECK in `0001_init.sql` — add format CHECK and `display_name`, backfill, three booking indexes).
- `booking/validate.go`: `validateLines` checks code format `^[A-Z0-9_]{1,32}$` and 1–10 distinct items instead of `tier.Lookup`; `Lines()` sorts known codes by `tier.Lookup` price exactly as now, then unknown codes alphabetically (hashes unchanged — `tests/booking/hash_pin_test.go` must still pass).
- `booking/data.go` + `repository.go`: `Stock.DisplayName`; `LockInventory` selects `i.display_name`. Unknown code → existing `ErrEventNotFound` path in `service.go:lockInventory` (already compares `len(inv.Tiers) != len(lines)`).
- `booking/errors.go`: `Shortage` gets an unexported/JSON-omitted display name; `InsufficientInventory` uses it instead of `tier.DisplayName` (messages for VIP/FRONT_ROW/GA identical).
- `event/repository.go`: select `display_name` into `Tier.DisplayName`; drop `nameTiers` from `event/service.go`. Public catalog JSON is unchanged (`timeZone` appears only on admin shapes).
- `notification/repository.go` + `handler.go`: join `ticket_inventory.display_name` into `Line`, stop using `tier.DisplayName`.
- `app/src/api/types.ts`: `TierCode = string`; check `BookingForm.tsx` / `bookingValidation.ts` still type-check.
- `tests/testdb/testdb.go`: `NewFixture` inserts `display_name`; add `NewCustomFixture(t, []Category)` for custom codes.
- Regenerate `contract.golden` only for the changed unknown-tier message; review the diff.

## Phase 2 — Admin access (A5)
- `config/config.go`: `AdminToken` (empty or <32 chars ⇒ disabled).
- `httpapi/middleware.go`: `requireAdmin(tokenDigest)` — SHA-256 + `crypto/subtle.ConstantTimeCompare`, `401 UNAUTHORIZED` + `WWW-Authenticate: Bearer`; `adminDisabled` ⇒ `404 NOT_FOUND`. CORS adds `Authorization`.
- `httpapi/router.go`: `Deps.AdminToken`, `Deps.AdminControllers`; admin controllers register on a sub-mux mounted at `/api/admin/` behind the middleware. Log "admin API disabled" when off.
- `common/response.go`: add `CodeUnauthorized` + `WriteNoStoreJSON` (sets `Cache-Control: no-store`) for admin responders.
- `server/.env.example`, `.env.example`, `docker-compose.yml`: `ADMIN_TOKEN` with `openssl rand -hex 32` note.

## Phase 3 — Create event (A2)
- `event/validate.go` (new): `CreateRequest` normalize/validate; `CategoryCode(name)` derivation with `_2…` suffixes; `ParseLocal(startsAtLocal, tz)` via `time.LoadLocation`, rejecting DST-gap times by round-trip, future and ≤2 years.
- `cmd/api/main.go`: `import _ "time/tzdata"`.
- `event/data.go`: `CreateRequest`, `AdminEvent`, `AdminCategory`, `AdminFilter`; extend `Repository`/`Service` (keep the public interfaces' existing methods). `ErrEventExists` (`409 EVENT_EXISTS`).
- `event/repository.go`: `CreateEvent` in one tx — `INSERT … ON CONFLICT (id) DO NOTHING`; on conflict load and compare ⇒ `200` or `409`.
- `event/controller.go`: `AdminController` with `POST /api/admin/events` via `common.Create` (status 201/200 chosen by service result).

## Phase 4 — Dashboard (A1)
- `event/repository.go`: admin list `(starts_at DESC, id DESC)` keyset, optional `q` (reuse `likeEscaper`), page first then aggregate `ticket_inventory` and confirmed/failed `bookings` for those IDs; admin detail with per-category sold and revenue (`booking_items` joined to confirmed bookings).
- Reuse cursor encode/fingerprint pattern from `event/controller.go` (separate cursor type for DESC order).
- Routes `GET /api/admin/events`, `GET /api/admin/events/{id}` via `common.Get`/`GetBy`, no-store.

## Phase 5 — Bookings search (A3)
- `booking/admin.go`-style additions kept in the four files: `SearchFilter` + `ClassifyQuery` in `validate.go` (full UUID / 4–32 hex prefix → `[lo, hi]` UUID range / ≥3-char email substring; else 400 without echoing the query); `AdminBooking` in `data.go`; `Search`, `GetByID` in service and repository (`created_at DESC, id DESC` keyset, `lower(customer_email) LIKE` with escaping, items with `display_name`, event name/venue/time zone via SQL join — no `event` import).
- `booking/controller.go`: `AdminController` — `POST /api/admin/bookings/search` (body decode, `DisallowUnknownFields` not needed), `GET /api/admin/bookings/{id}` (`404 BOOKING_NOT_FOUND`).
- `cmd/api/main.go` and `tests/httpapi/contract_setup_test.go`: wire both admin controllers and a test token.
- Swagger comments with `@securityDefinitions.apikey` bearer; `go generate ./cmd/api`.

## Phase 6 — Frontend admin and print (A1–A5)
- `app/src/admin/`: `adminClient.ts` (bearer header from `sessionStorage`, reuse `ApiError`/`readJson`/retry from `api/client.ts` by exporting a shared `request` helper; `401` ⇒ clear token + event), `types.ts`, `AdminApp.tsx` (lazy chunk, sets `noindex`), pages `SignInPage`, `DashboardPage`, `CreateEventPage`, `EventAdminPage`, `BookingsPage`, `PrintPage`, components `BookingsTable`, `CategoryRows`, `Ticket`, hooks `useCursorPages` (cursor stack, debounce 300 ms, stale-response guard like `useEventList.ts`).
- `app/src/admin/money.ts`: `parseDollars` by string (`^\d{1,5}(\.\d{1,2})?$`); `admin/ticket.ts`: expand booking into numbered admissions, ticket number `XXXXXXXX-NN`, time formatted with `Intl.DateTimeFormat({ timeZone, timeZoneName: 'short' })`.
- `router/navigation.ts`: admin routes in `matchRoute`; `App.tsx` lazily renders `AdminApp` for `/admin*` (outside the customer `<main>` footer). `constants.ts`: admin paths, routes, `STORAGE_KEYS.adminToken`.
- `app/src/admin/print.css` (imported by the print page): 5.5×2 in tickets, 1.5 in stub with dashed perforation, `@page { margin: 0.5in }`, `break-inside: avoid`, pt/in units, `@media print` hides everything else.
- Print button opens `/admin/bookings/:id/print` with `target="_blank" rel="noopener"`; disabled with `aria-describedby` reason for `payment_failed`.

## Phase 7 — Docs
`README.md` (admin setup, API, ticket design, trade-offs), `.claude/CLAUDE.md` (layout `app/src/admin`, conventions: categories are data; invariant exception: email allowed in admin responses only, never URLs/logs), tick verified spec ACs.

## Tests
- Go unit (`server/tests/event`, `tests/booking`, `tests/httpapi`): code derivation, DST conversion, create validation, query classification and UUID prefix range, `Lines` order and pinned hashes, middleware 401/404/no-store, auth header never logged.
- Go integration (`TEST_DATABASE_URL`, fixtures): create idempotency (200/409), figures after confirmed/failed bookings, keyset paging with concurrent inserts, each search form, booking a custom category, concurrency test on an event with 10 custom categories, email privacy (search by email ⇒ not in logs/errors). Architecture test: unchanged rules.
- Vitest (`app/tests/admin/`): sign-in/out and 401, create-form validation and dollar parsing, search debounce/stale, cursor stack, print view (8 tickets, numbering, no email, time zone).

## Verification
1. `docker compose up -d db`; create throwaway `concert_test`; set `TEST_DATABASE_URL`.
2. `server/`: `go vet ./...`, `go test ./...` (integration not skipped; golden diff limited to intended changes), `go generate ./cmd/api`.
3. `app/`: `npm test`, `npm run lint`, `npm run build` (confirm admin is a separate chunk).
4. `docker compose up --build` with `ADMIN_TOKEN` set: sign in at `/admin`, create an event with 3 categories, book it from the customer page, see figures update, search by ID prefix and email, print to PDF on Letter and A4 (4 per page, none split), greyscale check.
5. Unset `ADMIN_TOKEN`: `/api/admin/events` returns 404.
If Docker or the database is unavailable, I'll say which checks did not run.
