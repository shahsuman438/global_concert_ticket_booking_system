# 04 — Asynchronous task queue and booking confirmation email

Extends [01_ticket_booking.md](01_ticket_booking.md), [02_feature.md](02_feature.md) and [03_modular_architecture.md](03_modular_architecture.md). Everything in them still applies unless this one says otherwise. It replaces decision D6 of spec 02: a confirmation email is now sent (simulated). The address is still not verified.

## 1. Objective

Run slow or unreliable work after a request has finished, from a queue held in PostgreSQL. The first use is emailing the ticket to the user after a confirmed booking. Failures must not lose the task or affect the booking.

## 2. Scope

In scope:

- A `task_queue` table and a worker that runs `queued` tasks asynchronously.
- Choosing the handler from the task name in the `metadata` column.
- Retries with exponential backoff and jitter, and recovery from crashes.
- A `booking_confirmation_email` task with a simulated email sender.
- A note on the confirmation page that the email is sent, and simulated.

Out of scope: a real email provider, HTML or PDF tickets, QR codes, scheduled or recurring tasks, priorities, an admin API or UI, deleting old tasks, any API change, and new dependencies.

### 2.1 Decisions to confirm

The spec is written using the proposed answer to each.

| # | Question | Proposed answer |
|---|----------|-----------------|
| D1 | Where does the worker run? | Inside the API process, switchable with `WORKER_ENABLED`. No new service. |
| D2 | How does the worker find work? | It polls every second. `LISTEN/NOTIFY` is not needed for email. |
| D3 | Is a declined payment emailed? | No. Only confirmed bookings are. |
| D4 | How many attempts, over how long? | 3 attempts (the first and 2 retries), about 5 minutes of waiting in total on average, between 3⅓ and 6⅔ minutes. |
| D5 | Should the confirmation page mention the email? | Yes, saying that it is simulated (§6.1). |

## 3. How it works

```
POST /api/bookings ── one transaction ──► bookings + booking_items + task_queue (queued)
                                                                          │
                              worker: claim ──► read metadata.task ──► handler ──► send
                                                                          │
                                         succeeded · queued again (backoff) · failed
```

The task is written in the booking's own transaction. A committed booking therefore always has its task, and a rolled-back one never does. Writing the task after the commit would lose it if the process stopped in between.

## 4. Data model

New migration, `0006_task_queue.sql`:

```sql
CREATE TABLE task_queue (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    metadata     jsonb       NOT NULL CHECK (COALESCE(metadata->>'task', '') <> ''),
    status       text        NOT NULL DEFAULT 'queued'
                             CHECK (status IN ('queued', 'processing', 'succeeded', 'failed')),
    attempts     integer     NOT NULL DEFAULT 0,
    max_attempts integer     NOT NULL DEFAULT 3  CHECK (max_attempts > 0),
    run_at       timestamptz NOT NULL DEFAULT now(),
    locked_until timestamptz,
    last_error   text,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX task_queue_due_idx ON task_queue (run_at) WHERE status = 'queued';
CREATE INDEX task_queue_lease_idx ON task_queue (locked_until) WHERE status = 'processing';
```

`metadata` names the task and carries its input:

```json
{ "task": "booking_confirmation_email", "data": { "bookingId": "…" } }
```

It holds IDs only, never the email address or other personal data. The handler reads those from the booking when it runs.

### 4.1 Status changes

| From | To | When |
|------|----|------|
| — | `queued` | The task is enqueued |
| `queued` | `processing` | A worker claims it once `run_at` has passed |
| `processing` | `succeeded` | The handler returns no error |
| `processing` | `queued` | The handler fails and attempts remain; `run_at` moves forward |
| `processing` | `failed` | The error is permanent, or no attempts remain |
| `processing` | `processing` | The lease expired and another worker claims it |

`succeeded` and `failed` are final.

## 5. Worker

### R0 — The processing goroutine

Tasks are processed asynchronously by one goroutine per API instance, running the function `startProcessingTask`. It takes queued tasks and processes them **one by one**:

```go
// Start runs startProcessingTask in its own goroutine and returns at once.
func (w *Worker) Start(ctx context.Context)

// startProcessingTask processes due tasks one at a time until ctx is cancelled.
func (w *Worker) startProcessingTask(ctx context.Context)
```

Each turn of its loop:

1. Claim the oldest due task (R1).
2. If there is none, wait 1 s, or until `ctx` is cancelled, and start again.
3. Otherwise dispatch it (R2) and save the result (R3).
4. Claim the next task at once, so a backlog is worked through without waiting.

A task is finished, or has timed out, before the next one is claimed. `cmd/api` calls `Start` before serving HTTP, and request handling never waits for the goroutine. On shutdown, `cmd/api` waits for it to return.

### R1 — Claiming

In one short transaction, select the oldest due task by `run_at` with `FOR UPDATE SKIP LOCKED LIMIT 1`, set it to `processing`, add 1 to `attempts`, set `locked_until = now() + 60 s`, and commit. A task is due if it is `queued` with `run_at <= now()`, or `processing` with `locked_until < now()`.

- `SKIP LOCKED` lets several API instances, each with its own goroutine, claim without waiting or taking the same row.
- The handler runs after the commit. No transaction or row lock is held while it runs.
- Only one task is claimed at a time, so no claimed task waits while its lease runs down.
- A worker claims only tasks whose name has a registered handler. During a rolling deploy an old instance leaves a new kind of task for a new one.
- An expired task that has used all its attempts is set to `failed` instead of being run.
- All times come from the database clock.

### R2 — Dispatch

A registry maps task names to handlers:

```go
// Handler runs one task. data is metadata.data.
type Handler func(ctx context.Context, task Task, data json.RawMessage) error
```

The worker reads `metadata.task`, looks up the handler and calls it. Handlers are registered in `cmd/api`; registering a name twice is a startup error. Adding a task type needs a handler and a registration, with no change to the worker.

### R3 — Errors and retries

| Outcome | Result |
|---------|--------|
| Success | `succeeded` |
| Error (the default: send failed, database unavailable) | Retry |
| Handler exceeds its 10 s timeout | Retry |
| Handler panics | The panic is recovered and logged; retry. The worker keeps running |
| Permanent error (`data` cannot be decoded, booking does not exist, address is rejected) | `failed` at once |
| Last attempt fails | `failed` |

A handler marks an error permanent by wrapping it with `tasks.Permanent(err)`.

The delay before the next attempt uses exponential backoff with equal jitter: half of each delay is fixed and half is random.

```
ceiling = min(cap, base × 2^(attempts−1))        base = 133 s, cap = 15 min
delay   = ceiling/2 + random(0, ceiling/2)
```

| After failed attempt | Delay | Average |
|----------------------|-------|---------|
| 1 | 67–133 s | 100 s |
| 2 | 133–266 s | 200 s |
| 3 | none: `failed` | |

The average total wait is 300 s. With so few attempts the fixed half matters: it stops the retries being used up within seconds of an outage starting. The random half stops tasks that failed together from all retrying together.

`last_error` holds the latest failure. A final failure is logged at error level with the task ID, name and attempt count. To run a failed task again:

```sql
UPDATE task_queue SET status = 'queued', attempts = 0, run_at = now(), updated_at = now() WHERE id = '…';
```

### R4 — Fault tolerance

| Failure | Handling |
|---------|----------|
| Process crashes during a task | The lease expires and the task is claimed again |
| A slow worker finishes after losing its lease | Result updates match `id`, `status = 'processing'` and the claimed `attempts`; a stale one changes nothing |
| Saving the result fails | The lease expires and the task runs again |
| Database is unavailable while polling | Log, back off up to 30 s, and keep polling. The API keeps its current behaviour |
| Shutdown (`SIGTERM`) | Stop claiming and let running tasks finish within the existing 10 s shutdown window. A task cut off by shutdown returns to `queued` without using an attempt |

Result updates use their own short context, so a cancelled or timed-out handler context does not stop the result being saved.

**Delivery is at least once.** A crash after sending but before saving `succeeded` sends the email again. Handlers must accept being run more than once. The sender receives the task ID as a deduplication key, which a real provider would use to drop the repeat.

## 6. Booking confirmation email

**Enqueue.** The booking transaction adds one `booking_confirmation_email` task when the booking is `confirmed` and has an email. Nothing is added for `payment_failed`, for replays, for errors, or for requests without an email (spec 02 §4). `booking.Tx` gains `EnqueueConfirmation(ctx, bookingID)`. The booking response is unchanged.

**Handler.** It loads the booking, its items and the event by `bookingId`, renders a plain-text ticket and calls the sender:

```go
type Sender interface {
    Send(ctx context.Context, m Message) error // Message: DedupeKey, To, Subject, Body
}
```

The ticket shows the booking reference (the booking ID), event name, venue, start time in UTC, each tier with quantity and price, and the total.

**Simulated sender.** It sends nothing. It waits a short time, honouring the context, and logs the dedupe key, subject and ticket text. `EMAIL_FAILURE_RATE` (0 to 1, default 0) makes that share of sends fail with a temporary error, to show retries.

**Privacy.** The recipient address never appears in logs, `metadata`, `last_error` or error messages. Sender and handler errors must not include it.

### 6.1 Confirmation page

For a `confirmed` booking made with an email, `BookingResult` shows below the booking details:

> A confirmation email with your ticket will be sent to *{email}*. This is a demo: the email is simulated and nothing is actually sent.

It uses the address the client submitted, which the page already shows. It does not report whether the send succeeded, because the API does not expose task status. It is not shown for a declined or failed booking.

## 7. Code layout and configuration

```
server/internal/
├── tasks/            the queue; knows nothing about bookings or email
│   ├── data.go       Task, Handler, statuses, Permanent, Repository interface
│   ├── worker.go     Start, startProcessingTask, dispatch, timeouts, shutdown
│   ├── repository.go enqueue, claim and result SQL
│   └── backoff.go    delay calculation
└── notification/     the confirmation email
    ├── data.go       Message, Sender and repository interfaces
    ├── handler.go    the task handler and ticket text
    ├── repository.go booking lookup
    └── simulator.go  simulated sender
```

- `tasks` imports no other internal package. `notification` imports only `tasks` and `tier`.
- `booking/repository.go` calls `tasks.Enqueue` with its transaction. Update `tests/architecture` to allow that import; `service.go` and `data.go` do not import `tasks`.
- The task name is a constant in `tasks`, shared by `booking` and `notification`.
- `cmd/api` registers the handler and starts and stops the worker.

| Variable | Default |
|----------|---------|
| `WORKER_ENABLED` | `true` |
| `EMAIL_FAILURE_RATE` | `0` |

An invalid value stops the server at startup. Add them to `server/.env.example`, the root `.env.example` and `docker-compose.yml`. The worker shares the API's connection pool.

## 8. Testing

Tests are outside the package, so they drive the worker through `Start`.

- **Unit:** backoff bounds and cap with an injected random source; dispatch, retry, permanent error, last attempt, panic and timeout with a fake repository; ticket text; no address in logs or errors.
- **Frontend:** the note appears for a confirmed booking and not for a declined one.
- **Integration** (needs `TEST_DATABASE_URL`):
  - A confirmed booking creates one task; a decline, replay, rollback or missing email creates none.
  - Two workers claiming concurrently never run the same task twice.
  - One worker given several tasks runs them one at a time, oldest first.
  - An expired lease is reclaimed, and the stale worker's result is ignored.
  - A sender that fails twice and then succeeds ends `succeeded` after 3 attempts.
- Test packages share one database, so worker tests register their own task names and never claim each other's or the booking tests' tasks. `testdb` fixtures delete the tasks for their bookings.
- Tests inject short delays and leases; none of them sleeps for real backoff periods.

## 9. Acceptance criteria

- [x] AC1 A confirmed booking with an email gets a `queued` task in the same transaction, and the simulated send happens within a few seconds.
- [x] AC2 The booking response is byte-for-byte unchanged, and does not wait for or fail with the email.
- [x] AC3 The handler is chosen from `metadata.task`; a test registers a second task type without changing the worker.
- [x] AC4 A failed send is retried with growing, jittered delays and ends `failed` after 3 attempts with `last_error` set.
- [x] AC5 A permanent error ends `failed` after one attempt.
- [ ] AC6 Killing the API during a task results in the task running again after restart.
- [x] AC7 With two API instances, each task is claimed by one worker at a time.
- [x] AC8 The email address appears in no log line and nowhere in `task_queue`.
- [x] AC9 With `WORKER_ENABLED=false`, bookings succeed and tasks stay `queued` until a worker runs.
- [x] AC10 The confirmation page says the email will be sent to the address entered and that it is simulated.
- [x] AC11 `npm test`, `npm run lint` and `npm run build` pass.
- [x] AC12 `go vet ./...` and `go test ./...` pass with the integration tests run.
- [x] AC13 `startProcessingTask` runs in its own goroutine and processes queued tasks one at a time; a slow task does not delay API responses.

## 10. Implementation order

1. Migration and `tasks`: backoff, repository and worker, with tests.
2. `notification`: handler and simulated sender.
3. Enqueue from `booking`; wire up `cmd/api` and configuration.
4. Add the note to `BookingResult`, with its test.
5. Update `README.md` (setup, trade-offs) and `.claude/CLAUDE.md` (layout, and the invariant that tasks are enqueued in the transaction of the change that causes them).
