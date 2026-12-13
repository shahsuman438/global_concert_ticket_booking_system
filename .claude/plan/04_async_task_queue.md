# Plan — Async task queue and booking confirmation email (spec 04)

## Context
A confirmed booking should email the ticket to the user without the request waiting for it or failing with it. Spec [.claude/specs/04_async_task_queue.md](.claude/specs/04_async_task_queue.md) is the source of truth: a PostgreSQL `task_queue`, one goroutine running `startProcessingTask` that processes tasks one by one, the handler chosen from `metadata.task`, 3 attempts with jittered exponential backoff (about 5 min of waiting on average), a simulated sender, and a note on the confirmation page. No new dependencies, no API change.

On approval, also save this plan as `.claude/plan/04_async_task_queue.md`, matching the earlier features. No commits unless asked (the working tree already holds the uncommitted spec 03 refactor).

## Steps

### 1. Migration and queue — `server/internal/database/migrations/0006_task_queue.sql`, `server/internal/tasks/`
- Migration exactly as in spec §4.
- `data.go`: `Task`, `Handler`, statuses, `Permanent`, `Repository` interface, task name constant `booking_confirmation_email`.
- `backoff.go`: equal jitter, base 133 s, cap 15 min, injectable random source.
- `repository.go`: `Enqueue(ctx, pgx.Tx, name, data)`; claim one (`FOR UPDATE SKIP LOCKED LIMIT 1`, registered names only, due or lease expired); succeed / retry / fail / release, each matching `id`, `status='processing'` and `attempts`.
- `worker.go`:
  - `Register(name, handler)`: a duplicate name is an error.
  - `Start(ctx)` launches `go w.startProcessingTask(ctx)`; cancelling `ctx` stops claiming.
  - `Stop(ctx)` waits for the running task; at the deadline it cancels it and the task returns to `queued` without using an attempt. So handler contexts are not derived directly from the `Start` context.
  - Per task: 10 s timeout, panic recovery, result saved with its own context. A claim with `attempts > max_attempts` is failed without running.
  - Poll 1 s; on database errors back off up to 30 s. Delays, lease and timeout are options so tests can shorten them.

### 2. Email — `server/internal/notification/`
- `data.go` (`Message`, `Sender`, lookup interface), `repository.go` (booking, `booking_items`, event and email), `handler.go` (plain-text ticket), `simulator.go` (short delay, logs dedupe key, subject and ticket text, never the address; `EMAIL_FAILURE_RATE`).
- Tier names come from `tier.DisplayName` (`internal/tier/tier.go`).
- Bad `data`, missing booking or missing email → `tasks.Permanent`. Errors never contain the address.

### 3. Enqueue and wiring
- `booking/data.go`: add `EnqueueConfirmation(ctx, bookingID)` to `Tx`.
- `booking/service.go`: call it after `InsertBooking` when the booking is confirmed and has an email.
- `booking/repository.go`: implement it with `tasks.Enqueue` on the same transaction.
- `config/config.go`: `WORKER_ENABLED`, `EMAIL_FAILURE_RATE`, rejecting invalid values.
- `cmd/api/main.go`: register the handler, `Start` before serving, `Stop` within the existing 10 s shutdown context, before the pool closes.
- `server/.env.example`, root `.env.example`, `docker-compose.yml`: the two variables.

### 4. Frontend — `app/src/components/BookingResult.tsx`
In the `confirmed` case, when `email` is not empty, add the sentence from spec §6.1.

### 5. Tests
- `server/tests/tasks/`: fake repository for dispatch, retry, permanent, last attempt, panic, timeout, shutdown; backoff bounds. Integration: claim contention, one-by-one order, expired lease and stale result. Each test registers unique task names.
- `server/tests/notification/`: ticket text, no address in logs or errors, fail twice then succeed.
- `server/tests/booking/`: add `EnqueueConfirmation` to the fake in `service_test.go`; task created once on confirm, none on decline, replay, rollback or missing email.
- `server/tests/testdb/testdb.go`: delete the fixtures' tasks before their bookings, in both cleanup and sweep.
- `server/tests/architecture/imports_test.go`: `tasks` imports nothing internal, `notification` imports `tasks` and `tier`, `booking` may import `tasks`.
- `app/tests/App.test.tsx`: note shown when confirmed, not when declined.

### 6. Docs
`README.md` (variables, how it works, trade-offs) and `.claude/CLAUDE.md` (layout; tasks are enqueued in the transaction of the change that causes them). Tick the spec's acceptance criteria that were verified.

## Verification
1. `docker compose up -d db`, create a throwaway `concert_test` database, set `TEST_DATABASE_URL`.
2. From `server/`: `go vet ./...`, `go test ./...` (integration tests must run, not skip; `contract.golden` unchanged).
3. From `app/`: `npm test`, `npm run lint`, `npm run build`.
4. `docker compose up --build`, book through the API, check the task reaches `succeeded` and the ticket is logged without the address.
5. With `EMAIL_FAILURE_RATE=1`, watch 3 attempts end in `failed` (takes about 5 minutes).
6. Restart the server during a task and check it runs again.

If Docker or the database is unavailable, I will say which checks did not run.
