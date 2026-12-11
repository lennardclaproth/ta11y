# [018]–[019],[021] Platform Operations

> **Feature IDs:** 018 (observability) · 019 (bootstrap & migrations) · 021 (health & API docs) · **Area:** Platform · **Status:** refactored; not yet wired in a compiling entrypoint
>
> **Backend packages:** `internal/logging` · `internal/observability` · `transport/http` · `internal/storage` · `migrations` · `internal/bootstrap` · `internal/config`
>
> **Related features:** all features run on this plumbing · [017] Event-driven messaging

## Overview

The platform layer is the runtime foundation every feature shares:

- **[018] Observability** — each request carries a request ID + correlation ID (generated if
  absent, echoed on response headers, stored in context), Elastic APM trace/transaction/span
  IDs are pulled from the APM context, and the `logging.Logger` slog wrapper injects those IDs
  into every structured log line. An **allowlist** redaction drops any field key that is not
  explicitly permitted. APM is wired into HTTP (`apmhttp`) and SQL (`apmsql`).
- **[019] Bootstrap & migrations** — goose migrations (Postgres) are embedded; on
  startup the DB is auto-created (Postgres), migrated, and seeded with baseline reference data.
- **[021] Health & API docs** — `GET /health` reports liveness; `GET /swagger/` serves the
  Swagger UI from the generated `docs` package.

## Components

```mermaid
classDiagram
    class Server {
        -ServeMux mux
        -Router router
        +Run(ctx) error
    }
    class Router {
        +Handle(pattern, h)
        +HandleWithMiddleware(pattern, h, mw...)
    }
    class Middleware {
        +WithRequestIdentifiers()
        +WithRequestLogging(logger)
    }
    class Logger {
        <<interface>>
        +Debug(ctx, msg, fields)
        +Info(ctx, msg, fields)
        +Warn(ctx, msg, fields)
        +Error(ctx, msg, err, fields)
    }
    class Observability {
        +EnsureRequestAndCorrelationIDs()
        +AppendContextFields()
        +FilterFields()
    }
    class DB {
        +WithTx(ctx, fn) error
        +GetExecutor(ctx) ExtContext
        +qualifyTable(schema, table)
    }
    class Migrator {
        +EnsureDBExists(ctx, connStr)
        +RunMigrations(ctx, db, type)
    }
    class Bootstrap {
        +Vendors(ctx)
        +Accounts(ctx)
        +Providers(ctx, cfg)
    }
    class FeaturePackages
    class Config {
        +ReadConfig() Config
    }

    Server ..> Router : registers routes
    Server ..> Middleware : apmhttp + request IDs
    Middleware ..> Logger : request-completed log
    Middleware ..> Observability : IDs + redaction
    Logger ..> Observability : context fields + filter
    DB ..> Observability : apmsql spans (Postgres)
    Migrator ..> DB
    Bootstrap ..> FeaturePackages : seed owned data
    Server ..> Config

    note for Observability "allowlist (deny-by-default): only safe keys like\ntrace.id, request_id, account_id... reach logs/labels"
    note for DB "tx-in-context: WithTx stashes *sqlx.Tx; GetExecutor uses tx or pool.\nqualifyTable: schema.table"
```

## Startup sequence

```mermaid
sequenceDiagram
    autonumber
    participant M as main (composition root)
    participant CFG as config
    participant DB as storage.DB
    participant MIG as migrations.Migrator
    participant BS as bootstrap
    participant SRV as http.Server

    M->>CFG: ReadConfig (YAML + env overlay, export ELASTIC_APM_* env)
    M->>DB: NewDB(connStr) — Postgres via apmsql
    M->>MIG: EnsureDBExists (creates the database if absent)
    M->>MIG: RunMigrations (goose Up, embedded FS)
    M->>BS: Vendors → Accounts → Providers (idempotent seed)
    M->>M: recoverInterruptedWork (fail imports / catalogue seeds a restart cut off)
    M->>SRV: NewServer + Run (apmhttp + request IDs, graceful shutdown)
    M->>M: drainBus (≤4s) before the deferred closes
```

## Request through middleware

```mermaid
sequenceDiagram
    autonumber
    actor Client
    participant RID as WithRequestIdentifiers (global)
    participant APM as apmhttp.Wrap
    participant MUX as ServeMux (route)
    participant LOG as WithRequestLogging (per route)
    participant H as handler

    Client->>RID: HTTP request
    RID->>RID: ensure request_id + correlation_id (ctx + response headers)
    RID->>APM: next
    APM->>APM: start APM transaction (skipped for /ws/accounts/*)
    APM->>MUX: next
    MUX->>LOG: matched route
    LOG->>H: next
    H-->>LOG: status + bytes
    LOG->>LOG: log "request completed" with trace.id/correlation_id (redacted)
    LOG-->>Client: response + X-Request-ID, X-Correlation-ID
```

## Database wrapper & schema mapping

`storage.DB` embeds `*sqlx.DB`; Postgres is the only database. Schema/table names are
constants in `db.go`; `qualifyTable` joins them (`cashflow.transactions`). Schemas: `vendor`,
`account`, `import`, `cashflow`, `portfolio`, `marketdata`, `assets`, `wealthgoal`.

- **Transactions:** `WithTx(ctx, fn)` stashes a `*sqlx.Tx` in context; every store calls
  `GetExecutor(ctx)` to transparently use the tx or the pool.
- **Driver:** opens via `apmsql.Open` (SQL spans under the APM transaction).
- **Unique violations:** `isUniqueViolation` detects pq `23505` so
  stores can map to typed `…AlreadyExists` errors (and bootstrap can treat re-runs as idempotent).

## Migrations

- Embedded via `//go:embed postgres`. A single consolidated init migration
  (`20260604120000_init.sql`) creates the schemas and tables; incremental files follow.
- `EnsureDBExists` creates the database if absent; `RunMigrations` runs `goose Up`.
  Migrations are **append-only** — never edit an existing file; add a new timestamped one.

## Bootstrap seeding

| Seeder | Seeds | Idempotency |
| --- | --- | --- |
| `Vendors` | the `SupportedVendors` allow-list | skips `ErrVendorAlreadyExists` |
| `Accounts` | one default account (fixed UUID, name "Lennard Claproth") | `account.Queries.GetByID` first; tolerates `ErrAccountAlreadyExists` |
| `Providers` | API providers per configured key + the manual `brandnewday` provider | relies on provider dedupe; skips providers with no keys |

Bootstrap should respect feature ownership when seeding data: account rows go through the
`account` package, vendors through `vendor`, and providers through `marketdata`. New startup
wiring should not bypass the owning package by calling storage directly. Event behavior should
come from the feature-level function used for the seed.

During the refactor, if a bootstrap-specific feature function does not exist yet, leave that
gap explicit rather than adding a new function only to wire startup.

## Configuration

`config.yaml` from the working dir, or the file named by `CONFIG_PATH`, overlaid with
environment. A set variable wins over the file; a blank one is ignored. Lists are
comma-separated.

| Area | YAML keys | Env overlay |
| --- | --- | --- |
| server | `environment`, `port`, `cors_allowed_origins`, `web_dir` | `SERVER_ENVIRONMENT`, `PORT`, `CORS_ALLOWED_ORIGINS`, `WEB_DIR` — a set `web_dir` serves the web app at `/` and moves the API under `/api` ([036]) |
| database | `connection_string` | `DATABASE_URL` |
| logging | `level` | `LOG_LEVEL` |
| auth | `frontend_url`, `cookie_domain`, `allowed_emails`, `providers.<slug>.redirect_url` | `AUTH_FRONTEND_URL`, `AUTH_COOKIE_DOMAIN`, `AUTH_ALLOWED_EMAILS`, `<SLUG>_REDIRECT_URL`; credentials env-only (`<SLUG>_CLIENT_ID`/`_SECRET`) |
| marketdata | `max_seed_pages` | `MARKETDATA_MAX_SEED_PAGES` |
| apm | `server_url`, `service_name`, `environment`, `secret_token`, `verify_server_cert`, `log_level`, `transaction_sample_rate` | exported as `ELASTIC_APM_*` (these configure the implicit default tracer) |
| providers | `marketstack.base_uri`, `alphavantage.base_uri` | **API keys env-only**: `MARKETSTACK_API_KEY`, `ALPHA_VANTAGE_API_KEY` (comma-separated, deduped) |
| disk_storage | `base_path` | `DISK_STORAGE_PATH` |

There is **no** `agent.enabled` / agent config (it was removed with the jobs subsystem).

## Health & API docs

| Route | Behavior |
| --- | --- |
| `GET /health` | `200 {"status":"ok"}` |
| `GET /swagger/` | Swagger UI via `httpSwagger.WrapHandler` over the generated `docs` package |

Both go through request-identifier + request-logging middleware. The `docs/` package
(`docs.go`, `swagger.json`, `swagger.yaml`) is **generated** (`make swagger`, currently
`-g cmd/server/main.go`) — never hand-edit it. The hand-authored overview is this
`docs/features/` set + `FEATURES.md`.

## Code map

| Path | Responsibility |
| --- | --- |
| `internal/logging/{logger,slog_logger}.go` | `Logger` interface + JSON slog impl (injects context fields, applies redaction) |
| `internal/observability/{context,trace,redaction}.go` | Request/correlation IDs, APM trace extraction + W3C propagation, allowlist redaction |
| `transport/http/{server,router,middlewares,writer,codec}.go` | `Server`/`Router`, middleware, response writer (+hijack), codec helpers |
| `transport/http/handlers/health.go` | `/health` |
| `internal/storage/db.go` · `errors.go` | `DB` wrapper, tx-in-context, schema/table constants, `qualifyTable`, `isUniqueViolation` |
| `migrations/migrator.go` + `migrations/postgres/*_init.sql` | Embedded goose runner + schema |
| `internal/bootstrap/{vendors,accounts,providers}.go` | Startup seeding |
| `internal/config/config.go` | YAML + env config, APM env export, validation |

## Refactor state / not implemented

- **Single-instance assumption.** The event bus, the websocket hub and import uploads on
  `disk_storage.base_path` are per process, and start-up recovery fails other instances'
  unfinished work. Running more than one instance at a time is not supported.
