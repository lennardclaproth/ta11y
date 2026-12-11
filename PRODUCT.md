# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users
People who want one honest picture of their money: what comes in and goes out, how their investments really perform, and how their total wealth grows. Today access is invitation-only (an email allowlist); the public landing page is written for future public users who are comparing ta11y with other personal finance apps.

## Product Purpose
ta11y (said "tally") is a personal ledger for cashflow, assets and investments. It turns the bank and broker statements people already download into tagged cashflow, a rebuilt investment portfolio with real returns, and a net worth that follows every change. Success: a person can answer "where did my money go, how did my investments do, and is my wealth growing" from one place, without keeping a spreadsheet.

## Positioning
- Full asset and wealth growth tracking: every asset class, from savings and property to crypto and the portfolio, adds up to one net worth over time, with worth separated from what was paid in.
- Cashflow, portfolio and net worth in one ledger: the same imported statements feed spending analysis, investment performance (time-weighted return, profit, dividends, costs) and net worth.
- AI works on your ledger: Claude or ChatGPT connect through the MCP connector and tag transactions, set goal purposes and write ignore rules, and read the portfolio, with the person's consent, revocable.

## Operating Context
Monthly ritual: download a CSV from the bank or broker, import it, tag and review. Supported imports: ING (bank and credit card), N26, DEGIRO (cashflow and portfolio), BrandNewDay (end-of-day prices). Amounts are in euro. Sign-in through OpenID Connect (Google first); no passwords.

## Capabilities and Constraints
- Cashflow: search, filter, tag (by row, selection or filter), ignore; monthly and per-tag analytics; ignore rules; recurring items; monthly wealth goal.
- Portfolio: positions, snapshots, time-weighted return, P&L, dividends, costs, share splits, background rebuilds from trades and daily prices.
- Assets: user-defined classes and items, daily-priced holdings (crypto), net worth snapshots, worth vs paid in per class.
- MCP connector for AI apps (changes cashflow only; reads the portfolio; no import or admin; nothing deleted).
- Undecided: when and how public sign-up opens; pricing; hosting model for public users.

## Brand Commitments
Name set as `ta11y`, lower case. Sentence-case copy, plain talk about money, no emoji, no exclamation marks, never judges spending. Visual system recorded in DESIGN.md and the "ta11y" design system.

## Evidence on Hand
- Screenshots of the running web app on mock fixtures (`VITE_USE_MOCKS`, `web/src/lib/data/fixtures`), labelled as demo data.
- No testimonials, user counts, press, benchmarks or pricing: never fabricate them.
- Brand SVG artwork (tally mark, monogram) is referenced but not in the repository; set the name in type until supplied.

## Product Principles
1. Prove with the ledger itself: show real screens and real mechanisms, not claims.
2. The person decides: rules, tags and recurring items are confirmed, nothing is guessed or deleted silently.
3. Know as little as possible about the person; keep their data theirs.
4. One honest number: amounts are labelled, units and periods stated, unknown is never shown as zero.

## Accessibility & Inclusion
WCAG 2.1 AA: 4.5:1 text contrast, visible keyboard focus, colour never the only signal for direction or status.
