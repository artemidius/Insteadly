# Stage 7A — Legal identity, legal content and decision gates

**Status:** implementation plan, 2026-12-19. This records no legal approval and changes no
final/provisional status. Work in `/Users/q/Insteadly-phase7` only.
**Inputs:** `docs/plans/mvp-phase7-production.md`, `docs/legal/README.md` and the pack.
**Owner-confirmed operator:** Insteadly S.r.l., Via Campania 38A, 80017 Melito di Napoli
(NA), Italy. Use `contact@insteadly.org`; do not publish the earlier job-adapter address.
**Update 2026-12-20:** the owner decision in the final section supersedes the seven-field
identity requirements in §1 and §4. The text below remains as the original plan history.

## 1. Operator identity and legal identity model

- Replace the placeholder in `internal/publicsite/content/legal-identity.json` with the
  confirmed name/address and real contact. The old Dohn Doe/Foobar values must disappear.
- Extend `LegalIdentity` and the same JSON with seven registration fields, all empty until
  the owner supplies them: `vat_number`, `tax_code`, `rea_number`, `registration_court`,
  `share_capital`, `pec`, `legal_representative`. Strings preserve published formatting;
  no default, inferred court or invented value. Where tax code equals VAT, the owner must
  confirm that and the field is filled with the same value.
- Add the matching `{{legal.*}}` tokens and extend the token table. Render them in the
  imprint for every registration field. A single `IdentityComplete` check used by the
  production gate requires name, address, contact and all seven fields, rejecting blank
  values and literal placeholder markers.
- Keep `RequiredLegalDocuments`/`RequiredCallConsentDocuments` permissive for development:
  existing provisional documents remain usable by sign-up and the demo call flow. Allow an
  unresolved token only on a provisional page and render the existing `draft_token`
  message; final pages and reviewed non-legal pages still fail. This keeps the imprint
  usable before the data arrives.
- Update `en/pages/about.json` from “placeholder values” wording to the owner-confirmed
  identity, with a notice that registration details and counsel review are still pending.
  `reviewed` is only the schema's publication flag (already true on shipped provisional
  pages; new pages copy it for that purpose). `provisional` plus the production gate is
  the approval boundary, so never clear it.

## 2. Port the final-form pack into site content

Port the pack body, section by section, for **all** policy documents, not only the new
ones. Replace the short Phase 6 summaries; preserve normative wording, exclusions,
conditions, lists, tables and the Terms Annex A model withdrawal form. Do not port the
markdown “Status” paragraphs, repo links or README review notes as public contract text.

Existing pages: `privacy-policy.md`→`privacy`, `terms-of-service.md`→`terms` (including
Annex A), `cookie-policy.md`→`cookies`, `legal-notice.md`→`imprint`,
`subprocessors.md`→`subprocessors`, `call-consent-and-ai-disclosure.md`→`call-consent`,
`call-transcript-consent.md`→`call-transcript-consent`. New pages:
`health-data-consent.md`→`health-data-consent` (slug `legal/health-data-consent`) and
`refund-and-withdrawal-policy.md`→`refund-and-withdrawal` (slug
`legal/refund-and-withdrawal`). `data-retention-policy.md` and `compliance-checklist.md`
stay internal.

- Use the existing block model (headings, paragraphs, lists, notices, tables, links).
  Inline markdown links cannot be expressed inside a text block; keep the sentence and add
  a following `links` block for every referenced legal document. Do not silently drop a
  cross-reference or alter meaning.
- Every page keeps the provisional shape: title suffix “(provisional)”, `provisional:true`,
  a leading `provisional_notice` block, and version/effective-date metadata. Bump each page
  to a new clearly provisional version (for example `phase7-provisional-1`) so acceptance
  records identify the new text; never reuse a final-looking version or date. Keep them
  out of `indexable.json`; legal pages must remain `noindex,nofollow`.
- The footer already lists every reviewed legal page; ensure the two new pages and the
  existing call pages are reachable there. Add links from Terms/Privacy/call consents to
  health-data consent and refund/withdrawal, and from the refund page to Terms/help. Use
  existing page-id links; add ordering only if the footer is hard to scan.
- Do not mark any page final, reviewed-by-counsel, effective as final, or indexed. Do not
  remove the provisional banner. Legal sign-off remains the blocker.

## 3. Separate health-data consent on the call card

- Add `health-data-consent` to `content/call-consent-required.json` alongside `call-consent`
  and `call-transcript-consent`, in a fixed order. Leave `content/consent-required.json`
  (account creation) as privacy + terms only.
- The existing `RequiredCallConsentDocuments` contract already feeds call-card
  requirements, the scheduler and transcript access. With this manifest they require all
  three documents; no new consent API, table or snapshot field is needed. Existing
  `LegalAcceptance` snapshots record ID, version, effective date, locale and time per
  document. Verify each of the three is stored separately on the card and request.
- The frontend already renders one checkbox per required document from the API. Keep it
  generic: three independently unchecked boxes, none pre-selected, confirmation disabled
  until all three are accepted, and three separate entries in `accepted_consent`. Do not
  merge health consent into call/transcript consent or into sign-up Terms.
- Do not backfill old confirmations. Old snapshots remain historical; new confirmations
  and any scheduler/transcript gate require the current three. Update fixtures that
  hard-code two documents (including app demo tests and the legal fake).
- Production call-consent wiring stays demo-only in this stage. Do not enable production
  calls or wire the production call-card consent source; that remains 7D.

## 4. Make production legal startup fail closed

- Add a strict read-only check on `publicsite.Site` (for example
  `ValidateProductionLegal`) and call it from `App.New` whenever
  `cfg.Environment == "production"`, after content loads. It requires:
  1. complete production legal identity, including all seven registration fields;
  2. every legal page in every reviewed locale is `reviewed`, versioned, effective-dated,
     **not provisional**, with all tokens resolved; and
  3. the account-creation and call-consent required sets contain only such final pages.
- Return an actionable startup error naming missing fields or provisional page IDs (operator
  diagnostic, not public content). No env switch, warning-only mode or config bypass. Run
  it independently of the Firebase branch so another composition cannot bypass it.
- Keep the existing development/demo behavior and its explicit legal-unavailable states.
  Do not make `RequiredLegalDocuments` reject provisional documents generally. The current
  production check that accepts reviewed provisional pages must no longer be the last
  word.
- Expected consequence: with today's content, production startup fails. That is the
  desired evidence, not a defect to work around. Legal sign-off and registration data
  remain blocking.

## 5. Withdrawal/refund disclosure and entry point (no 7C code)

- The ported Terms, new refund/withdrawal page, footer and Terms/pricing links are the
  Stage 7A consumer disclosure. State the 14-day right, how to notify by email/post, the
  model form and the material limits; do not rely on “non-refundable” wording.
- Add a clear static link/notice on the public pricing page to the refund/withdrawal page.
  The policy must remain reachable without an account because no live purchase exists in
  this stage. Do not add a fake withdrawal button, a submitted form or an account route
  that always fails.
- Must wait for 7C: authenticated per-purchase withdrawal entry, identity/ownership check,
  request persistence and receipt, idempotency, cancellation of unused credits, partial-use
  calculation, Stripe refund to the original method, financial/audit records and the
  mandatory digital-withdrawal-function decision. Also 7C must implement any checkout
  immediate-performance request/acknowledgment and pre-contract information counsel
  requires. 7A only supplies the reviewed text and navigable disclosure.

## 6. Tests and evidence

- Public-site/unit and app tests: nine legal pages load provisional/noindex; account and
  call manifests stay separate (2 vs 3); tokens and the empty identity marker behave only
  as specified; the strict gate rejects shipped content, every missing field and one
  provisional page, accepts a complete fixture; production fails while development/demo
  starts.
- Call-card/transcript tests (Go and Vitest): three independently unchecked and required
  consents, exact version recording, missing-health rejection, old snapshot retention and
  updated two-document fixtures.
- Run targeted Go tests, `gofmt`, the call-card Vitest file, and `go vet` if practical.
  Browser-check legal pages, footer links, provisional banner, noindex headers and the
  three-checkbox call card; record console/network results. Do not claim live/counsel
  verification from local renders.
- Add `docs/evidence/phase7a/README.md` with commit, commands/results, screenshots and the
  production-blocked result; update the legal README pack-to-site mapping/status. Do not
  tick publication checkboxes or claim legal approval.

## 7. Blocked items and exit

- **Blocked now:** VAT/tax code, REA/registration number and court, share capital, PEC,
  legal representative; counsel approval; DPIA/ROPA/DPO; DPAs/TIAs/final providers;
  retention; initial market/call language/recording and withdrawal-function advice;
  locale translations; final versions. Engineering cannot resolve these.
- **Blocked on 7C:** the usable withdrawal function/refund execution and checkout
  immediate-performance acknowledgment. **7D:** production call-consent wiring/clinic
  consent. **7B:** production auth switch.
- **7A engineering exit:** all content, identity, consent and gate changes are implemented
  and tested; every legal page stays provisional/noindex; production startup remains
  intentionally refused until inputs arrive. Do not disable the gate to demonstrate a launch.

## Owner decision update (2026-12-20)

The owner decided that the public site must not display VAT number, tax code, REA
number/court, share capital, PEC, legal representative or DPO, and that the production
legal gate must stop requiring those registration fields. This supersedes the seven-field
requirements in §1 and §4. It is an owner publication instruction, not counsel approval;
counsel should confirm the legal effect. The remaining plan text is kept as history.

- `LegalIdentity`, `content/legal-identity.json` and the `{{legal.*}}` token table contain
  only `entity_name`, `registered_address` and `contact_email`. `IdentityComplete` and
  `ValidateProductionLegal` require those three fields and reject placeholder markers.
- The imprint page no longer has the seven headings/blocks or "To be supplied by the
  owner" placeholders for them. The About page no longer carries the pending-registration
  notice. The shared provisional notice keeps the provisional/no-final-approval warning
  and no longer says registration details are pending.
- DPO was not in the identity model; the owner decision is recorded in
  `docs/legal/README.md` and `docs/legal/compliance-checklist.md`. The public privacy
  page's DPO-appointment sentence and redundant "Data protection contact" line were also
  removed; the drafting-pack privacy policy retains that wording as history.
- No legal page was made final or reviewed; the provisional banners, noindex status and
  production startup refusal remain because the legal pages are still provisional and
  counsel-unapproved. Production was not enabled or deployed, and 7B/7C were not touched.
- Tests now prove that the three known identity fields render, that no removed
  registration field/token/placeholder appears publicly, and that provisional/noindex
  pages still fail the production legal gate.
