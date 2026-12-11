# [003] Account Management

> **Feature ID:** 003 · **Area:** Core (user-facing) · **Status:** refactored; not yet wired in a compiling entrypoint
>
> **Backend packages:** `internal/account` · `transport/http/handlers/account` · `transport/messaging/handlers/{portfolio,assets}` · `internal/storage/sqlx_account_store.go`
>
> **Related features:** [002] CSV imports · [009] Cashflow · [013] Portfolio · [024] Assets · [017] Event-driven messaging

## Overview

The `account` aggregate is the canonical scope every other feature hangs off. An account
is a named entity with an optional external identity (e.g. Google / Entra ID); cashflow,
portfolio, assets, and importer all reference it by ID. The feature is deliberately small:

- **Write:** create an account (`POST /accounts`).
- **Read:** look one up / test existence (`Exists`, `GetByID`) — consumed by other features
  as a collaborator, not (currently) exposed as a list endpoint.

Account creation is the system's central **fan-out trigger**: it publishes `account.created`,
and each feature creates its own per-account projection row in response (see [Events](#events)).

## Domain model

```mermaid
classDiagram
    class Commands {
        -CommandStore c
        -eventbus.Bus b
        +Create(ctx, id, externalID, name) UUID
    }
    class Queries {
        -QueryStore qs
        +Exists(ctx, id) bool
        +GetByID(ctx, id) Account
    }
    class CommandStore {
        <<interface>>
        +Create(ctx, acc) error
    }
    class QueryStore {
        <<interface>>
        +Exists(ctx, id) bool
        +GetByID(ctx, id) Account
    }
    class Account {
        +UUID ID
        +string ExternalID
        +string Name
        +time CreatedAt
        +time UpdatedAt
    }
    class SQLXAccountStore

    Commands ..> CommandStore : persists via
    Commands ..> Account : creates
    Commands ..> eventbus.Bus : publishes account.created
    Queries ..> QueryStore : reads via
    CommandStore <|.. SQLXAccountStore
    QueryStore <|.. SQLXAccountStore

    note for Account "NewAccount validates name (required), generates ID if absent"
    note for SQLXAccountStore "maps unique-violation to ErrAccountAlreadyExists"
```

## Data model

`account.accounts` is a root table (no FKs). It is referenced 1:1 by each feature's
per-account projection, all of which cascade-delete with the account.

```mermaid
erDiagram
    ACCOUNTS ||--o| CASHFLOW_ACCOUNTS  : "account_id (CASCADE)"
    ACCOUNTS ||--o| PORTFOLIO_ACCOUNTS : "account_id (CASCADE)"
    ACCOUNTS ||--o| ASSETS_ACCOUNTS    : "account_id (CASCADE)"
    ACCOUNTS ||--o{ LISTINGS           : "account_id (SET NULL)"

    ACCOUNTS {
        uuid id PK
        string external_id "nullable"
        string name UK "NOT NULL, unique"
        timestamptz created_at
        timestamptz updated_at
    }
    CASHFLOW_ACCOUNTS {
        uuid id PK
        uuid account_id FK "NOT NULL, unique"
    }
    PORTFOLIO_ACCOUNTS {
        uuid id PK
        uuid account_id FK "NOT NULL, unique"
        bool building "rebuild lock"
    }
    ASSETS_ACCOUNTS {
        uuid id PK
        uuid account_id FK "NOT NULL, unique"
    }
    LISTINGS {
        uuid id PK
        uuid account_id FK "nullable"
    }
```

Physical name: `account.accounts`. Uniqueness is
enforced on **`name`** (not `external_id`). There is no status column — an account has no
lifecycle/state machine.

## Create + fan-out flow

```mermaid
sequenceDiagram
    autonumber
    actor Client
    participant H as HTTP handler (Create)
    participant C as account.Commands
    participant S as SQLXAccountStore
    participant B as eventbus.Bus

    Client->>H: POST /accounts {name, external_id?}
    H->>H: validate (name required, <=255)
    H->>C: Create(name, externalID)
    C->>S: Create(account)
    S-->>C: ok (or ErrAccountAlreadyExists on name clash)
    C->>B: Publish(account.created, {AccID})
    C-->>H: account ID
    H-->>Client: 201 {id}

    Note over B: async — each feature projects the new account
    participant PP as portfolio AccountCreatedHandler
    participant AP as assets AccountCreatedHandler
    B->>PP: account.created
    PP->>PP: portfolio.Commands.CreateAccount (projection + build lock)
    B->>AP: account.created
    AP->>AP: assets.Commands.CreateAccount (projection)
```

## Deletion (erasure)

`DELETE /accounts/{account_id}` (admin only) is how a person's erasure request is carried
out ([041]). `SQLXAccountStore.Delete` runs in one transaction: it removes the account's
portfolio transactions and `import.imports` rows first, because their foreign keys only null
the link (a manual trade has no import to cascade with), then the account row, which cascades to sessions, identities, OAuth grants and tokens, the cashflow, portfolio
and assets projections with everything under them, and the wealth goal. An administrator
cannot delete the account they are signed in with. The allowlist is separate: an address left
on it signs in again to a new, empty account. The bootstrapped default account is seeded
again on the next start. An import still running for the account fails once its rows are gone.
The store hands back the stored uploads of unfinished imports, and `account.deleted` carries them
to the importer, which removes the files; the notify hub closes the account's websockets and
refuses any that register later. If the event cannot be published the account is still
deleted, the request still succeeds, and the failure is logged (`ErrDeletionNotAnnounced`).
Database backups keep erased rows for up to 7 days.

## Validation & error mapping

| Condition | Error | HTTP status |
| --- | --- | --- |
| Empty/whitespace name | `ErrAccountNameRequired` (domain) / transport `isValid` | 400 |
| Name > 255 chars | transport `isValid` | 400 |
| Name already taken | `ErrAccountAlreadyExists` (unique violation on `name`) | 409 |
| Delete: unknown account | `ErrAccountNotFound` | 404 |
| Delete: the caller's own account | `ErrCannotDeleteOwnAccount` | 409 |
| Anything else | — | 500 |

`external_id` is free-form and optional; it is not format-validated and not unique.

## Events

| Topic | Constant | Payload | Published when | Consumers (current code) |
| --- | --- | --- | --- | --- |
| `account.created` | `account.TopicCreated` | `Created{AccID uuid.UUID}` | after a successful insert | portfolio projection, assets projection |
| `account.deleted` | `account.TopicDeleted` | `Deleted{AccID uuid.UUID, Uploads []string}` | after a successful delete | notify hub: closes the account's websockets (1008 `account_deleted`); importer: removes the unfinished uploads |

**Intended vs. implemented fan-out.** `FEATURES.md` describes the fan-out reaching
portfolio, cashflow, assets, **and** importer. In the refactored tree only **portfolio**
and **assets** `account.created` handlers exist; the `cashflow.accounts` projection table
exists but nothing populates it yet, and the importer has no account-projection handler in
the new structure. See [Refactor state](#refactor-state).

## Code map

| Path | Responsibility |
| --- | --- |
| `internal/account/account.go` | `Account` aggregate + `NewAccount` validation |
| `internal/account/commands.go` | `Commands.Create` (publishes `account.created`) + `CommandStore` |
| `internal/account/queries.go` | `Queries.Exists`/`GetByID` + `QueryStore` |
| `internal/account/events.go` | `TopicCreated` + `Created` payload |
| `internal/account/errors.go` | `ErrAccountNotFound` / `ErrAccountAlreadyExists` / `ErrAccountNameRequired` |
| `transport/http/handlers/account/create.go` | `POST /accounts` handler + DTOs + error mapping |
| `transport/http/handlers/account/delete.go` | `DELETE /accounts/{account_id}` (admin only) |
| `internal/storage/sqlx_account_store.go` | `SQLXAccountStore` implementing both store interfaces |
| `internal/bootstrap/accounts.go` | Seeds a default account on startup through `account.Commands`/`account.Queries` |
| `transport/messaging/handlers/{portfolio,assets}/account_created.go` | Projection subscribers |

## Refactor state

- `account.NewCommands` now exposes the write side for composition, but no compiling entrypoint
  currently serves `POST /accounts`.
- **Bootstrap seeding** goes through `account.Commands` and follows its event behavior when it
  creates the default account.
- `POST /accounts`, `GET /accounts` and `DELETE /accounts/{account_id}` are served, all
  admin only.
- **Not implemented:** updating an account; self-service deletion.
