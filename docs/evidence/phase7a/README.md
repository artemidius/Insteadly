# Phase 7A — local verification and production-blocked evidence

**Branch:** `phase7/legal-decisions` · **Branch base:** `6eb362c` · **origin/main base:**
`8aeb4f9` · **Branch tip at verification:** `048daa3` · **Implementation commit:**
`a8df2eb`
**Date:** 2026-12-19 (Europe/Vienna)
**Environment:** local development/test only. **No host deployment, production flip,
live provider, real payment, real call, real account or real patient data was used.**
Every legal page remains provisional and noindex. This record does not claim counsel
approval, final legal terms or production readiness.

## Commands and results

| Command | Result |
|---|---|
| `gofmt -l .` | **clean** |
| `go vet ./...` | **PASS** |
| `go test ./internal/publicsite ./internal/core/callcard ./internal/core/calls ./internal/core/transcript ./internal/adapters/legal/fake ./internal/adapters/storage/local ./internal/app ./internal/httpapi` | **PASS** — nine provisional/noindex legal pages, account vs call manifests (2 vs 3), identity/token rules, strict production gate, three call-card consents, old-snapshot retention and missing-health rejection. |
| `go test ./...` | **PASS** — full Go suite after the implementation commit. |
| `CGO_ENABLED=0 go test -tags postgres -run '^$' ./internal/adapters/storage/postgres` | **PASS (compile only)** — the Postgres-tagged test package compiles with the updated four-entry request consent count. No database was started. |
| `cd web && npm run typecheck` | **PASS** |
| `cd web && npm test -- src/callcards/CallCardDetailPage.test.tsx` | **PASS — 1 test** — three independently required consents and three exact accepted-consent entries; confirmation stays disabled until all three are checked. Vitest printed an `@firebase/auth` internal-assertion stderr line during the test; the test passed. |
| `cd web && npm run build` | **PASS** — used only to build the local fixture bundle for the browser check. |

## Browser check (local loopback fixture only)

The demo account fixture served the shipped public-site content and the local SPA:

- `INSTEADLY_E2E_ACCOUNT_FIXTURE=1 INSTEADLY_E2E_ACCOUNT_PORT=18085 INSTEADLY_E2E_DEMO=1 go test -tags webembed ./internal/httpapi -run '^TestE2EAccountFixtureServer$' -count=1 -timeout 0 -v`

Observed in Chrome through the browser tool:

- **Nine legal pages** (`privacy`, `terms`, `cookies`, `imprint`, `subprocessors`,
  `call-consent`, `health-data-consent`, `call-transcript-consent`,
  `refund-and-withdrawal`) all returned 200 with `X-Robots-Tag: noindex, nofollow`,
  `<meta name="robots" content="noindex,nofollow">`, the provisional banner and
  `phase7-provisional-1`; none contained a raw `{{legal.` token or `Dohn Doe`.
- The footer linked every legal page, including both new pages and the separate health
  and transcript consents. The owner-confirmed operator and address rendered. At the time
  of the original 7A verification the imprint showed the seven registration fields as
  `To be supplied by the owner`; the 2026-12-20 owner decision removed those fields (see
  the update below).
- `/en/pricing` rendered the 14-day withdrawal notice and a static link to
  `/en/legal/refund-and-withdrawal` without an account or a fake withdrawal control.
- The call card rendered **three separate unchecked consent boxes** (call consent,
  health-data consent, transcript consent), each with its version. With only two
  consents checked the confirm button stayed disabled; checking the third enabled it.
- Console messages: **no errors or warnings** on the legal/pricing page or call-card
  page. Network requests observed: legal/pricing document 200; call-card documents,
  client config, auth/me, call card, requirements, markets and directory search all
  200. No failed same-origin request was observed.
- The legal pages were rendered only locally. No live `insteadly.org` legal render or
  live-provider verification was performed.

## Production-blocked result

`go test ./internal/app -run '^TestProductionAppFailsClosedOnProvisionalLegalContent$' -count=1 -v`
passed and printed the refusal below. This is the desired Stage 7A evidence: production
startup is intentionally refused until owner inputs and counsel approval arrive.
Development/demo composition still starts. This output was captured for the original 7A
implementation, before the 2026-12-20 owner decision; the current refusal is recorded in
the update below.

```
production startup refused: production legal gate: legal identity incomplete: vat_number (missing), tax_code (missing), rea_number (missing), registration_court (missing), share_capital (missing), pec (missing), legal_representative (missing); en/call-consent: provisional; en/call-transcript-consent: provisional; en/cookies: provisional; en/health-data-consent: provisional; en/imprint: provisional; en/privacy: provisional; en/refund-and-withdrawal: provisional; en/subprocessors: provisional; en/terms: provisional; account-creation required set en/privacy: provisional; account-creation required set en/terms: provisional; call-consent required set en/call-consent: provisional; call-consent required set en/health-data-consent: provisional; call-consent required set en/call-transcript-consent: provisional
```

## Evidence files

- [Legal imprint, provisional banner and unresolved registration fields (captured before the 2026-12-20 owner decision)](legal-imprint-provisional.jpg)
- [Pricing withdrawal notice and refund-policy link](pricing-withdrawal-link.jpg)
- [Call card with three unchecked consents](call-card-three-consents-unchecked.jpg)
- [Call card with all three consents checked](call-card-three-consents.jpg)

## Still blocked (not solved by this stage)

Counsel approval and the DPIA/ROPA/DPO, DPAs/TIAs and final providers; retention
approval; initial market/call language/recording and withdrawal-function advice; locale
translations; final versions. The usable withdrawal function/refund execution and
checkout immediate-performance acknowledgment remain 7C, production call-consent
wiring/clinic consent remains 7D, and the production auth switch remains 7B. No legal
page was made final, indexed or counsel-approved by this work. The owner's 2026-12-20
decision removing the registration fields from the public site and gate is recorded in
the update below.

## Owner decision update (2026-12-20)

The owner decided that the public site must not display VAT number, tax code, REA
number/court, share capital, PEC, legal representative or DPO, and that the production
legal gate must stop requiring those registration fields. This is an owner publication
instruction, not counsel approval; counsel should confirm the legal effect. The
drafting pack and its bracketed fields remain as history.

Implemented in this follow-up:

- `LegalIdentity`, `content/legal-identity.json` and the `{{legal.*}}` token table now
  contain only `entity_name`, `registered_address` and `contact_email`. `IdentityComplete`
  and `ValidateProductionLegal` require those three fields and reject placeholders.
- The imprint page has no registration headings, blocks or
  `To be supplied by the owner` placeholders for them. The About page has no pending
  registration-details notice. The shared provisional notice keeps the
  provisional/no-final-approval warning and no longer says registration details are
  pending.
- DPO was not in the identity model; the owner decision is recorded in
  `docs/legal/README.md`, `docs/legal/compliance-checklist.md` and `docs/plans/README.md`.
  The public privacy page's DPO-appointment sentence and redundant "Data protection
  contact" line were removed; the drafting-pack privacy policy retains that wording as
  history.
- All legal pages remain provisional, reviewed, versioned, effective-dated and noindex;
  no legal page was made final or counsel-approved, and production was not enabled.

Follow-up local verification: `gofmt -l .` clean; `go vet ./...` PASS;
`go test ./... -count=1` PASS; `cd web && npm run typecheck` PASS; `cd web && npm test`
PASS (26 files, 150 tests). `golangci-lint` is not installed, so no golangci-lint run is
claimed.

Current production startup refusal (still failing because the legal pages remain
provisional/counsel-unapproved, with no registration-field requirement):

```text
=== RUN   TestProductionAppFailsClosedOnProvisionalLegalContent
    identity_test.go:117: production startup refused: production legal gate: en/call-consent: provisional; en/call-transcript-consent: provisional; en/cookies: provisional; en/health-data-consent: provisional; en/imprint: provisional; en/privacy: provisional; en/refund-and-withdrawal: provisional; en/subprocessors: provisional; en/terms: provisional; account-creation required set en/privacy: provisional; account-creation required set en/terms: provisional; call-consent required set en/call-consent: provisional; call-consent required set en/health-data-consent: provisional; call-consent required set en/call-transcript-consent: provisional
--- PASS: TestProductionAppFailsClosedOnProvisionalLegalContent
```
