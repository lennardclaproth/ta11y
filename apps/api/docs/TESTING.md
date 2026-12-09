# Testing

This backend uses the standard library `testing` package only — no assertion or
mocking frameworks. Tests fall into three tiers.

## Tiers

| Tier | Tests | Location | Infrastructure |
| --- | --- | --- | --- |
| **Unit** | One package in isolation, collaborators replaced with hand-written fakes and the in-memory event bus. | Co-located `*_test.go` next to the code. | None. |
| **Integration** | A feature/store against a **real, migrated database**. | `apps/api/test/` (`package integration`), behind the `integration` build tag. | SQLite, in-process. Postgres 16 via Testcontainers (needs Docker), or `TA11Y_TEST_POSTGRES_DSN`. |
| **End-to-end** | The **real server binary**, driven over HTTP. | `apps/api/test/`, same package and tag. | The built binary + a throwaway SQLite DB. No Docker. |

**Unit tests live next to the package they exercise.** Integration and
end-to-end tests live together under `apps/api/test/`, separate from the code
under test.

## Separation: build tags

Everything under `apps/api/test/` starts with the build constraint:

```go
//go:build integration
```

- `go test ./...` (and `make test`) compiles **without** the tag, so the `test/`
  package contains no buildable files and is skipped — unit tests stay fast and
  infrastructure-free.
- `go test -tags=integration ./...` (and `make test-integration`) includes it.

## Running

```sh
make test              # unit only (fast, no infra) — the default
make test-integration  # integration + e2e (SQLite + Postgres container, real server binary)
make test-all          # both
```

`make test-integration` needs a running Docker daemon (Docker Desktop on
Windows/macOS) for the Postgres subtests, unless `TA11Y_TEST_POSTGRES_DSN` is set;
SQLite and end-to-end tests need no Docker (modernc.org/sqlite is pure Go). CI
additionally runs with `-race`; the race detector needs a C toolchain, so it is
left out of the local Make target to keep it dependency-free on Windows.

## Harnesses

Both live in `apps/api/test/harness_test.go`.

### In-process database (storage-level integration)

`newSQLiteDB(t)` opens a throwaway SQLite database in a temp dir using the
**same** `storage.NewDB` constructor and the **same embedded migrations**
(`migrations.GetFS`) the server uses at startup, run through a quiet goose
provider. `eachDialect(t, fn)` runs the body as a subtest per dialect:

```go
func TestThing(t *testing.T) {
    eachDialect(t, func(t *testing.T, db *storage.DB) {
        store := storage.NewSQLXAccountStore(db)
        // ... exercise the store against a real DB ...
    })
}
```

`eachDialect` runs **SQLite** and **Postgres** for every test body, so both
dialects the store code branches on via `qualifyTable` are covered. The Postgres
server comes from, in order:

1. `TA11Y_TEST_POSTGRES_DSN`, when set — any reachable server:

   ```sh
   TA11Y_TEST_POSTGRES_DSN="postgres://admin:…@127.0.0.1:5432/postgres?sslmode=disable" \
     go test -tags=integration ./test/...
   ```

2. Otherwise a Testcontainers `postgres:16-alpine` container (production runs
   Cloud SQL Postgres 16), started on first use and shared by the whole test
   binary, terminated when the run ends (Ryuk reaps it if the run is killed).
   Its port is published on `127.0.0.1` only, since it uses the module's default
   credentials. Ryuk is left at Testcontainers defaults, which publish its
   control port on all host interfaces for the length of the run.

Either way `newPostgresDB(t, dsn)` creates a throwaway database per test, migrates it
with the embedded Postgres migrations, and drops it on cleanup — the Postgres
mirror of what the SQLite temp file does. The DSN takes the same URL form as the
server's `database.connection_string`; the database it names only has to exist
and allow `CREATE DATABASE`.

If the variable is unset and the container cannot start (Docker not running),
the `postgres` subtests **skip with the cause** — start Docker or set the
variable — so a run that covered one dialect never reads as if it covered both.
The start is attempted once per run, not per test. When **`CI`** is true
(anything `strconv.ParseBool` accepts: `true`, `1`, `True`, …) they **fail** instead, so Postgres coverage cannot silently drop out of the pipeline.

**Podman:** set `TESTCONTAINERS_RYUK_DISABLED=true`. Ryuk cannot create its
container on Podman's network (`unable to find network with name or ID bridge`),
so every `postgres` subtest would skip. Without Ryuk, the `TestMain` teardown
still terminates the container, so a normal run leaves nothing behind; a killed
run can leave it running — remove it with `docker rm -f <id>` or `podman rm -f <id>`.

Raw SQL in a test (seeds, counts) must name tables per dialect, as the stores do:
`table(db, storage.SchemaCashflow, storage.TableAccounts, "cashflow_accounts")`
gives `cashflow.accounts` on Postgres and `cashflow_accounts` on SQLite. Prefer
seeding through a store where one exists.

Note: the harness uses a temp **file** DB, not `:memory:`. A `modernc/sqlite`
`:memory:` database is per-connection, so migrations applied on one pooled
connection would be invisible to the next.

### Spawned server (end-to-end, black-box)

`startServer(t)` builds the application binary once per run, launches it against
a throwaway SQLite DB on a free port with a generated `config.yaml`, waits for
`GET /health`, and kills the process on cleanup. Tests then drive it over real
HTTP:

```go
func TestHTTPEndpoints(t *testing.T) {
    ts := startServer(t)
    status, body := ts.get(t, "/vendors")
    // ... assert on the HTTP response ...
}
```

This is true black-box testing of the real `cmd/ta11y` binary, so
it requires **no production code change** — the trade-off is that it is slower
than an in-process handler (process build + startup + migrations + bootstrap)
and asserts through HTTP rather than reaching into internal state. The APM agent
is disabled in the child via `ELASTIC_APM_ACTIVE=false`.

## Fixtures

Co-locate fixtures in a `testdata/` directory (the Go toolchain ignores
`testdata/`, and the test binary runs with its working directory set to the
package directory, so `os.ReadFile("testdata/...")` works). Captured
external-API responses (e.g. the existing market-data JSON) belong here when the
tests that consume them are written.

## External services and async flows

- **External HTTP** (market-data providers) must never be hit live. Serve a
  captured fixture from `httptest.NewServer` and point the provider's base URI at
  it.
- **Event bus** dispatch is asynchronous. Synchronize on outcomes (poll an
  endpoint, or subscribe to the terminal event and wait) rather than sleeping.

## Postgres (what is left)

The storage tier runs on both dialects, locally and in CI (the CI runner has
Docker, so Testcontainers provides the server). **End-to-end** tests are still
SQLite-only; covering them means pointing the spawned server's generated config
at Postgres instead.
