# [041] Legal pages

> **Feature IDs:** 041 · **Area:** Web (public) · **Status:** live as drafts at `/privacy`, `/terms`, `/contact`
>
> **Frontend:** `web/src/routes/{privacy,terms,contact}/+page.svelte` · `templates/legal-page` ·
> `molecules/legal-links` · `web/src/lib/data/operator.ts` · `isPublicPath` in `services/auth.ts`
>
> **Related features:** [040] Landing page · [020] Web app · [030] Authentication · [039] MCP connector

## Overview

A privacy statement, terms of use and a contact page, readable without signing in and linked
from the footer of the landing page, the sign-in page and each other. ta11y is operated by a
natural person, so there is no company registration to publish.

## Decisions

- Terms are shown, not accepted: nothing is recorded at sign-in.
- Data is kept while the account exists; erasure is on request through the contact address,
  because there is no self-service account deletion.
- Only strictly necessary cookies (`mft_session`, `mft_auth_flow`), so there is no cookie banner.
- Every page carries a **Draft** notice (`draft` on `LegalPageTemplate`) until the texts have
  been reviewed.

## Routing

`publicPaths` in `services/auth.ts` lists the pages anyone may read: `/` and the three legal
pages. The root layout renders them at once whatever the session, and the 401 handler in
`accountStore` never redirects from them.

## Keeping the texts true

The texts describe what the code does. Change them in the same task when any of these change:
what is stored (migrations), what may be logged (the key allowlist in
`internal/observability/redaction.go`), backup retention (`deploy/terraform/sql.tf`), the cookies (`transport/http/cookies.go`), session length
(`auth.session_ttl`), hosting region (`deploy/terraform`), who receives data (identity providers,
the MCP connector's scope), or what is logged about sign-ins.

## Gaps

- Operator name, contact email and log retention are placeholders in `operator.ts` and the
  privacy statement; the pages stay drafts until they are filled in and reviewed.
- Erasure is an administrator action (`DELETE /accounts/{account_id}`, [003]) with no screen
  yet; the address must also come off `auth.allowed_emails`.
- No record of processing activities or data breach procedure exists yet; both are the
  operator's documents, not code.
- The MarketStack and Alpha Vantage licence terms have not been checked for showing prices to
  public users or for attribution.
- No self-service deletion, no recorded acceptance, no translations.
