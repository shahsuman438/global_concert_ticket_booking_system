# Architecture

How the Global Concert Ticket Booking System is built, and why. For setup, the API and tests, see [`README.md`](README.md).

> **Built vs. design intent.** The code runs as one Docker Compose stack: a React app served by nginx, a Go API and PostgreSQL. The sections on scale, latency and availability describe how this design *would* be deployed to meet those targets. Their numbers are estimates, not measurements.

## Contents

1. [Goals](#1-goals)
2. [Key decisions](#2-key-decisions)
3. [C4 model](#3-c4-model)
4. [Data model](#4-data-model)
5. [Features](#5-features)
6. [Preventing double-booking](#6-preventing-double-booking)
7. [Scale: 1M DAU, 50k concurrent](#7-scale-1m-dau-50k-concurrent)
8. [Performance: booking p95 < 500 ms](#8-performance-booking-p95--500-ms)
9. [Availability: 99.99 %](#9-availability-9999-)
10. [Fault tolerance](#10-fault-tolerance)

---

## 1. Goals

- **No overselling.** Concurrent bookings never sell more tickets than exist.
- **No duplicates from retries.** Resending a booking returns the first result; it never books twice.
- **All-or-nothing.** A booking across several tiers gets every line or none.
- **Server-side money.** Totals come from database prices, in integer cents.
- **Privacy.** The email is never logged, echoed back or put in task data.

---

## 2. Key decisions

| # | Decision | Why |
|---|----------|-----|
| 1 | **PostgreSQL is the only source of truth for inventory.** No in-memory locks, caches or Redis counters. | One durable authority. Correct across any number of API instances. |
| 2 | **Lock inventory rows with `SELECT … FOR UPDATE`, then check, then decrement**, at `READ COMMITTED`. | Simple check-then-act. Waiting on a lock is cheaper than retrying `SERIALIZABLE` or optimistic conflicts. |
| 3 | **Short transactions:** no network calls under lock, locks taken in tier order, `lock_timeout = 3s`. | Keeps hot rows fast, prevents deadlocks, and turns overload into a retryable `503`. |
| 4 | **Idempotency key claimed in the booking transaction**, with the response stored and replayed byte for byte. | The key, the booking and the response commit together, so a retry can never book twice. |
| 5 | **All-or-nothing multi-tier bookings** (`bookings` + `booking_items`). | Clearer for users; no partial refunds. |
| 6 | **Outbox in PostgreSQL** (`task_queue`) for the confirmation email, with a `SKIP LOCKED` worker and retries. | A committed booking never loses its email, and a rolled-back one never sends one. No broker to run. |
| 7 | **Modular monolith:** `booking`, `event`, `tier`, `tasks`, `notification`, each split into controller / service / repository / data. | No network hops in the booking path. The boundaries are enforced by an architecture test, so the parts can be split later. |
| 8 | **Stateless API.** Migrations run under an advisory lock, and shutdown is graceful. | Scale by adding replicas; deploys roll safely. |
| 9 | **Cacheable reads:** keyset pagination, trigram search, `Cache-Control` headers. | Reads are most of the traffic, and a CDN can absorb them. |
| 10 | **Payment simulated in process.** | Production would reserve tickets, charge outside the transaction, then confirm or release. |
| 11 | **The client owns retries:** reuse the key only when the outcome is unknown. | Server idempotency only works if the client reuses keys correctly. |
| 12 | **Redis is optional and for reads only** (production): catalog cache, waiting room, rate limits. Never inventory or idempotency. | The CDN already absorbs most reads, so Redis is added only if the origin still struggles. A cached stock count could oversell, so bookings always go to PostgreSQL. |

---

## 3. C4 model

### Level 1: System context

```mermaid
flowchart LR
    fan["👤 Concert fan"] -- "browse, book (HTTPS)" --> sys["<b>Concert Ticket Booking System</b>"]
    sys -- "charge (simulated)" --> pay["Payment provider"]
    sys -- "send ticket (simulated)" --> mail["Email provider"]
```

### Level 2: Containers

```mermaid
flowchart LR
    fan["👤 Fan"] --> nginx["<b>nginx</b><br/>static app + /api proxy"]
    nginx --> spa["<b>Web app</b><br/>React 19 + TypeScript"]
    nginx --> api["<b>API</b><br/>Go, stateless, N replicas"]
    api --> db[("<b>PostgreSQL</b><br/>events, inventory, bookings,<br/>idempotency, task queue")]
    worker["<b>Task worker</b><br/>goroutine in each API"] --> db
    worker --> mail["Email (simulated)"]
```

### Level 3: API components

```mermaid
flowchart TB
    http["httpapi<br/>router, middleware, /healthz"] --> evc["event controller"] & bkc["booking controller"]
    evc --> evs["event service"] --> evr["event repository"]
    bkc --> bks["booking service<br/>claim → lock → check → pay → write"] --> bkr["booking repository"]
    bkr --> tq["tasks.Enqueue"]
    evr & bkr & tq --> db[("PostgreSQL")]
    wk["tasks.Worker"] --> nh["notification handler"]
    wk --> db
```

`booking` and `event` never import each other. Services never import `net/http` or `pgx`; `server/tests/architecture` enforces both rules.

### Deployment (target production topology, design intent)

```mermaid
flowchart TB
    users["Users worldwide"] --> cdn["Global CDN<br/>static app + cached catalog"]
    cdn --> wr["Waiting room / admission control<br/>(on-sale bursts only)"]
    wr --> glb["Global load balancer<br/>(routes bookings to the event's write region)"]

    subgraph region["Primary region (one write authority per event)"]
        direction TB
        subgraph az1["AZ-a"]
            api1["API pods"]
            pg1[("PostgreSQL primary")]
        end
        subgraph az2["AZ-b"]
            api2["API pods"]
            pg2[("Sync standby")]
        end
        subgraph az3["AZ-c"]
            api3["API pods"]
            rr[("Read replica")]
        end
        bouncer["PgBouncer<br/>(transaction pooling)"]
        redis[("Redis (optional)<br/>catalog cache, waiting room,<br/>rate limits — never inventory")]
    end

    dr[("DR region<br/>async replica")]

    glb --> api1 & api2 & api3
    api1 & api2 & api3 --> bouncer --> pg1
    api1 & api2 & api3 -. "catalog reads" .-> redis
    redis -. "on miss" .-> rr
    pg1 == "synchronous replication" ==> pg2
    pg1 -. "async replication" .-> rr
    pg1 -. "async replication" .-> dr
```

---

## 4. Data model

```mermaid
erDiagram
    events ||--|{ ticket_inventory : "one row per tier"
    events ||--o{ bookings : has
    bookings ||--|{ booking_items : lines
    ticket_inventory ||--o{ booking_items : "event_id, tier"
    bookings |o--o| idempotency_records : "stored response"

    events { uuid id PK
        text name
        timestamptz starts_at }
    ticket_inventory { uuid event_id PK
        text tier PK
        int price_cents
        int available_quantity "CHECK >= 0, locked FOR UPDATE" }
    bookings { uuid id PK
        uuid event_id FK
        int total_price_cents
        text status "confirmed | payment_failed"
        text customer_email "personal data" }
    booking_items { uuid booking_id PK
        text tier PK
        int quantity
        int unit_price_cents }
    idempotency_records { text mock_user_id PK
        text idempotency_key PK
        text request_hash
        int response_status
        jsonb response_body }
    task_queue { uuid id PK
        jsonb metadata "booking ID only"
        text status
        int attempts
        timestamptz run_at
        timestamptz locked_until }
```

---

## 5. Features

- **Catalog:** infinite-scroll event list, name and date search, availability badges, event detail with live stock.
- **Booking:** 1–3 tiers, up to 10 tickets, all-or-nothing, prices set by the server.
- **Safe retries:** idempotency keys; a pending attempt survives a page reload.
- **Payment demo:** a simulated decline returns `402` and uses no stock.
- **Email:** confirmation queued with the booking, sent asynchronously, retried.
- **Platform:** Swagger UI, `/healthz`, structured logs, safe concurrent migrations, graceful shutdown.
- **Tests:** unit, integration, concurrency, contract, architecture and load tests.

---

## 6. Preventing double-booking

There are two races to stop:

| Race | Defence |
|------|---------|
| **Two buyers, last ticket** | Lock the inventory row, check and decrement in one transaction |
| **One buyer, request sent twice** (double click, retry after timeout) | Idempotency key claimed in the same transaction; the stored response is replayed |

### Two buyers, one ticket

```mermaid
sequenceDiagram
    participant A as Request A
    participant DB as PostgreSQL (VIP = 1)
    participant B as Request B
    A->>DB: SELECT … FOR UPDATE
    DB-->>A: locked, available = 1
    B->>DB: SELECT … FOR UPDATE
    Note over B,DB: B waits for A's lock (max 3 s)
    A->>DB: decrement to 0, insert booking, COMMIT
    DB-->>A: 201 Created
    DB-->>B: lock granted, re-reads: available = 0
    B->>DB: ROLLBACK
    DB-->>B: 409 INSUFFICIENT_INVENTORY
```

Why it's safe:

1. **Check and decrement happen under the same lock,** so the number can't change in between.
2. **The waiting request reads the latest committed value** (`0`, not the stale `1`).
3. **The lock lives in the database,** so it holds across any number of API instances.
4. **Tiers are always locked in the same order,** so multi-tier bookings can't deadlock.
5. **Any failure rolls everything back,** and `CHECK (available_quantity >= 0)` is a backstop.
6. **The API responds only after `COMMIT`.**

### Same request twice

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant A1 as Request 1
    participant DB as PostgreSQL
    participant A2 as Request 2 (retry, same key)

    C->>A1: POST /api/bookings, Idempotency-Key: K
    A1->>DB: INSERT idempotency (user, K) → claimed
    C--xA1: network timeout (client cannot tell if it worked)
    C->>A2: POST again with the same key K
    A2->>DB: INSERT idempotency (user, K)
    Note over A2,DB: Blocks on the primary key until<br/>request 1 commits or rolls back
    A1->>DB: … book … save response … COMMIT
    DB-->>A2: conflict → 0 rows inserted
    A2->>DB: SELECT stored hash, status, body
    A2-->>C: same status + identical bytes, Idempotent-Replayed: true
```

- If request 1 rolled back (for example `409`, `500` or a crash), request 2 claims the key and books normally. Either way, nothing is booked twice.
- The same key with different details gets `422 IDEMPOTENCY_KEY_REUSED`.
- On the client, a ref guard blocks double clicks, and the key is reused only after a network error, timeout or `5xx`.

The code is in [`booking/service.go`](server/internal/booking/service.go) and [`booking/repository.go`](server/internal/booking/repository.go); `LockInventory` has a step-by-step comment. Concurrency tests (in `server/tests/`, run when `TEST_DATABASE_URL` is set) prove the result:

- 50 buyers for 10 tickets → exactly 10 succeed.
- 20 requests with one key → 1 booking.
- Overlapping tiers in opposite orders → no deadlock.

---

## 7. Scale: 1M DAU, 50k concurrent

**Rough load:** 50k users × one request every 5–10 s ≈ **5–10k req/s**, of which about 95 % are reads. Bookings run at a few hundred to about 1,000 per second, about 15 ms of database time each. **One database handles the total easily; the hard case is one hot on-sale,** where every booking waits on the same tier row.

- **Reads:** serve the app from a CDN, and cache the catalog at the edge (the `Cache-Control` headers are already set). Use read replicas for queries.
- **Redis (only if needed):** if the CDN is not enough, for example with many distinct search queries, add a regional Redis cache in front of the replicas.
  - Cache event list pages and event details for a few seconds.
  - If Redis is down, read from the database.
  - Redis can also hold the waiting room's queue and per-user and per-IP rate limits.
  - It never holds stock counts or idempotency records; the booking always goes to PostgreSQL.
- **API:** stateless replicas behind a load balancer, autoscaled.
- **Connections:** PgBouncer in transaction mode (safe, since the booking uses only `SET LOCAL`).
- **Hot events:** a **waiting room** admits buyers at the rate a row can handle. **Inventory buckets** split a tier into N rows for about N× the throughput.
- **Growth:** shard the database by `event_id`. Move the outbox to a broker such as Kafka or SQS when volume grows, and expire old idempotency records.

---

## 8. Performance: booking p95 < 500 ms

| Step | Time |
|------|------|
| User → edge → API | 25–100 ms |
| Booking transaction (~10 queries, sync commit) | 10–20 ms |
| Lock wait on a busy row | depends on the queue |
| **Total without contention** | **≈ 40–130 ms** |

How it stays under 500 ms:

- **No network calls inside the transaction,** so locks are held for milliseconds.
- **One indexed query locks all tiers.**
- **The queue per hot row is limited by the waiting room.** At ~10 ms per booking, fewer than ~40 waiting requests keeps p95 under 500 ms.
- **Requests fail fast:** after 3 s of waiting, the API returns `503` and the client can safely retry with the same key.
- **Further options:** batch the queries, and monitor p95, lock waits and pool usage.

**Measured locally** (one laptop, 50 concurrent clients): booking p95 is **46 ms** spread over many events, and **166 ms** when all bookings hit one event.

---

## 9. Availability: 99.99 %

That allows **about 52 minutes of downtime a year**, so every layer needs redundancy and fast failover. The topology is in [Deployment](#deployment-target-production-topology-design-intent).

- **API** runs in 3+ availability zones. Health checks on `/healthz` remove bad instances, and rolling deploys are safe.
- **Database** is managed PostgreSQL with a **synchronous standby** (no committed booking lost) and automatic failover in under a minute.
- **When the database is down, reads fail open and writes fail closed.** The catalog is still served from the CDN (`stale-if-error`), but bookings are refused, never confirmed from a cache.
- **Each event has one write region.** Active-active writes would oversell. On regional failover, fence the old primary first.
- Email is asynchronous, so an email outage doesn't stop bookings.

---

## 10. Fault tolerance

A failure may cost the user a retry, but never an oversell or a lost booking.

| Failure | What happens |
|---------|--------------|
| Two buyers, last ticket | One gets `201`, the other `409` |
| Double click | Blocked in the client; the server replays the first answer |
| Timeout after the server committed | Retry with the same key → the original confirmation is replayed |
| API crashes mid-transaction | PostgreSQL rolls it back; retry books normally |
| Row locked over 3 s | `503` + `Retry-After`; nothing booked |
| Unexpected error or panic | `500`, everything rolled back, retry allowed |
| Database down or failing over | Health check fails; reads come from cache; bookings retry later |
| Redis down (if used) | Reads go to the database directly; bookings are unaffected |
| Payment declined | `payment_failed` booking stored, no stock used, `402` |
| Email provider down | 3 attempts with backoff, then marked `failed` for an operator |
| Worker crashes mid-send | The lease expires and another instance retries (at least once) |
| Several instances start at once | An advisory lock runs migrations once |
