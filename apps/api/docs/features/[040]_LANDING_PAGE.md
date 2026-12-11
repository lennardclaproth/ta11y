# [040] Landing page

> **Feature IDs:** 040 · **Area:** Web (public) · **Status:** live at `/`
>
> **Frontend:** `web/src/routes/+page.svelte` · `web/src/routes/+layout.svelte` ·
> `templates/landing-page` · `organisms/landing-chapter` · `web/static/landing/`
>
> **Related features:** [020] Web app · [030] Authentication

## Overview

A signed-out visitor who opens the root sees what ta11y does before signing in. The page is
built around three questions, each answered by an annotated capture of the page that answers
it — Cashflow, Portfolio, Assets — then the MCP connector ([039]), what ta11y never asks for,
and a closing sign-in. Every call to action goes to `/login`; there is no sign-up, because
access is still invitation-only.

## Routing

- The root layout treats `/` as public: it resolves the session as on any route, but a
  signed-out visitor stays on the landing page instead of being sent to sign in.
- A signed-in visitor is sent on to the remembered return path, or else to `/cashflow`. A fresh
  sign-in lands on `/` (the API's callback always does), so this is the way into the app.
- An unreachable API also shows the landing page rather than the "Can't reach the server"
  notice: the page needs no API at all.
- The landing page calls no account-scoped endpoint, so a 401 never bounces it to `/login`.

## Screenshots

`web/static/landing/` holds a wide (2880 px, desktop) and a narrow (phone) capture per page,
taken from the app on mock fixtures with the admin navigation hidden; every caption says demo
data. The numbered markers are positioned for the wide capture, so below the `sm` breakpoint
the narrow capture shows without them and the numbered notes explain it.

## Gaps

- The captures are static: a change to Cashflow, Portfolio or Assets does not update them.
  Retake them when those pages change visibly.
- In fixture mode (`VITE_USE_MOCKS`) a session always exists, so the landing page is only seen
  against a live API (signed out) or in Storybook (`Templates/LandingPageTemplate`).
- No SEO prerendering, analytics or cookies; the SPA renders the page client-side.
