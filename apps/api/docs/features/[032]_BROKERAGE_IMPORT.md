# [032] Brokerage import

> **Feature ID:** 032 · **Area:** Core (user-facing) · **Status:** implemented
>
> **Backend packages:** `internal/importer` · `internal/cashflow` · `internal/portfolio` · `internal/marketdata` · `transport/http/handlers/importer`
>
> **Frontend:** `web/src/lib/components/organisms/import-dialog` · `web/src/lib/components/organisms/cashflow-import-dialog` · `web/src/lib/components/molecules/activity-trail` · `web/src/lib/services/importer.ts`
>
> **Related features:** [002] CSV imports · [009] Cashflow · [013] Portfolio · [005] Market data · [001] Realtime updates

## Overview

A monthly broker account statement is one file with two audiences: the money movements
belong in Cashflow, the trades belong in Portfolio. This feature makes that one
handling — an import panel reachable from both pages — and makes repeating it safe,
because consecutive exports overlap. A bank statement (ING, N26) has one audience,
Cashflow, and gets its own panel there.

## Domain

**One upload, two destinations.** The panel posts the same file to
`POST /imports/cashflow` and `POST /imports/portfolio`. They stay two independent
imports on purpose: each has its own parser, its own lifecycle and its own counters,
and one can be refused while the other succeeds. The panel polls both and reports them
side by side. Nothing is rolled back when only one half lands; re-uploading is safe.

**Overlap is recognised on content, not position.** Deduplication still keys on the row
`checksum`, but the checksum no longer contains the CSV line number — in next month's
export every row sits on a different line. It contains a *dedup sequence* instead: how
often that exact content occurred inside the same file (`importer.DedupSequencer`). A
row carried over from the previous export produces the same checksum and is counted as
already imported; two genuinely identical rows in one export produce sequences 1 and 2
and stay two transactions. The line number is still stored and still orders rows that
share a day.

The content the sequence is taken over is exactly what the checksum digests, and no more:
`TransactionData.DedupKey` on both sides is the one definition, and the processors
sequence on it. A key that separated rows the checksum cannot separate would give both of
them sequence 1 and therefore the same checksum, and one would be dropped as a duplicate.
On the cashflow side that content includes the row's note, which carries DEGIRO's
`Order Id`; the portfolio side has no equivalent field in the checksum and does not use
one.

**Existing transactions are not converted.** The checksum formula changed, so rows
imported before this feature keep their old checksums. They are not re-detected, and
nothing migrates them.

**Linking is exact.** Every portfolio rebuild re-links positions to listings, so adding
a listing and running **Rebuild portfolio** links transactions that were imported
earlier. The match is `marketdata.Queries.ListingByIdentity`: the exact ISIN, or the
exact symbol when the instrument has no ISIN. A present-but-unknown ISIN does **not**
fall back to the symbol, and no match leaves the position unlinked rather than
attaching it to a near neighbour. An unlinked position is still a position; it just
contributes no market value.

**Products without a listing are named.** A completed portfolio import reports the
distinct instruments it brought in that no listing matches, so they are visible instead
of silently missing from performance. The list is derived at read time from the
import's transactions, so it is always current.

## Reading an import

`GET /imports/{import_id}` returns one import's status, its counters
(`total_rows` / `imported` / `duplicates` / `failed`), a classified `reason`, and —
for a completed portfolio import — `unlinked_products`. It is scoped to the session's
account: another account's import, and an import with no account (EOD uploads are
listing-scoped), are reported as `404`.

`reason` is `file_not_recognised` when the vendor's parser refused the whole file because
its headers are not the ones that export carries (`parsers.ErrMissingHeader`). That
deserves a different answer than a generic failure — a different file, not a retry — so
the panel says so and reports that nothing was changed. Nothing else is classified that
way: a read failure on the server stays a generic failure, which is the one the user can
usefully retry. The DEGIRO and N26 parsers check their headers; ING requires `Date`,
`Name / Description`, `Debit/credit` and `Amount (EUR)` (a leading byte order mark is
stripped first).

**ING credit card statement.** The ING parser also reads ING's credit card export. A
header with a `Card number` column and no `Account` column marks it (names compared
ignoring case and spaces); that variant reads dates as `2006-01-02` and amounts as
`1,160.00` (commas only between groups of three), and stores rows with account type
`credit` instead of `checking`. Amounts are parsed whole in both variants: anything that
is not a plain number after cleaning (`3.39abc`, `1 160.00`, empty, a bank `1.234,56`)
fails the row. A sign is ignored; `Debit/credit` alone sets the direction.

The card number is never stored. The column is not read, and whenever the header has a
card number column — even in a file read as the bank format — every `Card number: …`
label with its number is cut from the note, and any remaining run of 13–19 digits in
the note or description is masked to its last four. Rows dedup like bank rows: the
redaction is the same on every import, so an overlapping export is recognised.
Settlements ("Transfer to credit card", "AFLOSSING") are ordinary rows.

`failed` counts the rows an ING or N26 statement contains but its parser could not read
— a bad date, amount or direction. The cashflow `CsvParser` yields every row with its
error rather than dropping it, and the processor counts it while importing the rest.

The stored upload is removed once an import reaches a terminal state: the rows have
been taken over by the target feature and nothing reads the file again.

## Panel

The panel is `organisms/import-dialog`: a two-step dialog whose form (account +
file) becomes a result. Its `molecules/activity-trail` shows the four steps —
File → Cashflow → Portfolio → Performance — as a route before anything runs, then
fills them in one by one. Reachable from **Import CSV** on Cashflow and on Portfolio;
both open the same dialog.

The performance step reports that the rebuild *started*, not that it finished: the
rebuild is kicked off by the completed portfolio import ([013]) and runs on its own, so
the panel does not claim a finish it cannot observe.

**Bank statements.** **Import CSV** on Cashflow opens `organisms/cashflow-import-dialog`
instead: a bank account (vendors of type `bank`) and a file, posted to
`POST /imports/cashflow` only. Its trail is File → Cashflow → Recurring; the recurring
step reports that matching *started*, because linking rows to confirmed recurring items
([033]) runs on `import.completed`. A file the bank's parser refuses goes back to the form
as the wrong export. A link in the panel hands a DEGIRO statement to the brokerage panel.
Portfolio's **Import CSV** still opens the brokerage panel directly.

## Code map

| Path | Responsibility |
| --- | --- |
| `internal/importer/sequence.go` | `DedupSequencer` — the occurrence count that replaced the line number |
| `internal/importer/queries.go` | Read side: one import's result, `FailureReason` |
| `internal/importer/{cashflow,portfolio}/processor.go` | Stamp the sequence; classify a header mismatch as the wrong export |
| `internal/importer/{cashflow,portfolio}/parsers/errors.go` | `ErrMissingHeader` — the one parse failure that means "wrong file" |
| `internal/importer/cashflow/parsers/{ing,n26}.go` | Bank statement parsers; unreadable rows are yielded with their error |
| `internal/cashflow/transaction.go`, `internal/portfolio/transaction.go` | Checksum over content + sequence |
| `internal/marketdata/queries.go` | `ListingByIdentity` — exact ISIN, else exact symbol |
| `internal/portfolio/builder.go` | Position → listing linking on every rebuild |
| `internal/portfolio/queries.go` | `UnlinkedProducts` for one import |
| `transport/http/handlers/importer/get.go` | `GET /imports/{import_id}` |
| `web/src/lib/components/organisms/import-dialog/` | The brokerage panel |
| `web/src/lib/components/organisms/cashflow-import-dialog/` | The bank statement panel |
| `web/src/lib/services/importer.mock.ts` | Fixture-mode stand-in for the pipeline |

## Gaps / not implemented

- **Only DEGIRO for brokerage.** ING and N26 have cashflow parsers only, so they are
  offered in the bank statement panel and not in the brokerage one.
- **DEGIRO rows that do not parse are not counted.** Both DEGIRO parsers still skip such a
  row, so `failed` stays 0 for a brokerage import; only ING and N26 count them.
- **Settlements count until a rule ignores them.** A credit card settlement and the bank
  transfer that pays it are both imported, so gross totals are inflated until an ignore
  rule ([035]) catches them.
- **Two cards, one account.** Identical purchases on the same day with two cards,
  imported as separate files into one account, have the same identity (the card number is
  not part of it), so the second is skipped as a duplicate.
- **ING reads the English export only.** The Dutch headers (`Datum`, `Af Bij`, …) are
  refused as the wrong file.
- **No count of recurring links.** The import result does not say how many rows were
  linked to a recurring item, so the panel only says that matching started.
- **No import history.** The result is not retrievable once the panel is closed —
  `GET /imports/{import_id}` needs the id, and nothing lists past imports.
- **No post-processing.** Imported rows cannot be edited, merged, or rolled back.
- **Listings stay manual.** Nothing is created automatically, and there is no screen to
  pick a listing per transaction; the route is Listings → Rebuild portfolio.
- **No prices from the export.** A linked listing gets its history from its provider;
  nothing is derived from the statement.
