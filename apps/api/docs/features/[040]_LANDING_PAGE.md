# [040] Landing page

> **Feature IDs:** 040 · **Area:** Web (public) · **Status:** live at `/`
>
> **Frontend:** `web/src/routes/+page.svelte` · `web/src/routes/+layout.svelte` ·
> `templates/landing-page` · `organisms/landing-chapter` · `web/static/landing/`
>
> **Related features:** [020] Web app · [030] Authentication

## Overview

Everyone who opens the root sees what ta11y does, signed in or not. The page is
built around three questions, each answered by an annotated capture of the page that answers
it — Cashflow, Portfolio, Assets — then the MCP connector ([039]), what ta11y never asks for,
and a closing call to action. Signed out, every action is **Sign in** (`/login`); signed in,
it is **Go to account** (`/cashflow`). There is no sign-up, because access is still
invitation-only.

## Routing

- The root layout renders `/` at once for everyone and resolves the session alongside it.
  Until it is known the actions keep their place but stay invisible, so a signed-in visitor
  never reads **Sign in**.
- A signed-out visitor stays; so does a signed-in one, unless a sign-in started from another
  page left a return path, which is followed. A fresh sign-in lands on `/` (the API's callback
  always does) and continues from there with **Go to account**.
- An unreachable API also shows the landing page, with **Sign in**: the page needs no API.
- A 401 on `/`, `GET /auth/me` included, never redirects to `/login` (`accountStore`).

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
