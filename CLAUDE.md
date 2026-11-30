# crypto-exchange

A paper cryptocurrency exchange. Go backend in `src/`, React + TypeScript
frontend in `frontend/`, Postgres via `src/docker-compose.yml`.

## Commands

```bash
# Backend (from src/)
go build ./...
go vet ./...
go test ./...              # -race for the concurrent order path
gofmt -w .

# Frontend (from frontend/)
npm ci
npx tsc -b                 # typecheck
npm run dev                # vite dev server
npm run build

# Database
docker compose -f src/docker-compose.yml up -d
```

`.githooks/pre-push` runs build, vet, test and typecheck before every push, so
CI should rarely be the first place a failure shows up. Enable it with:

```bash
git config core.hooksPath .githooks
```

## Conventions

- **Amounts are integer minor units everywhere** — storage, wire, and in
  memory. Cents for USD, satoshis for BTC. No floats, no decimal strings in
  business logic. `price` is the one exception to the phrase: it is a rate,
  quote minor units per one *whole* base unit.
- **Commits follow Conventional Commits.** `git config commit.template
  .gitmessage` puts the checklist in the editor.
- **Tests ship in the same commit as the code they cover.**
- **Delete dead code rather than commenting it out.** `git log -S '<string>'`
  finds anything that ever existed.

## Layout

```
src/
  internal/api/           HTTP routers, middleware, auth guards
  internal/services/      order intake, wallet, user
  internal/stores/        SQL only
  internal/market/        currency + market registry, minor-unit arithmetic
  internal/orderbook/     matching engine — currency-blind by design
  sql/migrations/         golang-migrate, numbered up/down pairs

frontend/
  src/lib/                wire format, decimal conversion, reference data
  src/pages/              route-level screens
  src/components/         shared UI
  src/hooks/              auth, reference data, theme
```

The seam between them is the HTTP wire format, and it is the one place a
change on your side can break mine. Amounts crossing it are integer minor
units — see Conventions above.
