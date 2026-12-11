# [039] MCP connector

> **Feature IDs:** 039 · **Area:** Core (user-facing) · **Status:** live when sign-in is enabled and the API's public URL is known; routes registered in `cmd/ta11y/main.go` (`registerConnectorRoutes`)
>
> **Backend packages:** `internal/connector` · `transport/mcp` · `transport/http/handlers/connector` · `internal/storage/sqlx_connector_store.go` · the tag-source half lives in `internal/cashflow`
>
> **Related features:** [009] Cashflow (the data the tools act on) · [013] Portfolio (read-only portfolio tools) · [035] Ignore rules · [038] Wealth goal (purpose) · [003] Account management (sign-in, allowlist) · [020] Web app (consent and Connected apps pages)

## Overview

A remote MCP server (streamable HTTP, official `modelcontextprotocol/go-sdk`) plus the OAuth 2.1
authorization server that guards it. The MCP endpoint is a resource server; ta11y also issues the
tokens, so no third-party identity service is involved beyond the existing sign-in.

## Data model

Four tables in the `account` schema (migration `20261211120000_mcp_connector.sql`):

- `oauth_clients` — dynamically registered public clients: name and redirect URIs (each at most
  2 KB). A client that never got a grant is swept after 7 days; one that was ever connected stays.
- `oauth_grants` — one account's consent for one client: the scopes, last use, `revoked_at`. At most
  one live grant per (account, client); this is what **Connected apps** lists.
- `oauth_codes` — authorization codes, stored as SHA-256, with the PKCE challenge, the redirect URI
  as the request named it (empty when it named none), scopes, resource, and the grant it was
  redeemed into. Single use (`consumed_at`), five minutes.
- `oauth_tokens` — access (1 h) and refresh (30 d) tokens of a grant, stored as SHA-256, revocable.

`cashflow.transactions` gains `tag_source` (`user`/`connector`), `tag_source_client_id` and
`tag_source_client_name`. Only tags are attributed — not the ignored flag or the purpose.

## OAuth flow

1. An unauthenticated MCP request gets `401` with `WWW-Authenticate: Bearer resource_metadata=…`.
2. The client reads the protected-resource metadata (RFC 9728) and the authorization-server
   metadata (RFC 8414, also served as `openid-configuration`, path-suffixed variants included).
3. It registers itself (RFC 7591): public clients only (`token_endpoint_auth_method=none`); every
   redirect URI must be `https` or loopback `http` (a loopback one matches on any port).
   Registration is capped at 10 per hour per caller and 300 per hour server-wide (429 beyond
   that). The caller is the connection's address, or — with `mcp.trusted_proxy_hops` set to the
   number of proxies in front of the API — the `X-Forwarded-For` entry the outermost one appended.
   Entries left of it come from the caller and are never used.
4. `GET /oauth/authorize` checks client, redirect URI, `response_type=code`, PKCE `S256`, scopes and
   `resource`. A bad client or redirect URI is answered on the spot; any other error goes back to
   the client's redirect. A valid request is forwarded to the web app's `/connect`.
5. `/connect` needs a session — without one the layout sends the person to sign in and back
   (`/login?redirect=…`). The API carries no return address — a sign-in always lands on the app's
   root — so the web app keeps the same-origin path in `sessionStorage` for 10 minutes and goes on
   to it once the session loads. It shows the client's self-chosen name, the scopes, and — on its
   own, as the one thing the client cannot fake — the host it redirects to.
6. Allow/Deny is `POST /oauth/consent`: a session-cookie request behind the normal origin check,
   JSON only, and the whole request is validated again. It answers where to send the browser: the
   client's redirect with a code (plus `state` and `iss`) or with `access_denied`.
7. `POST /oauth/token` exchanges the code and rotates refresh tokens.
   - The code is consumed in its own committed step before PKCE, redirect URI (required when the
     request named one), resource and allowlist are checked, so a failed attempt burns it. A code
     presented again revokes the grant it produced (RFC 6749 4.1.2), and disconnecting burns
     codes approved but not yet redeemed.
   - A rotated refresh token presented again within 30 seconds is refused without consequence
     (parallel refreshes, lost responses); later, it revokes the whole grant.
   - Narrowing `scope` on refresh narrows the access token only; the refresh token keeps its scope.
   - `POST /oauth/revoke` (RFC 7009) revokes a token; a refresh token takes its grant with it.
   - Code replays, refused codes and refresh-token reuse are logged as warnings.
8. A token is worth no more than its grant: reconnecting with fewer scopes narrows tokens
   already issued, on every MCP request and every refresh.

Scopes: `read`, `write` (always with `read`). No scope requested means both. Write tools refuse a
token without `write` with a tool error.

**Why the consent screen is in the web app:** it reuses the session guard, layout and component
library, so the API stays JSON-only and gains no HTML templates; the decision is still a
server-validated POST that a cross-site page cannot forge (origin check, `SameSite=Lax`, JSON body).
Every web-app page is served with `frame-ancestors 'none'` and `X-Frame-Options: DENY` when the API
serves the app, so the consent screen cannot be clickjacked.

## MCP endpoint

`transport/mcp` serves one shared server in **stateless** mode: no `Mcp-Session-Id`, every POST is
served on its own, `GET`/`DELETE` answer 405. The SDK still accepts clients on older protocol
versions (2024-11-05 up to 2025-11-25): their `initialize` succeeds, and later calls without a
session are served as if initialized, at the version in `Mcp-Protocol-Version`. Stateless mode is
what protocol 2026-07-28 requires. Nothing is pushed to the client. The SDK's localhost
DNS-rebinding guard is off: it would refuse tunnels and same-host proxies, and every request
already needs a bearer token, with no cookie read.

Every request resolves its bearer token through `connector.Queries.ResolveAccessToken`, which also
re-checks the sign-in allowlist and records the grant's last use (at most hourly).

Tools — read: `search_transactions`, `list_tags`, `get_tag_distribution`, `get_monthly_cashflow`,
`list_ignore_rules`; portfolio (read-only): `get_portfolio_overview`, `list_positions`,
`get_position_return`, `get_portfolio_development`, `search_portfolio_transactions`. Write: `tag_transactions`, `tag_transactions_by_filter`, `ignore_transactions`,
`ignore_transactions_by_filter`, `set_transaction_purpose`, `set_purpose_by_filter`,
`create_ignore_rule`, `apply_ignore_rule`. Descriptions and server instructions steer the model to
reuse existing tags. Selections are capped at 500 ids per call. By-filter writes are not guarded,
the same as in the web app: an empty filter matches the whole account, which their descriptions
say, and the overwriting tools are annotated as destructive.

The portfolio tools read what the web app's portfolio pages read, through `portfolio.Queries`
(`Overview`, `PositionsForAccount`, `PositionReturn`, `Development`, `Transactions`); the period
arithmetic is in `internal/portfolio/projection_metrics.go`. Figures over a period are measured
from the last snapshot before it. Paid in is value less total P&L. Time-weighted return chains the
daily returns: the portfolio's stored daily return, and for a position the day's change in P&L over
the previous day's value. Amounts are not converted: a position's currency is reported, not applied.
An unlinked position (no listing) or unpriced one (no daily figures yet: opened today, or its listing has no symbol) has no
snapshots, so it shows only its cost basis, and the overview counts both separately, as they are
today, because portfolio value and return leave them out. The development series is capped at
1000 points, and the transaction search's text filters at 200 characters.

## Code map

| Concern | Where |
| --- | --- |
| Scopes, PKCE, redirect rules, registration checks | `internal/connector/connector.go`, `authorize.go` |
| Code exchange, refresh rotation, revocation | `internal/connector/commands.go` |
| Token resolution, consent validation, connected apps | `internal/connector/queries.go` |
| Expired code/token and unused-client sweep (every 6 h) | `internal/connector/janitor.go` |
| OAuth HTTP endpoints, metadata, error mapping | `transport/http/handlers/connector/` |
| MCP server, bearer auth, tools | `transport/mcp/` |
| Public endpoints (open CORS, no origin check) | `transport/http/server.go` (`WithPublicEndpoints`), `middlewares.go` (`WithPublicCORS`) |
| Public base URL (`mcp.public_url`, `MCP_PUBLIC_URL`), proxy hops (`mcp.trusted_proxy_hops`, `MCP_TRUSTED_PROXY_HOPS`) | `internal/config/config.go` (`ConnectorBaseURL`) |
| Consent page, Connected apps page | `web/src/routes/connect/`, `web/src/routes/settings/connected-apps/` |

The connector is off — and its routes unregistered — when auth is disabled or no public URL is
known. With `server.web_dir` set the URL defaults to `auth.frontend_url` + `/api`.

## Gaps / not implemented

- Export/import ([037]) carries the tag source and the app's name, not its client id.
- A registration no signed-in person was ever shown on the consent screen, and that never
  connected, is swept after 7 days. An app that kept such an id (closed before signing in) gets
  an "unknown client_id" page and has to be removed and added again.
- Disconnecting an app does not undo the tags it set; there is no per-batch undo.
- Registration is open; the only limits are the hourly caps. With `trusted_proxy_hops` at 0
  behind a proxy, every caller shares the proxy's address and the per-caller cap acts as a
  10-per-hour global cap. Terraform sets 1 for Cloud Run (domain mapping, no load balancer);
  not yet verified against a live request.
- `openid-configuration` serves the RFC 8414 document: ta11y issues no ID tokens, so the
  OIDC-only fields are absent. MCP clients try `oauth-authorization-server` first.
- No `frame-ancestors` header in development, where Vite serves the web app.
- The client name on the consent page is self-asserted; only the redirect host is real. There is
  no list of known hosts to warn against.
- The ledger filters by source kind (you / a connected app), not by which app.
- No `offline_access` semantics: a refresh token is always issued.
- Portfolio: no sector, country, holdings, diversification or overlap tools: MarketStack has no
  holdings for the UCITS ETFs held, so #62–#65 were dropped (spike #61). No
  portfolio writes. Unlinked and unpriced positions' dividends and costs are not in the portfolio figures
  (no snapshots); they show on the position itself.
