# Stage 7F — Temporary checkout-only launch, visibility and the full-exit separation

**Status:** implementation plan, 2026-12-20. This plan records the owner's latest decisions
and the authorized temporary scope. It does not implement code, deploy, touch the host,
or record any legal/counsel, DPIA/ROPA/DPA/TIA, 7D or 7E approval. **A temporary
site/account/credit-checkout launch is owner-authorized; the full 7D/7E/legal production
exit remains blocked.**
**Branch/base:** `phase7/launch` from `origin/main` `d15375b` (after merged 7A/7B/7C and all
7E PRs). Work only in `/Users/q/Insteadly-phase7`; never use `/Users/q/Insteadly`.
**7F-PR1 implementation note (2026-12-20):** the strict owner launch-authorization
loader, production legal-gate matching, presentation-label suppression, §4.1 note
resolution mechanism and temporary withdrawal gate are implemented with tests and the
[launch-authorization runbook](../runbooks/launch-authorization.md). No owner
authorization record, temporary legal/tax/withdrawal wording or deployment is supplied by
this PR; production without a matching record still refuses and the final legal exit
remains blocked.
**7F-PR2 implementation note (2026-12-20):** the scoped temporary checkout resolver,
server-side call/directory surface shutdown, demo/test surface retirement, production
auth-method restriction and the required owner-approved
`INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE` are implemented with tests and runbook updates.
No host operation, deployment, live purchase, test-identity deletion or owner/legal
content is supplied by this PR. Production without the matching launch authorization and
notice still refuses the temporary checkout path.

**Inputs:** [Phase 7 production plan](mvp-phase7-production.md) §5.7, §6 and §7;
[7A](7a-legal-decisions.md), [7B](7b-firebase-auth.md), [7C](7c-stripe-live.md) and
[7E](7e-account-ops.md); [legal pack](../legal/README.md); the
[auth](../runbooks/auth-production-readiness.md),
[production-migration](../runbooks/production-migration.md),
[stripe-live](../runbooks/stripe-live.md),
[withdrawals](../runbooks/withdrawals.md),
[production-account-ops](../runbooks/production-account-ops.md),
[backup-restore](../runbooks/backup-restore.md),
[monitoring-rate-limits](../runbooks/monitoring-rate-limits.md),
[seo-measurement](../runbooks/seo-measurement.md),
[demo-test-account-cleanup](../runbooks/demo-test-account-cleanup.md) and
[demo-deployment](../runbooks/demo-deployment.md) runbooks.

## 1. Owner decisions, fixed facts and missing inputs

### 1.1 Owner decisions recorded for this pass

These are owner/product instructions, not legal, tax or counsel approval. They do not
close 7A, 7B, 7C, 7D or 7E.

- **Company imprint:** the current Italian company imprint **Insteadly S.r.l.**, Via
  Campania 38A, 80017 Melito di Napoli (NA), Italy, with `contact@insteadly.org`, stays
  unchanged while the owner's transfer completes. Do not publish a new entity, a transfer
  notice, or the seven registration/legal fields; do not invent a new legal identity. The
  current three-field identity model remains.
- **Stripe:** the current live Stripe account (AT, active) is used with its three live
  Products/Prices for the existing 5/€3.99/1 month, 10/€6.99/3 months and 20/€12.99/6 months
  packs, its live pack webhook, and the SaaS personal-use tax code
  `txcd_10103000`. Prices are **EUR, tax-exclusive**. No VAT registration is created or
  assumed while the business is not VAT-registered. Use the existing live Products/Prices;
  do not create replacements or change credits, amounts or validity.
- **Legal work:** the law department will handle the final legal documents, DPIA, ROPA,
  DPA and TIA later.
- **Temporary publication:** the owner authorized a temporary go-live **without
  provisional labels**. This is not counsel review and must not be recorded as such.
- **Temporary scope:** the temporary launch is **public site, accounts and credit
  checkout only**. No real calls, no real directory/search call flow and no clinic
  outreach until the 7D real directory, clinic consent, caller-ID and provider gates are
  ready.
- **Initial market and offers (pinned for this plan):** the only temporary market is
  `at-vienna` and the only offers are `calls-5`, `calls-10` and `calls-20`. The owner must
  still confirm `at-vienna` as the initial market before the launch authorization; no other
  market or offer is authorized.

### 1.2 Fixed facts (as recorded after merged 7A/7B/7C/7E; not rechecked in this docs pass)

| Fact | Consequence for 7F |
|---|---|
| The live `https://insteadly.org` host still runs the old 6F demo/development artifact with demo mode, test catalogue/test pack mode, the old local store and the old test-phone code. The 7A–7E code is not deployed. | 7F is the coherent cutover. Remove the old demo config, do not carry its store forward, and verify the new production gates on the deployed artifact. |
| Production Postgres 18 database `insteadly_prod` has applied migrations **1–16** and **44** public base tables (0015/0016 applied). The compiled release is **1–18** with **47** tables. The live service does not use it yet. | Apply only 0017/0018 through the controlled path after a verified backup; verify the exact final set/count; do not reapply or edit 0015/0016. |
| The daily backup timer writes local plain dumps under `/var/backups/insteadly` (14 days retained); one restore drill was verified. It is not encrypted at rest and not off-site. | A verified backup before migration and before cutover is required. Encryption/off-site capture, final retention and the production-version restore drill remain full 7E exit gates. |
| All nine public legal pages are versioned `phase7-provisional-1`, effective 2026-12-19, `provisional:true`, `reviewed:true`, noindex, and carry provisional titles/notices and drafting notes. Production startup currently refuses the legal gate. | The temporary launch needs an explicit owner authorization and public-label treatment that does not mark the pages as counsel-final. |
| Stripe live code is merged; mode isolation, live Prices/webhook support, tax/invoice inputs, the withdrawal gate and reconciliation exist. No live mode, live charge or live refund is enabled. Live checkout requires the withdrawal gate and a purchasable market. | 7F must supply the owner-authorized live configuration and a scoped checkout-only path without falsely enabling calls or the full market gates. |
| The live catalogue never enables a market. The embedded shipping seed's only market, `at-vienna`, is `enabled:false` with all seven gates false; the catalogue service rejects a disabled market, and the public renderer/API treat it as unavailable. | Temporary checkout needs the explicit, exact-ID checkout exception in §4.2; call/directory paths and public market availability remain gated. Owner confirmation of `at-vienna` is required. |
| 7B production auth gates exist; the 7B test-phone fallback is removed from the code; Firebase Blaze/SMS and Apple remain unconfigured; production-origin email/password/Google smokes are not recorded. | Include only live-verified auth methods. The temporary checkout launch does not require phone verification; do not restore a test fallback or advertise Apple/phone until verified. |
| 7D is not delivered: no real sourced directory, clinic consent/AI disclosure, local caller ID, production telephony or real call path. | Keep calls, directory call-search, call cards, requests, appointments and transcripts unavailable in the temporary launch. No real calls. |
| 7E engineering is merged. Notifications, support, retention/export/deletion, encrypted/off-site backups, alert routing and production rate-limit values remain gated/off. Resend is staged, not a production notification channel. | 7F must separate the minimum controls needed for the temporary launch from the controls deferred to the full 7E exit. |
| Only English is reviewed; GA4 is off and requires final privacy/cookie legal status; Search Console/Bing property tokens are not recorded. | English is the temporary launch locale. GA4 stays off. Search Console/Bing work needs owner-supplied property/tokens and is not replaced by local tests. |
| DNS and TLS for `insteadly.org` already exist on the host; the previous deployment made no DNS move. | Cut over in place. No DNS move is part of 7F unless the owner separately authorizes it. |

### 1.3 Inputs still missing — do not invent them

The owner decisions above do not supply: confirmation of `at-vienna` as the initial market,
the exact temporary legal text/versions and the resolution of the §4.1 note inventory
(including exclusive-price/no-VAT-registration wording and withdrawal/digital-function
treatment), the owner launch-authorization record (including any temporary withdrawal
coverage if the in-account function is used), explicit Stripe Tax and invoice-creation choices and the
approved tax display copy, live secret/Price/webhook values on the host, temporary
production auth method smoke evidence, cleanup authorization for the synthetic Firebase
test identity, the production Postgres role/DSN installation, acceptance of the current
backup limitation, rate-limit/trusted-proxy values, alert/destination and
backup-destination choices, support mailbox ownership, final archive/retention periods,
directory/clinic data, or final court/DPO/DPIA/DPA/TIA material. The plan below keeps each
as an explicit gate rather than filling it with a guess.

## 2. The two launches

Only the first column is authorized now. The second remains the full production Definition
of Done from `mvp-phase7-production.md` §7 and is not made true by a live temporary site.

| Surface/control | Temporary owner-authorized launch | Full 7D/7E/legal production exit |
|---|---|---|
| Public scope | Public site, account/auth, credits/purchase history, credit checkout and the temporary withdrawal/refund path explicitly authorized | Also real directory/search, call cards, requests, calls, live transcripts, outcomes and appointments |
| Legal | Temporary publication of the named versions with no public provisional labels, under a version-pinned owner authorization; no counsel approval | Final lawful documents, counsel/law-department work, DPIA/ROPA/DPA/TIA, final consent/withdrawal and retention decisions |
| Auth | Firebase email/password and Google after production-origin smokes; secure Postgres sessions; only live-verified methods | All advertised methods including live-verified phone/SMS and Apple if the owner chooses |
| Payments | Live Stripe with the existing three live Prices/Products/webhook, EUR-exclusive prices, approved tax display and checkout; temporary withdrawal gate if authorized | Final tax/counsel confirmation, live purchase/refund acceptance and consumer withdrawal decision |
| Calls/directory | Not available; fail-closed, no mock directory/call runner/call providers in the customer path | 7D real directory/calls, clinic consent, caller ID, providers, transcripts and appointment path |
| Notifications/support/retention | Off/deferred unless separately approved; public contact and provider receipts only; no invented staff or policy | 7E production notifications, staffed support, final retention/export/deletion and confirmations |
| Backups/monitoring | Verified pre-migration/cutover backup; liveness, logs and post-launch checks; no invented destination | Encrypted off-site backups, production restore drill, monitoring/readiness, alert delivery and owner-accepted thresholds |
| SEO/analytics/locales | English only, reviewed public pages correct, app/legal pages noindex, GA4 off; Search Console/Bing only with owner inputs | Owner-confirmed launch locales after reviewed translations; GA4/cookie review and search-console/baseline evidence |
| Sign-off | Separate temporary launch acceptance after the limited journey on the live site | Separate full 7F/7D/7E/legal sign-off against every production DoD item |

## 3. Decisions

1. **A version-pinned owner launch authorization is the only bridge over the 7A gate.**
   Add an explicit production-only authorization file (proposed input:
   `INSTEADLY_LAUNCH_AUTHORIZATION_FILE`; name finalised in the implementation PR) with
   no default. It names the owner, authorization time, the current three-field operator
   identity, the exact legal page IDs/versions/effective dates, launch locales, authorized
   scope and exact market/offer IDs (`at-vienna`; `calls-5`, `calls-10`, `calls-20`),
   withdrawal coverage if any, and the deferred 7E/security controls the owner accepts. It
   must record `counsel_reviewed: false`. Without it, the existing strict 7A
   `ValidateProductionLegal` remains the only production path and production still refuses.
   The authorization matches the exact current content; it is not a wildcard, an env
   bypass, or a substitute for a config/feature gate. A business-transfer completion,
   identity change, legal-text change or final-law-department version makes the matching
   authorization stale and requires a new recorded owner decision.
2. **Do not claim finality that does not exist.** Keep `provisional:true` in the source
   legal content. Do not set `provisional:false`, `FinalLegalDocument=true`, or a
   counsel-approved marker to make the temporary launch boot. The public title suffix,
   provisional notice and the provisional/counsel-pending description sentence are
   presentation labels, hidden only for the exact pages covered by the authorization.
   In-body drafting/counsel/implementation caveats are not removed automatically; the
   §4.1 inventory requires the owner/legal department to keep each caveat or approve its
   replacement. Downstream gates that require final legal documents (GA4,
   notifications, retention, the ordinary final withdrawal gate) must continue to refuse.
   Temporary authorization cannot open them.
3. **Temporary scope is strictly checkout-only, pinned to `at-vienna` and the three
   offers.** The temporary launch may sell exactly `calls-5`, `calls-10` and `calls-20` in
   `at-vienna`; the owner must confirm `at-vienna` as the initial market. This is the
   explicit, limited exception to 7C's "do not bypass market gates or enable a market by
   flag" rule: `at-vienna` stays `enabled:false` with all seven `Market.Gates` false, and
   only a dedicated temporary checkout resolver may resolve those exact market/offer IDs
   for the temporary checkout path. It must not change `PackPurchasable`, the
   call/directory resolvers or any market gate; all call, directory, scheduler, transcript
   and appointment paths continue to require `market.Enabled && Gates.All()`. The public
   market table/API remain call-unavailable and show the pre-call notice.
   `calls.enabled=false` only gates the call runner, so temporary mode must also
   server-side unmount or return the approved unavailable response for the call-card,
   request, intake, appointment, transcript and directory routes; startup must refuse if
   those surfaces/workers would be active. Because the owner is deliberately launching
   credit checkout before calls exist, the pricing, checkout and credits screens must carry
   owner-approved copy stating that calls are not yet available and credits cannot be used
   until the 7D launch, together with the refund/withdrawal route. If the owner does not
   supply that temporary notice, live checkout stays unavailable.
4. **The current Italian imprint is fixed for the temporary launch.** The operator identity
   and contact remain the current three fields. No new company, transfer entity, VAT/REA/
   PEC/share-capital/tax-code/DPO field or registration claim is published. When the
   transfer completes, that is a new identity/content event for the owner and legal
   department, not a silent edit under this authorization.
5. **Public legal copy is cleaned only as temporary publication, not rewritten as final
   law.** Remove the visible provisional suffixes/notices and internal drafting/implementation
   notes from the temporary public pages, and bump those pages to an owner-approved
   temporary version/effective date so legal acceptances identify what was published. Do not
   reopen the substantive terms for invention. The owner/legal department must supply the
   temporary wording that resolves the current contradiction between "prices include
   applicable VAT" and the recorded EUR-exclusive/no-VAT-registration position, and the
   withdrawal/digital-function wording. Publishing remains noindex until final legal review.
6. **Production auth uses Firebase and durable Postgres sessions, with only live-verified
   methods.** Email/password and Google must be demonstrated on the production origin,
   including email verification, password reset, session survival across a restart and
   logout. Phone and Apple remain omitted until Firebase Blaze/SMS or Apple configuration is
   real and smoke-tested. The temporary launch does not require phone verification for
   checkout; do not add a test-phone fallback. Remove/disable the synthetic test identity
   only under owner authorization and after backup. No legacy password users and no test
   accounts may remain in the production store.
7. **Use the owner's live Stripe account as-is; do not create what the owner did not
   authorize.** Use the existing live Products/Prices and live webhook, `tax_treatment`
   `exclusive`, product tax code `txcd_10103000`, and no VAT registration. Stripe Tax
   enablement/disablement and invoice creation are explicit owner/accountant inputs; do not
   infer them from the tax code or the account country (AT). Use an owner-approved tax
   display string. Receipts/invoices come only from Stripe data. `insteadly-credits
   live-check` must be observed before checkout; it is readiness, not legal/tax approval.
8. **Live checkout still requires the withdrawal gate; temporary publication must cover it
   explicitly or checkout stays off.** The current 7C live mode refuses to start without a
   withdrawal gate, and the existing final gate requires final documents. Add an explicitly
   temporary owner-authorized withdrawal path matched to the temporary published policy/
   terms versions, using the policy's existing window and the supported calculation
   version; mark it temporary/`counsel_reviewed:false` and keep the final gate separate.
   The owner must include that section in the launch authorization; if it is absent, the
   temporary live checkout cannot start. Do not invent a new window, rounding rule or
   confirmation text, and do not open notifications/retention through this temporary path.
9. **The production store is a clean, migrated Postgres store.** 7F adds no new migration:
   the target is the compiled **1–18/47** set. Back up first, confirm the **1–16/44**
   baseline and zero clean-store markers, apply only 0017/0018 with the controlled command,
   and verify the exact final set and count. Never copy `/var/lib/insteadly/...` demo/local
   data into production, never point demo mode at `insteadly_prod`, and never reapply or edit
   an applied migration. A non-clean store is stopped and handled under owner direction,
   not “cleaned” with ad-hoc SQL.
10. **Retire the production demo/test product surface.** Remove the 6E demo composition and
    seeder from the product: no `demo.mode=mock` selector, no demo-seed route, no mock
    directory/call runner/translator/assistant, no demo credit/request/appointment labels,
    no test-phone fallback, and no test-mode banner/test purchase/test catalogue selection in
    the customer production path. Stripe test mode and the payment-test catalogue remain
    test-only composition (or are removed from the product where tests allow) and must never
    be selectable by production config. Keep equivalent test behavior only in test fixtures,
    not a hidden production mode.
11. **The temporary launch is not a 7E exit.** Required for the temporary launch: clean
    Postgres/migrations, production secrets, live auth, legal-customer surfaces, live
    checkout, verified pre-migration/cutover backup, service liveness/logs, and the
    owner-supplied rate-limit/trusted-proxy decision. Deferred to the full exit: production
    notifications, staffed support, retention/export/deletion workers, encrypted off-site
    backups/final retention/production restore drill, alert provider/route/on-call/
    thresholds, production monitoring scrape and GA4/final locales. The owner launch
    authorization must record the deferred controls it accepts; no destination, period,
    staff identity, threshold or notification copy is invented.
12. **Cutover is in place on the existing host; no DNS move.** Keep the existing
    `insteadly.org` DNS and TLS. Rollback preserves `insteadly_prod` and financial/audit
    records, disables checkout/withdrawal/other features through explicit switches, and
    restores from a verified backup only under the approved incident process. Do not
    down-migrate 0017/0018 and do not restore the old demo/local store as the production
    rollback.
13. **SEO, analytics and locales stay inside the same scope.** Launch with English; do not
    machine-translate or claim the original 21-language list. Legal pages remain noindex
    while non-final. Keep `/app`, APIs, webhooks and health private. GA4 remains off until
    the final privacy/cookie/consent review. Search Console/Bing verification and sitemap
    submission are owner-run and recorded if the owner supplies the properties/tokens; they
    are not replaced by local tests.
14. **Temporary acceptance and full exit sign-off are separate records.** The owner's
    temporary launch acceptance records exactly the limited journey and accepted gaps. The
    full production exit remains blocked on 7D, final legal/DPIA/ROPA/DPA/TIA, 7E operations
    and the owner's full sign-off.

## 4. Engineering and content work

### 4.1 Launch authorization and temporary legal publication

- Add a strict owner launch-authorization type/loader (a small core package, no adapter
  imports) and a config input path with no default. Validate strict JSON (unknown/missing/
  malformed fields refused), a production-only scope, owner/time, the current operator
  identity, exact legal page IDs/versions/effective dates, locales, exact market/offer IDs,
  withdrawal coverage and the explicit deferred-control list. Reject a claimed
  `counsel_reviewed:true`, missing
  fields, broader scope, extra pages, unreviewed/unversioned/undated/token-bearing pages,
  or a page version not listed.
- Add a production gate variant that accepts the strict 7A identity/content checks plus the
  exact owner authorization. Keep the existing `ValidateProductionLegal` behavior for the
  no-authorization case and for final exit. The authorization must not mutate the content
  model or mark legal pages final. Use one shared finality check so the same non-final pages
  cannot open notifications, retention or GA4.
- Move only the presentation labels (title suffix, `provisional_notice` block and the
  provisional/counsel-pending description sentence) out of hardcoded content into a
  publication-status/authorization layer: non-authorized renders still show them;
  authorized temporary production renders hide them for the exact authorized pages. Keep
  `provisional:true` internally. Do not use the renderer to delete in-body drafting,
  counsel or implementation caveats. Bump the temporary pages to an owner-approved
  temporary version/effective date (not `phase7-final-*` and not a counsel claim) after the
  temporary copy is resolved. Label sources remain the legal pages under
  [internal/publicsite/content/en/legal](../../internal/publicsite/content/en/legal) and
  [messages.json](../../internal/publicsite/content/en/messages.json); change only labels,
  not the body caveats inventoried below.
- In-body notes are governed by the page-by-page inventory below. The owner/legal
  department must approve the temporary copy; each note is either kept as an explicit
  caveat or replaced with owner/legal-approved text. No caveat is silently deleted. Only
  the tax/VAT and withdrawal items are explicitly required to be replaced now; their
  replacement wording is still an owner/legal input. Every other item is also an
  owner/legal input. The temporary-copy resolution is part of the owner launch
  authorization and must be complete before live checkout.
- The owner/legal department supplies the temporary tax/VAT and withdrawal wording noted
  above. The Terms currently say prices include applicable VAT; the temporary published
  Terms, pricing and checkout must all say the owner's recorded EUR-exclusive position and
  must not charge or display an invented VAT amount. If the exact temporary text is not
  supplied, live checkout remains disabled.
- Update [docs/legal/README.md](../legal/README.md) and the compliance checklist only after
  the owner record exists: record “temporary owner-authorized publication; counsel/DPIA/
  ROPA/DPA/TIA still pending” without deleting the drafting-pack history or ticking
  counsel-approval boxes. The current legal-pack instruction not to remove provisional
  labels without counsel is superseded only by this recorded temporary authority.
- Keep legal pages `noindex`; do not add them to the sitemap/indexable set until final legal
  publication. Do not mark them final in `indexable.json`, analytics or any admin export.

#### Temporary-copy note inventory (owner/legal resolution required)

The presentation labels are handled separately above. The following in-body notes are not
labels and must not be silently deleted. The owner/legal department must approve each
resolution: **keep the caveat** or **replace it with approved temporary text**. For every
replacement, the temporary-copy artifact must record the replacement text, its owner/legal
source and the date; this plan deliberately supplies no legal wording for the other notes.
Current line references are in `internal/publicsite/content/en/legal/`. Broader service descriptions
(for example call features that are not part of this temporary checkout-only launch) are
not rewritten by this inventory; the owner/legal department must approve the temporary
public set as a whole, and the pre-call notice remains required.

- **imprint** — no in-body drafting/counsel note found; only presentation labels. The
  current three-field operator identity stays.
- **call-transcript-consent** — no in-body drafting/counsel note found; the description is
  label-only. The final provider/retention settings remain an owner/legal input.
- **call-consent**
  - `call-consent.json:91`: “The production call script must include the approved wording
    equivalent to…” is an implementation note (the quoted script follows). Keep as a
    call-launch caveat or replace with owner/legal call-script wording. Calls are outside
    this temporary launch.
  - `call-consent.json:99`: “The final wording must be reviewed for the launch market and
    the call language.” is a review note. Replace or keep; retain the following substantive
    practice-refusal/recording-consent statement.
- **cookies**
  - `cookies.json:81`: “Current default session is 24 hours… may be shorter in production
    configuration” — owner/ops confirm the temporary TTL or keep the caveat.
  - `cookies.json:105`: “we will publish the final configured duration and property ID
    before enabling analytics” — keep or replace; GA4 remains off.
  - `cookies.json:117`: “when it is enabled… identify the final GA4 property and cookie
    durations” — keep or replace; GA4 remains off.
  - `cookies.json:130`: “subject to… the final privacy review” — keep or replace; GA4
    remains off.
  - `cookies.json:147`: “confirm the production implementation before launch” — replace
    with the actual GPC statement or keep the caveat.
- **health-data-consent**
  - `health-data-consent.json:92`: “approved retention schedule” and the 12-month maximum —
    owner/legal must confirm the temporary retention statement or keep the caveat; no
    final period is invented.
  - `health-data-consent.json:105`: “final production consent text may differ only after
    counsel review” — replace or keep; call-only in the temporary launch.
- **privacy**
  - `privacy.json:272`: the high-risk-location/legal-approval/TIA sentence — substantive
    caveat; keep or replace, do not delete.
  - `privacy.json:290`: “The intended production schedule is:” and the retained schedule
    table — owner/legal confirm the temporary retention schedule or keep the caveat; do not
    present it as final without approval.
  - `privacy.json:343`: “The final retention schedule must be approved by the
    owner/counsel…” — replace or keep; the following longer-retention/delete-or-anonymise
    sentence remains.
- **refund-and-withdrawal**
  - `refund-and-withdrawal.json:53`: “use the withdrawal function in your account where
    available…” — align with the temporary withdrawal gate decision; keep or replace.
  - `refund-and-withdrawal.json:98`: “refunds include the VAT/tax included in the price…” —
    must be replaced with owner/legal EUR-exclusive/no-VAT-registration wording; no tax
    rate or registration invented.
- **subprocessors**
  - `subprocessors.json:79`: “These providers are enabled only after… final list must be
    confirmed…” — keep or replace.
  - `subprocessors.json:90`: Twilio “(final contracting entity to be confirmed)” — confirm
    or keep.
  - `subprocessors.json:100`: OpenAI “recommended production provider” — owner/legal
    provider decision; keep or replace.
  - `subprocessors.json:106-107`: DeepSeek “Not approved for production health data…” and
    the PRC high-risk warning — keep as caveat or replace; do not delete the risk
    statement.
  - `subprocessors.json:113`: “The final production provider selection…” — keep or replace.
  - `subprocessors.json:125`: “Email notifications are sent through Resend… production
    sender is contact@insteadly.org” — confirm this is true for the temporary launch
    (product notifications are off) or replace; do not invent a provider claim.
  - `subprocessors.json:136`: “or, if approved, another country” — keep or replace.
- **terms**
  - `terms.json:151`: “Prices are in euro and include applicable VAT unless stated
    otherwise.” — must be replaced to match the owner's EUR-exclusive/no-VAT-registration
    position.
  - `terms.json:203`, `terms.json:361`: “withdrawal function in your account where
    available”/“if you use… that is sufficient” — align with the temporary withdrawal
    gate/owner-approved withdrawal text; keep or replace.
  - `terms.json:212`: the digital-withdrawal-function/team-confirmation paragraph — replace
    with owner/legal-approved temporary withdrawal wording or keep the caveat; do not
    delete.


### 4.2 Checkout-only eligibility, the 7C market exception and server-side call shutdown

- **Pinned temporary scope:** the only market is `at-vienna` and the only offers are
  `calls-5`, `calls-10` and `calls-20`. Owner confirmation of `at-vienna` as the initial
  market is still required before the launch authorization. The live catalogue must keep
  `at-vienna` at `enabled:false` with all seven gates false; do not set the market enabled
  and do not set any gate to make checkout work.
- **Explicit 7C exception:** 7C Decision 4 says not to bypass market gates or enable a
  market by flag. This plan records the owner-authorized, narrowly limited exception for
  this temporary launch: only a dedicated temporary checkout resolver may resolve exactly
  `at-vienna` and the three offers while `market.Enabled` and every `Market.Gates` value
  stay false. `PackPurchasable` and all call/directory resolvers remain unchanged and must
  continue to require the full gates. No config flag, environment value or request can
  authorize a different market/offer or make the market call-available.
- **Resolver and every caller:** add the narrow predicate in
  [catalogue/purchasable.go](../../internal/core/catalogue/purchasable.go) and update
  every caller that needs the temporary checkout scope: [credits/service.go](../../internal/core/credits/service.go)
  (its `catalogue.Service.ActivePacks` path currently rejects a disabled market),
  [publicsite/site.go](../../internal/publicsite/site.go) `packBuyHrefs`, and any other
  pricing/checkout caller. The resolver must validate the live Price binding, exact
  credits, price, currency, validity and the three offer IDs; it must reject every other
  market/offer. It must not be reachable from call/directory/scheduler paths. Do not add a
  second catalogue, a price, a coupon or a subscription.
- **Independent public market gates stay call-authoritative:**
  [publicsite/render.go](../../internal/publicsite/render.go) market-table availability
  and [httpapi/public.go](../../internal/httpapi/public.go) `Available` keep the
  `market.Enabled && Gates.All()` check. `at-vienna` must remain call/directory-unavailable
  there (`market_unavailable`, `Available:false`); do not mark it `market_available`. The
  market surface may show the owner-approved pre-call notice and, only with owner-approved
  copy, a distinct “credit checkout available; calls not yet available” label. Never use
  the temporary checkout exception to make the market table/API claim the market is
  launched. Test both the scoped checkout and the unchanged call/directory gates.
- **Server-side call-surface shutdown:** `calls.enabled=false` only gates the call runner.
  The current composition still builds `App.CallCards` and mounts call-card, intake,
  call-request, appointment, transcript and directory routes. Temporary mode must add an
  explicit startup/API gate: the production composition must not mount those routes (or
  must return the approved unavailable response) and must not construct/start the
  corresponding call/transcript/intake workers. The disabled/mounted-404 set includes at
  least `GET /api/v1/call-cards/requirements`, `POST/GET /api/v1/call-cards`,
  `GET/PUT /api/v1/call-cards/{id}`, `POST /api/v1/call-cards/{id}/confirm`,
  `POST /api/v1/intake/assistant/drafts`, `GET /api/v1/call-requests`,
  `GET /api/v1/call-requests/{id}`, `POST /api/v1/call-requests/{id}/cancel`,
  `GET /api/v1/call-requests/{id}/events`, `GET /api/v1/call-requests/{id}/transcript`,
  `GET /api/v1/call-requests/{id}/transcript/stream`, `GET /api/v1/appointments`,
  `GET /api/v1/appointments/{id}`, `POST /api/v1/directory/search`,
  `GET /api/v1/directory/practices/{id}`, and the call-specific support read routes.
  Startup must refuse the temporary scope if calls, scheduler, transcript,
  call-consent wiring, call providers or the mock demo would be active. Remove the
  navigation/actions too, but that is not the security boundary.
- **API-level proof:** add tests using a valid session and a provider-verified phone fake
  (so the route cannot merely fail on phone verification) showing every listed call/
  directory create/read route is 404/unavailable in temporary mode, that no call card,
  call request, intake draft, appointment or transcript row is created or readable, and
  that direct row counts stay zero. Add a full-mode regression proving the normal routes
  still work when the temporary scope is absent. Do not test only that the UI hides a
  button.
- **Pre-call/credit-use notice:** the pricing, checkout and credit surfaces must show the
  owner-approved “calls not yet available; credits cannot be used until the 7D call
  launch” notice and the refund/withdrawal link. If the notice is absent or the owner does
  not accept the pre-call sale, do not enable the Buy path. Add tests that no test-mode
  banner, test-market label, “Test mode” text or test purchase appears.
- **Keep the full 7D path unchanged:** real market gates, directory, caller ID, clinic
  consent and provider decisions remain required before any real call.

### 4.3 Retire demo/test production surfaces and configure production

- Remove the 6E demo composition from the product composition/routes: the `demo.mode=mock`
  selector/env, `POST /api/v1/demo/seed`, the demo seeder, demo directory/call runner/
  translator/assistant, demo credit/request/appointment labels and client demo/test
  banners. A test-only fake may remain in tests/fixtures, but there must be no production
  config path that selects it. Remove the old test-phone UI/API references (7B already
  removed the product fallback); the only phone path is the provider-verified one.
- Remove customer test-mode surfaces and test purchase history; keep Stripe test mode and
  the payment-test catalogue only in development/test composition (tests still need them),
  never as a production selector. Remove their customer-facing banners/test purchase UI
  from the live production path. Production config must refuse `call_packs.mode=test`,
  `catalogue.mode=payment_test` and any demo/mock/stub call composition. In the temporary
  launch calls are off, so no stub provider is used in a live call path; if calls are ever
  enabled, real providers and all provider/legal gates are required.
- Set the production service configuration explicitly. Non-secret intent (final names are
  checked against the strict env registry during implementation):

  ```text
  INSTEADLY_ENVIRONMENT=production
  INSTEADLY_HTTP_PUBLIC_URL=https://insteadly.org
  INSTEADLY_PUBLIC_SITE_ORIGIN=https://insteadly.org
  INSTEADLY_STORAGE_PROVIDER=postgres
  INSTEADLY_AUTH_MODE=firebase
  INSTEADLY_AUTH_METHODS=<only production-origin live-smoked methods>
  INSTEADLY_CALL_PACKS_MODE=live
  INSTEADLY_CATALOGUE_MODE=live
  INSTEADLY_CALLS_ENABLED=false
  INSTEADLY_SCHEDULER_ENABLED=false
  INSTEADLY_CALL_TRANSCRIPT_ENABLED=false
  INSTEADLY_NOTIFICATIONS_ENABLED=false
  INSTEADLY_NOTIFY_PROVIDER=off
  INSTEADLY_SUPPORT_ENABLED=false
  INSTEADLY_RETENTION_ENABLED=false
  INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=off
  INSTEADLY_LAUNCH_AUTHORIZATION_FILE=<owner authorization path>
  INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5=<existing live Price>
  INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_10=<existing live Price>
  INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_20=<existing live Price>
  INSTEADLY_CALL_PACKS_TAX_TREATMENT=exclusive
  INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE=txcd_10103000
  INSTEADLY_CALL_PACKS_STRIPE_TAX=<explicit owner/accountant enabled|disabled>
  INSTEADLY_CALL_PACKS_INVOICE_CREATION=<explicit owner/accountant enabled|disabled>
  INSTEADLY_CALL_PACKS_TAX_DISPLAY=<owner-approved temporary tax display>
  INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE=<owner-approved temporary pre-call/credit-use notice>
  ```

  The temporary withdrawal gate is selected only by the launch authorization's
  `withdrawal` section. Do not set `INSTEADLY_WITHDRAWALS_ENABLED` or
  `INSTEADLY_WITHDRAWALS_APPROVAL_FILE` for the temporary launch: the flag selects the
  final 7C gate, which refuses the still-provisional documents and does not fall back to
  the temporary gate; an approval file with the flag off is rejected. The final gate
  remains separate for the final exit.

  `INSTEADLY_DEMO_MODE`, the old test-phone variable, test-mode Stripe secrets/Price IDs
  and the old provisional notification policy/provider must not appear in the production
  environment. The strict loader must reject stale unknown variables; remove them rather
  than relying on old binaries. **Never print or commit secret values.** Put only names and
  presence checks in evidence.
- Required secret/config inventory: `INSTEADLY_POSTGRES_DSN` (production role); Firebase web
  config and the Admin credential file/ADC (`INSTEADLY_FIREBASE_CREDENTIALS_FILE`); the
  Stripe **live** secret/restricted key (`INSTEADLY_STRIPE_SECRET_KEY`) and the separate
  live pack webhook signing secret (`INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET`); the
  owner authorization file including its temporary withdrawal coverage (non-secret,
  strict; no separate temporary approval file); any
  owner-approved Google/Bing verification tokens (public).
  Keep the host layout root-only for `/etc/insteadly/secrets.env`, the base env readable
  only by the service, and verify with `systemctl show insteadly -p EnvironmentFiles`, never
  with a command that prints values. See [secrets.md](../runbooks/secrets.md).

### 4.4 Firebase auth, durable sessions and test-account cleanup

- Deploy the 7B code and verify production startup shows `auth.mode=firebase`,
  `environment=production`, `storage.provider=postgres`,
  `firebase.credentials_configured=true` (or deliberate ADC) and no secret values. No
  emulator, no test-phone fallback, no legacy password users.
- Limit `INSTEADLY_AUTH_METHODS` to methods demonstrated on `https://insteadly.org`.
  Email/password and Google require the production-origin email verification, password
  reset, sign-in and logout smokes; authorized domains and Google OAuth origins/redirects
  must match. Phone and Apple are omitted until the owner supplies Firebase Blaze/SMS or
  Apple configuration and a real smoke; the temporary checkout journey must not display a
  broken button. If a temporary step unexpectedly requires phone verification, disable that
  step rather than restoring the removed fallback.
- Verify Postgres session durability across a service restart and logout/revocation
  persistence using the production service and DSN (not only the local drill). Do not
  record cookies, tokens, emails or secrets in evidence.
- After owner authorization and a verified backup, disable/delete the known synthetic
  Firebase identity and remove demo/test users. Follow
  [demo-test-account-cleanup.md](../runbooks/demo-test-account-cleanup.md) and the fresh
  store rule. Do not treat the owner's personal Google account as a test account, and do
  not delete production customer rows to make a pre-check pass.

### 4.5 Live Stripe, tax display and the temporary withdrawal gate

- Configure the live Stripe mode with the owner's existing live account, three live Prices,
  live webhook secret and the explicit tax inputs above. `live-check` must verify the key
  scope, live Price objects (one-time, EUR, exact amounts, exclusive tax behavior, approved
  product tax code), live webhook endpoint/event set and account settings. Do not create new
  Products/Prices, a VAT registration, a tax rate, a subscription, a coupon or a tax ID.
  The account country AT and operator country IT must be acknowledged by the owner/
  accountant; code must not infer a tax result from that mismatch.
- `INSTEADLY_CALL_PACKS_TAX_DISPLAY` must be the owner-approved customer text and must
  match the published Terms/pricing (EUR-exclusive, no current VAT registration). The
  temporary Terms/pricing text is owner/legal-department input; live checkout must not be
  enabled while those disagree. Receipt/invoice display uses actual Stripe data only; no
  local invoice or business/tax details are generated.
- Subscribe the live webhook endpoint to the 7C event set (checkout session
  completed/async success/async failure/expired, charge succeeded/refunded, dispute
  created/closed, refund created/updated/failed) and verify the signed live event on the
  production endpoint. Keep mode/livemode checks; never accept test events in live or a
  live event on a test purchase. Keep the live store guard refusing any test-mode purchase.
- Add the explicitly temporary withdrawal gate described in Decision 8. Validate it only
  with the matching owner launch authorization and the exact temporary policy/terms
  versions; persist/print the temporary marker; keep the final 7C gate untouched. The
  temporary gate may open only the account/operator withdrawal workflow for this launch,
  using the policy's current window and supported calculation version. The authorization's
  `withdrawal_window_days` must equal the structured published `withdrawal_window_days` on
  the refund-and-withdrawal page; a mismatch refuses startup. Do not invent a
  window, rounding rule, confirmation wording or immediate-performance copy. Email
  confirmations remain off; the durable in-account receipt/status remains available. The
  owner's launch authorization must name this coverage; without it, `call_packs.mode=live`
  refuses startup as today. Live checkout must be disabled if the withdrawal gate is not
  open, consistent with the 7C contract.
- Run any real live charge/refund only as the owner-approved post-launch acceptance step;
  normal tests use fake Stripe servers and signed synthetic webhooks. Reconcile purchases,
  credits, receipts, refunds, withdrawal records and provider state. See
  [stripe-live.md](../runbooks/stripe-live.md) and [withdrawals.md](../runbooks/withdrawals.md).

### 4.6 Seven-E controls: required vs deferred for the temporary launch

| 7E area | Temporary checkout-only launch | Full 7E/legal exit still required |
|---|---|---|
| Postgres store/migrations | **Required:** clean `insteadly_prod`, exact compiled **1–18/47**, backup before migration/cutover, no demo/local copy, no auto-migrate | Production-version restore drill and ongoing verified operations; any later migration follows the controlled path |
| Secrets | **Required:** production DSN/Firebase/Stripe live/webhook and owner files present with correct permissions; old demo secrets removed; no secret output | Final secret ownership/rotation, notification hash key, Resend webhook secret and complete inventory |
| Backups | **Required:** a verified backup immediately before migration and before cutover; confirm the existing timer covers the production database and record the restore recipe. The existing local plain 14-day backup may be accepted only if the owner launch authorization explicitly records that limitation; no destination is invented. | Encrypted-at-rest, off-site copy, final backup retention, key custody and a verified restore on the production Postgres major version |
| Monitoring/health | **Required:** production startup summary, `/healthz`, service logs, systemd restart and the post-launch checks. If loopback metrics/`/readyz` are enabled, the owner supplies the backup marker path/max age; do not invent them. | Alert provider/route/on-call/thresholds, production monitoring account/scrape, log/metric retention, backup-age alerts |
| Rate limits | **Required for the public auth/checkout surface unless the owner launch authorization explicitly records the residual risk:** owner/ops trusted-proxy addresses and per-class production values; no values invented. | Final production values through the real proxy, distributed-limiter plan if multi-instance |
| Notifications | **Deferred/off:** no product notification worker or Resend production policy; Stripe receipts and Firebase auth emails are provider messages, not the 7E notification programme. In-app/account state remains honest. | Approved policy/templates/categories, Resend domain/SPF/DKIM/DMARC, signed feedback webhook, confirmations/unsubscribe and any required receipts |
| Support | **Deferred/off:** no support queue/staff JIT access/notice; owner confirms `contact@insteadly.org` is monitored for the announced contact/withdrawal route; no dead support button | Named staff/roles, approved notice, mailbox/escalation, intake/queue/audit and correction workflow |
| Retention/export/deletion | **Deferred:** no retention/deletion workers or final-privacy export; only the available provider-first identity action may be shown, with truthful pending/unavailable state. The owner authorization must acknowledge this gap. No period or deletion choice is invented. | Final schedule, holds, deletion-confirmation decision, export scope, workers, proof and destructive drill on an isolated restored copy |
| Legal/DPIA/ROPA/DPA/TIA | **Deferred to the law department after the temporary launch**; public temporary pages must not claim otherwise | Counsel/law-department final documents and records; no final production claim without them |

The table is not permission to delete the 7E refusals. `support.enabled`, production
notifications and retention/deletion gates remain fail-closed; only the temporary legal
publication and the explicitly temporary withdrawal gate are new. No support staff,
alert destination, backup destination, final period or notification copy is invented.

### 4.7 SEO, analytics and launch locales

- Keep English as the only launch locale; the owner must confirm that decision. Do not
  enable other locales, machine translations, extra hreflang entries or unreviewed
  marketing pages. The original 21-language list and any additional locale are a separate
  reviewed-translation programme.
- Verify the public site's technical SEO on the production origin: canonical origin,
  `sitemap.xml`/English sitemap, robots, `X-Robots-Tag: noindex, nofollow` on `/app`,
  noindex on non-final legal pages, no private/API/webhook/health routes in sitemaps or
  robots allow rules, valid metadata/JSON-LD and no fake reviews/results/unlaunched-market
  offers. The temporary legal-label changes must not accidentally make legal pages indexable.
- Search Console and Bing ownership/sitemap submission are owner-run using the existing
  `INSTEADLY_GOOGLE_SITE_VERIFICATION`/`INSTEADLY_BING_SITE_VERIFICATION` inputs and
  property access; record the date/property/reviewer. Do not claim verification if the owner
  has not supplied access. The measured baseline is not a traffic/ranking guarantee.
- Leave GA4 off (`INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=off`). The existing analytics facade
  requires final privacy/cookie documents; temporary owner-authorized publication is not
  that. GA4, cookie-consent production review and any analytics/user-ID work remain full
  exit or law-department items. Never send health, call, transcript, card, practice or
  account-identifying data to analytics, logs, URLs or evidence.

## 5. Clean production store and controlled migration

1. **Confirm the production target.** With the owner-supplied private libpq service entry
   (never a DSN in argv), read `schema_migrations` and the public base-table count. Expect
   the recorded baseline **1–16** (version 3 absent) and **44** tables. Confirm
   `insteadly-migrate --clean-store` reports zero demo/test markers. Stop if anything
   differs or the store is not clean; do not delete rows or edit applied migrations.
2. **Back up before mutation.** Use [backup-restore.md](../runbooks/backup-restore.md) to
   take and verify a backup immediately before migration, and again before the cutover.
   Record the backup path/date/operator and restore recipe; never record dump contents,
   credentials or personal data. The current local plain timer is interim; the owner must
   explicitly accept that limitation if encrypted/off-site storage is deferred, and the full
   7E exit still requires the encrypted/off-site production restore.
3. **Apply only the pending compiled migrations.** With the launch authorization and
   migration window recorded, run the controlled
   [insteadly-migrate](../runbooks/production-migration.md) path: `--apply`, then `--check`
   and `insteadly-preflight`. Expected final applied set
   `1,2,4,…,18`, **47** public base tables including `schema_migrations`, version 3 absent
   and `clean_store.clean=true`. 0017/0018 add the notification/support schema; do not
   reapply 0015/0016. 7F adds no migration.
4. **Verify the service store and demo removal.** The production service must open the
   clean store (never auto-migrate), the old demo/local directories must not be used, the
   demo-seed route must be absent/404 and the known test identity must be disabled/removed
   after authorization and backup. No demo credits, test purchases, seeded requests/
   appointments/notifications or synthetic directory records may exist. If any remain, stop
   and let the owner choose the fresh-store path rather than deleting financial/audit data.
5. **Do not restore over the live database.** Restore drills use a fresh empty target on the
   production Postgres major version. A production restore needs explicit owner approval and
   preserves financial/audit records; use a backup for recovery and forward-fix schema
   issues. Never roll back 0017/0018 by deleting data.

## 6. Cutover, deployment, DNS and rollback

**Preconditions:** the 7F code is merged from a clean release; the owner launch authorization
(including its temporary withdrawal coverage, if in scope) is present; the production Postgres target
is verified clean and backed up; live Stripe `live-check` passes; production-origin auth
smokes pass; rate-limit/owner risk inputs are recorded; the owner has accepted every
deferred control listed in the authorization. The old 6F host is the demo, not production
evidence.

1. **Prepare the release.** Build the deployable artifact from the merged release (Linux
   webembed binary or the documented equivalent), record commit/artifact and verify no
   development/demo-only configuration is installed. Back up the previous binary and base
   env/config under a dated host path; do not copy `secrets.env`. Confirm the nginx vhost
   and TLS certificate are the intended production ones.
2. **Freeze the old demo.** Choose the owner launch window. Stop the old `insteadly` service
   before switching so no customer request is served by the demo composition; leave the old
   local demo stores untouched and never copy them to `insteadly_prod`.
3. **Migrate and verify.** Take the pre-migration backup, confirm the 1–16/44 baseline and
   clean counts, apply 0017/0018, then run `--check` and `insteadly-preflight` as in §5.
   Record safe versions/counts only. Stop and restore/forward-fix if the set or count is
   wrong.
4. **Install production config and secrets.** Update the non-secret base env with the
   production values in §4.3, remove obsolete demo/test variables, and install/verify
   required secret names in the root-only secret file (no values printed). Do not copy old
   notification policies, Stripe test keys, test phone settings or demo settings forward.
   Ensure the service reads the env files and the Firebase/Postgres/Stripe configuration.
5. **Start and verify before opening the paid path.** Start the service; verify startup
   refuses missing gates and then reports the sanitized production summary. Check `/healthz`,
   `/api/v1/public/client-config`, the public legal pages and noindex, the English launch
   locale, the current imprint/contact, `/app`, robots/sitemap and absence of
   provisional/demo/test-mode text. Verify Postgres sessions survive a restart and test
   identity is absent. If the owner prefers a staged switch, deploy first with the paid path
   disabled inside the same authorized window, verify these items, then apply the live pack
   configuration and restart; do not run a prolonged partial production launch.
6. **Open the authorized paid path.** With the live Stripe config, temporary withdrawal gate
   and temporary checkout eligibility active, verify `live-check`, show the temporary
   consumer notice, then make the owner-approved controlled live purchase and refund/
   withdrawal. Verify the signed live webhook, one credit lot/grant, receipt, purchase
   history, expiry, temp charges/refund, reconciliation and no test data. Record all results
   safely. No real call is made.
7. **DNS/TLS.** Keep existing DNS; no DNS move is planned. Verify canonical origin, TLS and
   certificate renewal. If a DNS or vhost change is later necessary, the owner must supply
   the exact records/TTL/rollback plan, back up nginx and run `nginx -t` before reload.

**Rollback.**

- **Before a live purchase:** stop the new service, restore the backed-up previous binary
  and base env, ensure the old service does not use production Postgres, and record the
  incident. The Postgres database remains intact. No DNS change is needed. Do not restore
  an old `secrets.env` copy.
- **After a live purchase:** do not roll back to the old demo/local store and do not remove
  `insteadly_prod`. First disable the paid path (`call_packs.mode=disabled` and remove the
  active live-only pack inputs under the documented config), keep the withdrawal/refund
  path available where it is needed to honor customer rights, and fix forward or redeploy a
  compatible production artifact. 0017/0018 are not down-migrated. A production restore
  from the verified backup requires explicit incident/owner approval and preserves
  financial/audit records; an isolated restore drill is not a production rollback.
- **Kill switches:** use [incident-kill-switch.md](../runbooks/incident-kill-switch.md) for
  dialing (already off), notifications/support/retention workers, checkout disablement and
  grants. Do not delete financial, credit, withdrawal, audit or evidence rows to ease a
  rollback.

## 7. Post-launch live verification and owner sign-off

Record this only after the owner-authorized host operation, with commit/artifact, date, host,
environment, migration set/table count and redacted commands/results in
`docs/evidence/phase7f/README.md`. Local fixtures, a plan or a staging run do not count.

**Public and legal:** the English public pages load with no provisional/demo/test-mode,
“not orderable” or dead core screens; the current three-field imprint/contact is unchanged;
legal pages are reachable with no provisional labels but remain noindex; footer/legal links
and the temporary price/tax wording are consistent; `/app` is noindex; robots/sitemap and
canonical origin are correct; no fake reviews, unlaunched markets or private routes are
advertised. The market page/public market API still reports `at-vienna` as call-unavailable
rather than launched, and the pre-call notice is present.

**Auth/accounts:** real email/password and Google sign-in on the production origin, email
verification, password reset, logout, session survival across a service restart and
account/privacy pages; only advertised methods are shown; no test phone; no legacy
password users or test identities; the legal acceptance records the temporary versions.

**Checkout/withdrawal:** live Checkout for `at-vienna` shows only `calls-5`, `calls-10` and
`calls-20` with the approved EUR-exclusive tax display, charges the live Price, redirects
correctly, delivers a signed live webhook, grants one expiring lot, shows purchase
history/receipt and reconciles; an owner-approved live refund/withdrawal follows the
temporary gate and cancels only unused credits; duplicate/replayed events do not
double-grant/refund; no test-mode UI, test purchase, card data or secret appears; no test
purchase/credit exists in production.

**Store/operations:** exact **1–18/47** migration set, clean-store counts zero, no demo
seed route, no local demo store in the production path, production startup/log gates pass,
backup files exist on the documented timer and the restore recipe is recorded, service
restart works, logs/metrics contain no secrets/content, and the owner-accepted deferred
controls are listed. Rate-limit behavior must be observed if enabled.

**Inspection:** run the live browser checks (desktop and mobile where the journey applies)
with console/network failures recorded; verify no health/transcript/card/practice data leaks
to logs, URLs, analytics or evidence. Confirm the temporary-mode call-card, intake,
call-request, appointment, transcript and directory routes are 404/unavailable and show no
navigation/actions; do not rely only on the browser view. Do not claim Search
Console/Bing/GA4 verification without observed owner evidence.

**Owner sign-off (temporary):** after reviewing the live screens and the complete
temporary journey, the owner records a dated acceptance naming the artifact, scope,
owner/authorizer, accepted deferred controls and any failed/blocked checks. This is the
temporary launch acceptance only. **Full 7F/7D/7E/legal sign-off** requires the complete
production Definition of Done and is a separate, still-blocked record; do not tick the full
DoD from this temporary acceptance.

## 8. The full 7D/7E/legal exit remains blocked

The temporary launch does not close:

- **7D:** real sourced directory, licensed data, opening hours/phones/specialties,
  initial-market coverage, local caller ID, telephony/STT/TTS/dialogue/translation provider
  approvals, clinic consent/AI disclosure, live transcript/outcome/appointment, credit use
  and controlled call evidence; no cold calls.
- **Final legal:** counsel/law-department final legal identity/content review, DPIA, ROPA,
  DPO assessment, DPAs, TIAs, final consent/withdrawal/immediate-performance decisions,
  final retention schedule, export scope, deletion-confirmation decision and final
  tax/VAT/invoice information.
- **7B residual:** phone/SMS Blaze and real SMS smoke; Apple Service ID/key and real Apple
  smoke; any production auth method not live-verified on the production origin.
- **7E:** production notifications/policy/templates/Resend feedback, staffed support with
  named roles and audit, retention/export/deletion workers, encrypted off-site backups,
  production Postgres restore drill, alert provider/route/on-call/thresholds, production
  monitoring scrape and final rate-limit/distributed-limit decisions.
- **Visibility/scope:** final launch-locale set and reviewed translations, GA4/cookie
  consent decision, Search Console/Bing/prompt-baseline evidence if not supplied, and the
  owner's full production sign-off.
- **Business transfer:** the current imprint is frozen for this temporary launch; the
  owner must supply the completed transfer/identity position later. Do not pre-edit the
  imprint or invent the transferee.

Until those close, any reporting must call the live state a **temporary owner-authorized
checkout-only launch**, not a full production launch.

## 9. Tests and evidence

No normal test may touch the production host/database, use production credentials, send
real email or calls, or process real personal/health data. Use fake providers, synthetic
webhooks/fixtures and the existing local/Postgres test harnesses.

- **Gates/config:** launch authorization strictness (unknown/missing fields, version/page
  mismatch, scope creep, identity mismatch, missing/incorrect market or offer IDs,
  `counsel_reviewed:true`, missing authorization, production-only); production without
  authorization still refuses; exact authorization accepts a synthetic fixture; public
  presentation tokens/labels are suppressed only for covered pages; internal
  `Final`/GA4/notifications/retention gates stay closed; temporary withdrawal gate accepts
  only its exact record and cannot open final paths; live Stripe still requires withdrawal
  and temporary checkout-only mode refuses calls/scheduler/transcript/mock composition.
- **Public site/content:** all nine legal pages have no presentation provisional labels in
  authorized production rendering, remain noindex internally non-final, and keep the
  imprint identity/contact; messages/footer/metadata are clean; English-only/hreflang and
  sitemap/robots boundaries hold; test-mode/demo labels are absent. A synthetic
  owner-approved temporary copy fixture asserts that each §4.1 note is either preserved as
  its approved caveat or replaced by the approved text; a missing required caveat or
  replacement fails. A silent deletion of a body caveat must fail the content tests.
- **Catalogue/checkout:** exact market `at-vienna` and offers `calls-5`, `calls-10`,
  `calls-20`; `at-vienna` stays `enabled:false` with all seven gates false; the temporary
  resolver authorizes only those IDs, and every other market/offer is rejected. The normal
  `PackPurchasable` and call/directory gates remain unchanged; `publicsite/render.go`'s
  market table stays call-unavailable and `httpapi/public.go` `Available` stays false for
  `at-vienna`; `publicsite/site.go`/credits use the scoped resolver for Buy. Verify the
  three offers, EUR-exclusive tax, live Price binding and approved tax display; no fake
  prices/credits/validity; no coupons, subscriptions or B2B plans.
- **Call-surface API shutdown:** with a valid session and provider-verified phone fake,
  every temporary-mode call-card/intake/call-request/appointment/transcript/directory
  create-or-read route returns 404/unavailable; no corresponding row is created/read and
  the row counts remain zero; startup refuses calls/scheduler/transcript/providers/mock
  composition. A full-mode regression proves the routes still work without the temporary
  scope. UI tests assert navigation/actions are absent but are not the security boundary.
- **Auth:** production-origin email/password/Google smokes when owner runs them; no test
  phone; only configured methods advertised; Postgres session restart/logout; no legacy
  password users; test identity cleanup pre/post-checks. These live smokes are not local
  test evidence.
- **Stripe/withdrawal:** fake-Stripe and signed-webhook tests for mode isolation, live
  Price/tax/invoice inputs, idempotent grant/refund, temporary withdrawal gate, refund
  cancellation and reconciliation; no real charge/refund in tests.
- **Store/migration:** expected set remains 1–18/47; production baseline/refusal, clean-store
  counts, no auto-migrate, no test purchases/demo markers; backup/restore tests remain
  green. The production restore drill is separate owner evidence.
- **Web/Playwright:** auth, legal publication, pricing/checkout with fake Stripe, account/
  credits, no dead call/search actions and no demo/test UI; mobile/RTL where applicable;
  accessibility coverage. Do not claim a live browser journey from local fixtures.
- **Standard local gates:** run the focused tests first, then `go test ./...`,
  `go test -race -count=1 ./...`, `go vet ./...`, `gofmt -l .`,
  `CGO_ENABLED=0 go test -tags postgres -count=1 ./...` (and any `make` equivalent), and
  `cd web && npm run typecheck && npm test -- --run && npm run build` plus the relevant
  Playwright specs. Report exact commands/results; note the local `make`/Xcode issue if it
  still applies.

## 10. Risks and mitigations

- **Selling credits before calls exist.** The temporary scope deliberately launches credit
  checkout before 7D. Require the owner-approved pre-call/credit-use and refund notice,
  keep calls unavailable and fail closed, and do not imply calls are usable. If the notice
  or withdrawal treatment is absent, checkout stays disabled.
- **Temporary checkout exception mistaken for market launch.** 7C forbids bypassing market
  gates or enabling a market by flag. Pin the exception to `at-vienna` and the three offers,
  keep `enabled:false`/all gates false, and let only the dedicated checkout resolver ignore
  them. Render/API market availability must stay call-unavailable; do not mark the market
  launched or let another market/offer use the exception.
- **Call routes remain reachable while the runner is off.** `calls.enabled=false` only
  gates the runner; the current composition can still mount call-card, intake, request,
  appointment, transcript and directory routes. Use the temporary-scope startup/API gate,
  unmount or return the approved unavailable response, and test at API/store level.
- **Silent deletion of legal caveats.** Only presentation labels may be hidden. The owner/
  legal department must resolve every §4.1 note by keeping the caveat or approving replacement
  text; tests must fail if a required caveat or replacement disappears.
- **Temporary publication mistaken for counsel approval.** Keep internal non-final status,
  exact version binding, public no-counsel-review claims and downstream final gates.
  Update evidence/legal status honestly.
- **Identity/transfer drift.** Freeze the current imprint and bind the authorization to its
  versions. Make a transfer/identity change a new owner/legal event; never pre-edit the
  imprint or registration fields.
- **VAT/tax inconsistency.** Prices are exclusive and no VAT registration exists. Make the
  Terms, pricing and checkout tax display agree with an owner-approved temporary string;
  do not create a Stripe tax registration/rate or infer Stripe Tax/invoice behavior. The AT
  account/IT operator difference must be acknowledged by the owner/accountant.
- **Wrong-mode or demo data in live checkout.** Clean-store checks, live store guard,
  mode-stamped purchases, removed demo config, no local-store copy and parenthetical test
  purchases absent. Never reuse test Price IDs or accept test/live events in the wrong mode.
- **Temporary withdrawal path opens too much or too little.** Require the exact temporary
  record, supported calculation, policy window, owner authorization and an explicit
  owner/counsel decision; keep the final gate and notifications/retention closed. Do not
  invent confirmation copy. Email confirmation remains a 7E dependency.
- **No notifications/support/retention in the temporary launch.** The owner must monitor
  the public contact and honor the published withdrawal/refund route; the account UI must
  not show dead operations. Deferred controls are recorded and limit the launch scope.
- **Backup/monitoring gaps.** A local plain backup and no alert destination are not full
  production operations. Record the owner's explicit acceptance; do not call the temporary
  launch a 7E exit. Encrypt/off-site and alert delivery remain full exit gates.
- **Migration/restore on the wrong target.** Confirm the exact baseline and clean store,
  back up before mutation, use `--apply`, never reapply 0015/0016, and never restore over
  live data without approval. No down migrations.
- **Rollback after sales.** Do not restore the demo/local store. Disable the paid path,
  keep records, forward-fix/redeploy compatible production code, and use an approved
  restore only for recovery. Preserve financial/audit evidence.
- **Secret leakage.** Keep secrets in the host root-only file/env mechanism, never print
  values or put them in argv/logs/evidence, and remove stale demo/test secrets rather than
  carrying them into production.

## 11. Recommended PR split

7F is too mixed to review safely in one implementation PR:

| PR | Scope | Main files | Exit evidence |
|---|---|---|---|
| **7F-PR1 — owner launch authorization and temporary legal publication** | Strict owner launch authorization, production gate matching, label-only publication treatment, the §4.1 note inventory resolution (keep caveat or owner/legal replacement), temporary versions, temporary withdrawal gate, tests and legal-status/runbook notes. No deployment. | `internal/core/config`, `internal/publicsite`, a small core authorization type, `internal/core/credits/withdrawal*`, `internal/app`, legal content/messages, tests, docs/legal and plan/runbook updates | Synthetic gate/public-content/withdrawal tests; labels absent; required caveats/replacements present; production still refuses without authorization; no counsel claim |
| **7F-PR2 — checkout-only launch, call-surface shutdown, demo/test retirement and visibility** | Scoped `at-vienna`/`calls-5/10/20` checkout resolver and explicit 7C exception, server-side call-surface unmount/API shutdown and pre-call notice, removal of demo/test production composition/seed/labels/test-mode UI, production env/secrets plan, auth method/cleanup, SEO/locale checks, tests and evidence/runbook updates. No host operation. | catalogue/credits/publicsite, app composition, HTTP/web, config/env, auth/cleanup docs, public content, tests | Checkout-only/call-off API tests, no demo/test production surfaces, English/noindex/SEO tests; no live purchase |
| **7F-PR3 — launch runbooks and cutover record (optional docs-only)** | Finalize cutover/rollback/verification checklist and evidence template after PR1/PR2; record the owner inputs/deferred controls actually supplied for the host operation. | `docs/runbooks`, `docs/evidence/phase7f`, `docs/plans/README`, PROGRESS if applicable | Observed host evidence and owner sign-off; no code enablement by the PR |

The production migration, host secrets, service switch, live Stripe activation, controlled
live purchase/refund and owner sign-off are owner-authorized host operations after review,
not additional code PRs. Do not run them from this docs-only plan.

## 12. Exact remaining owner inputs to close the temporary launch

- The signed/recorded **temporary owner launch authorization** with scope, exact legal
  versions, current identity, market/offer IDs (`at-vienna`; `calls-5`, `calls-10`,
  `calls-20`), locales, withdrawal coverage if any, the resolved note inventory, and the
  deferred controls the owner accepts; no invented values.
- **Owner confirmation of `at-vienna` as the initial market** (the only temporary market)
  and of the exact three existing offers.
- Owner/legal-department **temporary public copy** consistent with the EUR-exclusive/no-VAT
  position, temporary withdrawal wording and the pre-call/credit-use notice, and the
  page-by-page §4.1 note resolutions (keep caveat or approved replacement); final legal
  documents, DPIA/ROPA/DPA/TIA and counsel work remain later.
- The **temporary withdrawal coverage in the launch authorization** (if the in-account
  function is used) matching the published policy/terms, the structured policy window and
  the supported calculation version, with `counsel_reviewed:false`; no new window/rule
  invented and no separate temporary approval file.
- **Stripe:** live secrets/Price IDs/webhook secret installed on the host; explicit Stripe
  Tax and invoice-creation choices; owner-approved tax display; confirmation that no VAT
  registration exists and that the AT account/IT operator tax treatment is accepted.
- **Firebase/auth:** production config/Admin credentials, authorized domains/OAuth,
  production-origin email/password/Google smokes, and removal authorization for the known
  synthetic test identity. Phone/Apple inputs are only needed if those methods are in scope.
- **Postgres/ops:** production DSN/role installation, launch/migration window, backups
  before migration/cutover, acceptance of the local-plain backup limitation if no encrypted/
  off-site target is supplied, rate-limit/trusted-proxy values (or explicit owner risk
  acceptance), any metrics/backup-marker values, and an alert route/on-call only when the
  full 7E exit is attempted.
- **Support/content:** confirmation that `contact@insteadly.org` is monitored for the live
  contact/withdrawal route, owner-approved temporary notice/copy and legal versions, and
  owner confirmation of the English launch locale (or a later reviewed locale programme).
- **Visibility:** Search Console/Bing property access/tokens if verification is claimed;
  GA4/cookie review is deferred until final legal status.

Until every applicable row above is supplied, the temporary launch is not authorized to
enable the corresponding path. The full 7D/7E/legal exit remains blocked.
