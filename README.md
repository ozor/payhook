# payhook

A small Go service that receives payment webhooks from a payment provider, stores each event exactly once, and applies it to the payment's state in the background.

It is a learning project: I built it to practise Go on the problems that matter in payment integrations — authenticating requests, surviving duplicate and out-of-order deliveries, and processing work concurrently without losing or double-applying events.

## How it works

```mermaid
flowchart LR
    P[Payment provider] -- "POST /webhooks/{provider}<br/>X-Signature" --> H[HTTP handler]
    H -- "verify HMAC + timestamp" --> H
    H -- "INSERT … ON CONFLICT DO NOTHING" --> E[(webhook_events)]
    H -- "202 accepted / 200 duplicate" --> P
    W[Worker pool] -- "SELECT … FOR UPDATE SKIP LOCKED" --> E
    W -- "state machine, one transaction" --> PM[(payments)]
```

1. **Receive.** The handler checks the `X-Signature` header (HMAC-SHA256 over `timestamp.body`, five-minute tolerance), validates the JSON and stores the event. A repeated delivery of the same `event_id` is acknowledged with `200` and not stored again. The handler answers fast and does no business logic.
2. **Process.** A pool of workers takes due events from the same table, one per transaction, with `FOR UPDATE SKIP LOCKED`, so workers never take the same event and never wait for each other. Each event moves the payment through a state machine: `created → authorized → captured → refunded`, with `failed` reachable from `created` and `authorized`.
3. **Retry.** An event that arrives too early (for example `authorized` before `created`) is retried with exponential backoff. After the last attempt it is marked `dead` for manual review. A late event for a state the payment has already passed is acknowledged and skipped.

## Design decisions

| Decision | Why | Trade-off |
| --- | --- | --- |
| Deduplicate with a `UNIQUE (provider, event_id)` constraint and `ON CONFLICT DO NOTHING` | Correct under concurrent duplicate deliveries; "select, then insert" has a race | Relies on the provider sending a stable event id |
| Answer `200` to duplicates | Providers retry any non-2xx response; a duplicate must stop the retries | — |
| Store first, process later | The provider gets a fast answer; processing failures never lose the event | Payment state is eventually consistent |
| PostgreSQL table as the queue | Storing an event and queueing it is one atomic insert, no outbox or broker needed | Polling; a broker (RabbitMQ, Kafka) scales further |
| Apply each event in one transaction | The event is marked done only if the payment was updated; a crash rolls both back | One event per transaction limits throughput |
| Verify the signature before parsing JSON | Unauthenticated input is rejected before any work is done | — |

## API

| Method | Path | Answer |
| --- | --- | --- |
| `POST` | `/webhooks/{provider}` | `202` accepted · `200` duplicate · `400` invalid body · `401` bad signature · `404` unknown provider · `413` body over 1 MB |
| `GET` | `/payments/{provider}/{id}` | Current payment state or `404` |
| `GET` | `/healthz` | `200` |

Webhook body:

```json
{"event_id": "evt_1", "type": "payment.created", "payment_id": "pay_1", "amount": 1999, "currency": "USD"}
```

`type` is one of `payment.created`, `payment.authorized`, `payment.captured`, `payment.failed`, `payment.refunded`. `amount` is in minor units.

## Run it

Requires Go 1.25+ and Docker.

```sh
make db-up            # PostgreSQL in Docker
make run              # the service on :8080

# in another terminal: send signed webhooks like a provider would
go run ./cmd/sendhook -event evt_2 -type payment.authorized -payment pay_1   # too early → retried
go run ./cmd/sendhook -event evt_1 -type payment.created -payment pay_1 -repeat 3
go run ./cmd/sendhook -event evt_3 -type payment.captured -payment pay_1
curl localhost:8080/payments/paybox/pay_1
```

Or everything in Docker: `make up`.

## Test it

```sh
make test               # unit tests
make test-integration   # plus PostgreSQL tests (needs make db-up)
```

The integration tests cover concurrent duplicate deliveries, out-of-order events, dead-lettering, stale events, and eight concurrent workers processing fifty events exactly once.

## Configuration

| Variable | Default | |
| --- | --- | --- |
| `PAYHOOK_DATABASE_URL` | — | required |
| `PAYHOOK_SECRETS` | — | required, `provider=secret,other=secret2` |
| `PAYHOOK_ADDR` | `:8080` | |
| `PAYHOOK_WORKERS` | `4` | |
| `PAYHOOK_POLL_INTERVAL` | `500ms` | idle wait of a worker |
| `PAYHOOK_MAX_ATTEMPTS` | `8` | then the event is `dead` |
| `PAYHOOK_RETRY_BASE` / `PAYHOOK_RETRY_MAX` | `1s` / `5m` | exponential backoff bounds |

## What I would add for production

- Metrics (accepted, duplicates, rejected, processed, retried, dead, processing latency) and alerts on dead events.
- Jitter in the backoff, so retries after an outage do not arrive in one wave.
- Secret rotation: accept two secrets per provider during a rollover.
- Reconciliation: periodically compare payment states with the provider's API, since webhooks can be lost.
- A migration tool instead of one embedded schema file.

## How this was built

<!-- TODO: make this paragraph true before you publish, then remove this comment. -->
The scaffolding — HTTP wiring, configuration, Docker files, CI and the test suites — was produced with AI assistance and reviewed by me. The core — signature verification, the payment state machine, idempotent storage, transactional processing with retries, and the worker pool — I implemented myself against those tests.
