# crypto-exchange

Trade BTC, ETH and SOL against play-money USD. Your limit orders match against
other users' orders in a real order book, and the fills settle to Postgres.

Go backend, React frontend.

## Run it

Write `src/.env`:

```bash
POSTGRES_DB=crypto_exchange
POSTGRES_USER=postgres
POSTGRES_PASSWORD=postgres
DATABASE_URL=postgres://postgres:postgres@localhost:5432/crypto_exchange?sslmode=disable
SERVER_HOST=127.0.0.1
SERVER_PORT=8080
JWT_SECRET=replace-with-output-of-openssl-rand-hex-32
```

The API will not start without `JWT_SECRET`.

`DATABASE_URL` is for host-side tools — `psql`, `go run ./cmd/main.go`. The
containers build their own URL from the `POSTGRES_*` vars, because inside the
compose network the host is `db`, not localhost.

Start the database, migrations and API:

```bash
docker compose -f src/docker-compose.yml up --build
```

Start the UI:

```bash
cd frontend && npm ci && npm run dev
```

A fresh database is empty and stays empty — nothing moves until someone crosses
a spread. Fill it in:

```bash
python3 scripts/market_sim.py          # bots quote and take on every market
./scripts/reset-db.sh                  # wipe it back
```

## How it works

```
POST /orders
    │  lock funds + insert the order row      one Postgres transaction
    ▼
market channel ──► matching worker · one goroutine per market, owns the book
                        │
                        ├── depth ─────────────────► stream hub ──► GET /stream
                        │
                        └── fills, cancels ──► settlement worker
                                                  │ 1. append to ledger_events
                                                  │ 2. write trades, move balances,
                                                  │    draw down the order's lock
                                                  └──► stream hub ──► GET /stream
```

- One goroutine per market owns its book. No locks, no shared mutation.
- The matching engine never sees a currency — just IDs, prices and quantities.
- Fills go to an outbox table before anything applies them. Settlement dies mid-fill, the row retries on boot.
- Boot replays events the last run owed, then cancels everything still resting.
- Every amount is an integer. Satoshis, lamports, cents, etc..
- `POST /orders` and `DELETE /orders/{id}` return 202. The worker owns the book, so you're queued. poll `GET /orders`.

## API

`*` needs `Authorization: Bearer <jwt>`.

| | Endpoint | |
|---|---|---|
| `POST` | `/users` | Register |
| `POST` | `/auth/login` | Credentials in, JWT out |
| `POST` | `/auth/logout` | |
| `GET` | `/users/me` \* | Who you are |
| `GET` | `/wallets/me` \* | Balance per currency: `available` and `locked` |
| `PATCH` | `/wallets/me` \* | Signed delta to your USD |
| `POST` | `/orders` \* | Place a limit order |
| `GET` | `/orders` \* | Your orders, with `filled_quantity` |
| `DELETE` | `/orders/{id}` \* | Cancel |
| `GET` | `/trades` \* | Your fills — one row per price level you touched |
| `GET` | `/currencies` | Codes and exponents |
| `GET` | `/markets` | Symbol, base, quote |
| `GET` | `/markets/tickers` | 24h last, open, high, low, volume, change |
| `GET` | `/markets/{symbol}/ticker` | Same, one market |
| `GET` | `/markets/{symbol}/trades` | Public tape |
| `GET` | `/orderbook/{symbol}` | Aggregated depth |
| `GET` | `/stream` | Websocket. `trade` and `depth` events, public |

Amounts on the wire are integer minor units. `price` is the exception: it's a
rate, quote minor units per one *whole* base unit. Read exponents from
`GET /currencies`

## Layout

```
src/
  cmd/                  entrypoint, recovery ordering
  internal/api/         HTTP routers, middleware, auth guards
  internal/services/    order intake, settlement, wallet, user
  internal/stores/      SQL only
  internal/market/      currency + market registry, minor-unit arithmetic
  internal/orderbook/   matching engine — currency-blind by design
  internal/stream/      websocket hub
  sql/migrations/       golang-migrate, numbered up/down pairs

frontend/src/
  lib/                  wire format, decimal conversion, reference data
  pages/                markets, trade ticket, wallet, fills
  components/           order book, tape, ticket, integration panel
  hooks/                auth, reference data, live stream, theme
```

## Tests

```bash
cd src      && go test -race ./...   # -race: the order path is concurrent by design
cd frontend && npx tsc -b
```

CI runs both halves on every push.
Run the same checks locally:

```bash
git config core.hooksPath .githooks
```
