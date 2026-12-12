---
name: impact
description: Research the impact of a proposed request before building it and produce a risk analysis — blast radius, approvals, security, privacy, data, contract and legal risks, open questions, a suggested split. Use when a feature, change or GitHub issue is being considered, after /framing and before /shaping or /feature. Usage: /impact <request text | #issue>
---

# Impact and risk analysis of a request

Analyses a request that has not been built. Read-only: this skill writes one report and
changes nothing else.

## 1. Pin down the request

- `#<n>` or an issue URL: the request is that GitHub issue. The analyst reads it with
  `gh issue view <n> --comments`.
- Free text: the request is the text as given.
- Nothing given: ask for the request and stop.

If the request is ambiguous in a way that changes the analysis (which screen, which data, who
can use it), ask the user before delegating rather than letting the analyst guess.

## 2. Delegate the research

Launch the `impact-analyst` agent with a brief that holds:

- the request, verbatim (and the issue number if any);
- anything already decided in this conversation that narrows it;
- what was already ruled out.

Do not do the research in the main session as well; wait for the report.

## 3. Check the report before passing it on

The analyst's report is a claim, not proof. Before writing it out:

- Spot-check the **[verified]** evidence behind every critical or high risk: open the cited
  `path:line` and confirm it says what the report says.
- Confirm every "approval needed" item against `CLAUDE.md`.
- Drop or downgrade anything that does not survive, and say so under *Not checked*.

## 4. Save it

Write the report to `docs/impact/<slug>.md`, where `<slug>` is `<issue>-<kebab title>` for an
issue or a kebab-case title of at most six words otherwise. Add a header line:

```
> Analysed <YYYY-MM-DD> on `<branch>` at `<short sha>` · request: <#issue or "chat">
```

A rerun on the same request overwrites the file; git keeps the history. Do not commit unless
the user asks, and never post the report to GitHub unless the user asks for that.

## 5. Report back

In chat: the verdict, the critical and high risks in one line each, the approvals needed, and
the open questions. Link the saved file. Offer the next step that fits the verdict: `/shaping`
or `/feature` on go, answering the open questions on *go with conditions*, reshaping the
request on *reshape first*.
