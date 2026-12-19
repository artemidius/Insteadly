# Prompt-baseline template (owner-run)

**Template version:** `2026-12-v1` · **Status:** open owner gate; no live prompt/assistant
call is made by this repository or its tests. This is a measurement template, not a
content, ranking, citation or launch approval.

Record results in an owner-controlled sheet/export, or in a sanitized reviewed document
after removing PII/health data. The repo keeps this template only. A baseline must be
recorded even when every result is zero.

## Rules

- Fixed buyer-intent prompts are chosen by the owner per **active market/language** and
  per assistant. An active market must already pass its reviewed market/directory gates;
  this template does not enable one. Unreviewed locales/pages are not prompted as live
  indexable content.
- Use only prompts about the reviewed public offering/availability. Never include user
  health information, patient/requester names, call-card/transcript content, appointment
  details, emails, phones, account/subject IDs, tokens or credentials.
- Record mention, citation/link, description accuracy, date and reviewer. A mention or
  citation is observed, never guaranteed. Do not create keyword-stuffed, thin,
  programmatic or AI-generated content, paid AI placement or paid links to influence
  results.
- Re-run on the owner-defined cadence and before/after any reviewed content/locale
  launch. If a tool returns nothing for a prompt, record "none observed" — not a failure
  to hide and not a guarantee.
- Store raw prompt text only if it passes the rules above. Results containing personal
  data must not be committed.

## Prompt set (owner fills the fixed text)

| Prompt ID | Market | Language | Assistant | Fixed buyer-intent prompt (owner fills) | Added/version |
|---|---|---|---|---|---|
| P1 | `<market>` | `<language>` | `<assistant>` | `<fixed prompt>` | `<date>` |
| P2 | `<market>` | `<language>` | `<assistant>` | `<fixed prompt>` | `<date>` |
| P3 | `<market>` | `<language>` | `<assistant>` | `<fixed prompt>` | `<date>` |

## Baseline result sheet (owner-controlled)

| Run date (UTC) | Reviewer | Prompt ID | Mention (yes/no/none observed) | Citation/link (URL or none) | Description accuracy (accurate/partial/wrong/n/a) | Notes (no PII/health) |
|---|---|---|---|---|---|---|
| `<date>` | `<reviewer>` | P1 | `<...>` | `<...>` | `<...>` | `<...>` |

Record the template version and assistant/model versions used for the run outside the
repo. This template and its results do not close Search Console/Bing/GA4, content/legal
review, locale review, live-provider, pilot-cohort or launch sign-off gates.
