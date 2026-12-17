# PO Validator

A Go REST API that checks supplier purchase orders against contracted prices before they get paid. It flags overcharges, unknown SKUs, bad quantities, malformed prices and duplicate lines, and tells you exactly how much the supplier overbilled.

I worked in a university procurement office, cross-checking purchase orders by hand in Excel. This is the check I wished we had: send an order in, get back every line that doesn't match the contract.

## Example

```bash
curl -s -X POST localhost:8080/v1/orders/validate -d '{
  "id": "PO-1042",
  "supplier": "acme-industrial",
  "lines": [
    {"sku": "BOLT-M8",     "quantity": 500, "unit_price": "0.45"},
    {"sku": "GLOVE-NITRL", "quantity": 20,  "unit_price": "9.49"},
    {"sku": "WASHER-M8",   "quantity": 500, "unit_price": "0.05"}
  ]}'
```

```json
{
  "order_id": "PO-1042", "supplier": "acme-industrial", "lines_checked": 3, "ok": false,
  "issues": [
    {"line": 2, "sku": "GLOVE-NITRL", "code": "PRICE_MISMATCH", "message": "billed 9.49, contracted 8.99",
     "billed": "9.49", "contracted": "8.99", "overcharged": "10.00"},
    {"line": 3, "sku": "WASHER-M8", "code": "UNKNOWN_SKU", "message": "no contracted price for this SKU and supplier"}
  ],
  "order_total": "439.80", "total_overcharged": "10.00"
}
```

## API

| Method | Path | What it does |
|---|---|---|
| `POST` | `/v1/orders/validate` | Check one purchase order |
| `POST` | `/v1/orders/validate-batch` | Check 1 to 100 orders; returns how many were flagged |
| `GET` | `/healthz` | Liveness: the process is up |
| `GET` | `/readyz` | Readiness: Postgres answers a ping (503 if not) |

Issue codes: `PRICE_MISMATCH`, `UNKNOWN_SKU`, `BAD_QUANTITY`, `BAD_PRICE`, `DUPLICATE_SKU`.

## Design decisions

- **Money is integer cents, never floats.** Prices arrive as decimal strings (`"9.49"`) and are parsed exactly. A JSON number like `9.49` is rejected, because by the time it reaches Go it may already be `9.4900000001`.
- **One database round trip per order.** All SKUs on an order are fetched with `WHERE supplier = $1 AND sku = ANY($2)`, so a 100-line order costs one query, not 100. A test fails if the store is called more than once.
- **Prices are scoped to the supplier.** The same SKU can have different contracted prices with different suppliers, and a test makes sure they never leak across.
- **Optional tolerance.** `PRICE_TOLERANCE_PCT` lets tiny supplier-side rounding pass. The comparison is done in integer math.
- **Strict input.** Unknown JSON fields, bodies over 1 MiB, orders over 1,000 lines and batches over 100 orders are rejected with a clear 400 or 413.
- **Errors don't leak.** A malformed order is a 400 with the reason; a database failure is a 500 that says only "internal error" (details go to the JSON log).
- **Production basics.** Structured JSON request logs with latency, server timeouts, graceful shutdown on SIGTERM, and separate liveness and readiness checks.

## Performance

Measured on the dev container (2 vCPUs), Postgres 16 running locally:

| Measurement | Result |
|---|---|
| Validate a 100-line order (in-memory store, `go test -bench`) | about 24 µs, 35 allocations |
| End-to-end `POST /v1/orders/validate`, 3 lines, Postgres, 1,000 sequential requests (`scripts/loadtest.py`) | p50 0.57 ms, p95 0.85 ms, p99 1.26 ms |

## Tests

48 test cases, mostly table-driven: money parsing edge cases, every issue code, tolerance boundaries down to one cent, request validation, HTTP status codes, body limits, batch counts, store failures, health checks, and an integration test against real Postgres (skipped unless `DATABASE_URL` is set). CI runs them with the race detector against a Postgres 16 service container.

To check that the tests actually catch bugs, I broke the code on purpose 9 ways (dropping the quantity from the overcharge, an off-by-one at the tolerance boundary, allowing 3 decimal places, not de-duplicating SKUs, accepting unknown JSON fields, leaking DB errors to the client, querying across suppliers, and more). Every change makes at least one test fail, except one that can't change behavior (`>` vs `>=` inside a branch where the prices already differ).

## Run it

```bash
# with Postgres
createdb po && psql po -f db/schema.sql -f db/seed.sql
DATABASE_URL="postgres://localhost/po?sslmode=disable" go run ./cmd/server

# without Postgres (in-memory demo prices)
go run ./cmd/server

go test ./...                                   # unit tests
DATABASE_URL=... go test -race ./...            # plus the Postgres integration test
python3 scripts/loadtest.py http://localhost:8080 1000
```

## Layout

```
cmd/server/          HTTP server, config, graceful shutdown
internal/po/         order model and the validation rules
internal/money/      exact decimal-to-cents parsing
internal/store/      price stores: Postgres and in-memory
internal/api/        handlers, request limits, logging
db/                  schema and seed data
scripts/loadtest.py  latency measurement
```
