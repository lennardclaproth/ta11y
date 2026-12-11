---
description: Create a goose migration (Postgres) for a schema change
argument-hint: "<snake_case_name> — what the schema change does"
allowed-tools: Bash, Read, Write, Edit, Grep, Glob
---

Create a migration: $ARGUMENTS

1. Confirm the change actually needs new schema. If an existing table can carry it, say so and stop.
2. Read the most recent migration in `apps/api/migrations/postgres/` to match style. Tables live in
   real schemas (`cashflow.transactions`).
3. Run `make migrate-create name=<snake_case_name>` to scaffold the file.
4. Write real `-- +goose Up` and `-- +goose Down` sections. The down path must actually reverse the
   up path.
5. Never modify an existing migration file.
6. If new tables or schemas were added, add their names to the constants in
   `apps/api/internal/storage/db.go` so `qualifyTable` handles them.
7. Verify: `git status --porcelain apps/api/migrations` shows exactly one new file, then
   `make build`. Say whether you ran the migration against a database or not.
