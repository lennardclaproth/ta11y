---
paths:
  - "apps/api/migrations/**"
---

# Migrations (goose, Postgres)

Schema changes are timestamped goose files in `apps/api/migrations/postgres/`: one from-scratch
init plus incremental files. Tables live in real schemas (`portfolio.accounts`, `assets.classes`).

## Hard rules

- **Do not modify an existing migration.** Add a new timestamped one.
- Only create migrations when the task explicitly calls for a schema change.
- `make migrate-create name=<n>` scaffolds; `make migrate-up` / `make migrate-down` /
  `make migrate-status` need `DATABASE_URL`.
- In dev the app auto-creates the database and migrates on startup, so a new file is picked up by
  `make run`.
- Write a real `-- +goose Down` — the down path is exercised by `make migrate-down`.
