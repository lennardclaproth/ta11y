# Git: branches, commits and pull requests

## Branches

- `main` is what is deployed (CI and the deploy workflow run on it). `develop` is the integration
  branch and the base for all work. Both are protected: never commit or push to them directly.
- Start work from an up-to-date `origin/develop`, one branch per GitHub issue:
  `git fetch origin` then `git switch -c <n>-<slug> origin/develop`.
- Name it `<issue number>-<slug>`: the issue title in lowercase ASCII kebab-case, at most 6 words,
  e.g. `42-add-provider-api-keys`. No `feature/` or `bugfix/` prefix; the issue's label says which it is.
- Work with no issue (merges, tooling) uses `chore/<slug>`. Releases use `release/<x.y.z>`, cut from
  `develop` and merged into `main`.
- In a linked worktree, put it at `C:\personal\git\ta11y-wt\<n>-<slug>` and run Go with `GOWORK=off`.
- Never reuse, reset, force-push or delete an existing branch.

## Commits and pull requests

- Commit messages and PR titles start with the issue number: `<n>: <short description>`.
- A PR targets `develop` (a release PR targets `main`) and links its issue with `Closes #<n>`.
- Commit only when asked, never with `--no-verify`, and only after the validation in `CLAUDE.md`.
