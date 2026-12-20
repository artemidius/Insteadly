# Stage 7F — owner launch authorization and temporary legal publication

This runbook documents the production-only input and gate added by 7F-PR1. It is a
mechanism, not an approval: no owner authorization file is recorded by the code PR, no
legal/tax wording is supplied by this repository, and nothing here deploys, touches the
host or replaces counsel/law-department work. Without a matching file, production keeps
using the strict 7A `ValidateProductionLegal` gate and still refuses the shipped
provisional content.

## Input

`INSTEADLY_LAUNCH_AUTHORIZATION_FILE=<root-only path>` with no default. It is accepted
only when `INSTEADLY_ENVIRONMENT=production`; setting it in development/test is a
configuration error and an app startup error. The file is strict JSON (unknown fields,
missing fields, trailing content and malformed timestamps are refused) and is read by
the composition root. It is not a config flag, feature switch or env-only bypass.

The authorization is version-pinned and must match the current legal content exactly.
A business transfer, identity change, legal-content change or final document version
makes it stale and requires a new recorded owner decision.

## Required record shape

The loader is the source of truth; these are the required top-level fields:

- `schema_version`: `launch-authorization-v1`
- `environment`: `production`
- `scope`: `temporary-checkout-only`
- `owner` and `authorized_at` (RFC3339 instant)
- `counsel_reviewed`: required and exactly `false`; `true` or omission is refused. This is
  not counsel approval and must never be recorded as such.
- `operator_identity`: the current `entity_name`, `registered_address` and
  `contact_email` only, matching the published identity exactly
- `launch_locales`: currently exactly `["en"]`
- `legal_pages`: every one of the nine legal pages, each with `locale`, `id`, `version`
  and `effective_date` matching the published content. Missing/extra/duplicate pages,
  unknown pages, undated/unversioned pages and `phase7-final-*` claims are refused.
- `market_ids`: exactly `["at-vienna"]`
- `offer_ids`: exactly `["calls-5", "calls-10", "calls-20"]`
- `withdrawal`: the explicit section described below
- `temporary_copy`: the page-by-page note-resolution section described below
- `deferred_controls`: exactly the current deferred-control list:
  `production_notifications`, `staffed_support`, `retention_export_deletion`,
  `encrypted_offsite_backups`, `production_restore_drill`, `alerting`,
  `production_monitoring`, `ga4_analytics`, `final_locales`

The authorization is not an owner/auth/Stripe/Postgres launch switch. It bridges only
the temporary publication gate and, when covered, the temporary withdrawal gate.

## Page-by-page note inventory (`temporary_copy`)

The plan §4.1 inventory lives in `internal/core/launch/inventory.go`. It covers all nine
pages (two have no in-body note). `temporary_copy.pages` must contain each page once and
resolve every listed note exactly once. Each note is:

- `action: "keep"` — the published caveat must remain present in the page text; keep
  entries must not carry replacement fields; or
- `action: "replace"` — the record must carry `replacement`, owner/legal `source` and
  `date`; the old caveat must no longer be published and the replacement text must be
  present in the page.

The two tax/VAT notes are `replace-required`: `terms-prices-vat` and
`refund-tax-inclusive`. Keeping either is refused. The owner/legal department must supply
the actual replacement wording (including the EUR-exclusive/no-VAT-registration position
and withdrawal/digital-function resolution); 7F-PR1 supplies no legal or tax text. If the
approved wording is missing from the page or an old caveat silently disappears, startup
refuses. Presentation label removal never removes an in-body caveat.

## Temporary withdrawal section

`withdrawal` is required. `{"covered": false}` is the explicit no-coverage decision and
must not carry any other withdrawal fields. With `covered: true` the record must name:

- `policy_version` and `terms_version` matching the authorized refund/withdrawal and terms
  pages and the currently published temporary versions
- `calculation_version`: `pro-rata-floor-v1` (the existing supported rule)
- `withdrawal_window_days`: exactly the structured `withdrawal_window_days` published on
  the refund-and-withdrawal page (currently 14); no new window or rounding rule is
  invented, and any mismatch refuses startup
- `counsel_reviewed: false` (required; a true claim is refused)

The resulting in-memory gate is marked temporary, not counsel-reviewed and uses exactly
the existing supported calculation and the published policy window. It is valid only over
**non-final** temporary policy/terms; final documents use the separate final 7C gate
(`INSTEADLY_WITHDRAWALS_ENABLED` plus the final approval record), which is unchanged and
still requires final documents. The temporary launch uses only the launch-authorization
path: leave `INSTEADLY_WITHDRAWALS_ENABLED` off and do not set
`INSTEADLY_WITHDRAWALS_APPROVAL_FILE` (setting the flag selects the final gate; an
approval file with the flag off is rejected). If the final gate is enabled and fails,
startup does not fall back to the temporary gate. A live pack composition needs one of the
two gates; with neither a gate the existing startup refusal remains.

The temporary path persists an append-only `temporary_owner_authorization` withdrawal
audit event with reason `temporary owner-authorized withdrawal; counsel_reviewed:false`.
`insteadly-credits withdrawal-inspect` prints that marker with the request events. No
schema migration is added. Email confirmations remain off; the durable in-account receipt
and status remain the available interface.

## Publication and downstream gates

After the gate succeeds, the public renderer hides only the presentation labels (title
suffix, provisional notice block, provisional/counsel-pending description sentence and
provisional badge) for the exact authorized pages. The legal acceptance titles returned
by the same site use the same presentation layer. Content remains `provisional: true`
internally; documents remain `noindex` and are not added to sitemaps or analytics.

The authorization never changes `FinalLegalDocument`, `WithdrawalPolicyStatus`,
`AnalyticsBootstrap`, notifications or retention. Those gates keep using the shared
finality check and therefore remain closed while the documents are provisional. The
temporary launch is not a 7A/7D/7E/legal exit.

## Temporary checkout scope and call-surface shutdown (7F-PR2)

The same authorization is the only temporary checkout scope. `market_ids` pins
`at-vienna` and `offer_ids` pins `calls-5`, `calls-10` and `calls-20`; no other market or
offer can use the exception. The dedicated resolver validates the live Price binding,
credits, price, currency, validity and tax treatment; the ordinary `PackPurchasable` and
all call/directory/scheduler resolvers are unchanged. `at-vienna` remains
`enabled:false` with every `Market.Gates` value false, and the public market API/table
still reports it call-unavailable.

The launch composition refuses active `calls`, scheduler, call transcript, telephony,
STT/TTS/dialogue, intake-assistant, translator and GA4 configuration. The call-card,
intake, call-request, appointment, transcript, directory and call-specific support read
routes are replaced with an explicit JSON 404 before session/phone middleware, and no
call worker starts. The listed routes are not a security boundary in the browser; the
server route shutdown is.

The live temporary Buy path additionally requires the owner-approved
`INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE` (customer-facing "calls not yet available /
credits cannot be used until the 7D call launch" copy plus the existing refund/withdrawal
link). The input has no default: without it production refuses the temporary live
checkout and the public pricing page renders no Buy action. The notice is rendered on
the public pricing/market pages and the credits screen; no copy is synthesized in code.
The temporary credit checkout does not require phone verification (account/session auth
is still required); this does not restore any test-phone fallback.

Production auth methods are limited by config to the live-verified `password` and
`google` methods. `phone` and `apple` are refused by production config until their
provider configuration and production-origin smokes exist. The 6E demo mode selector,
composition, seeder, `/api/v1/demo/seed` route, mock directory/call/translator/assistant
wiring and client demo/test labels are retired; test-only fixtures remain under test
code. No identity is deleted, no live purchase is made and no host/deployment action is
performed by this code PR.

## Fail-closed behavior

- No authorization file: the strict 7A production legal gate remains the only production
  path and refuses provisional content.
- Authorization file present but invalid, incomplete, stale or mismatched: production
  startup refuses.
- Labels are suppressed only after the full content/identity/page/note/withdrawal match
  succeeds; a failed gate stores no publication state.
- The owner authorization is not a substitute for a missing owner/legal input. If the
  tax/VAT or withdrawal wording or a required note resolution is absent, publication or
  checkout remains refused as applicable.

## References

- [7F plan](../plans/7f-launch.md) §3, §4.1, §4.5, §9
- [legal pack](../legal/README.md)
- [withdrawals runbook](withdrawals.md)
- [stripe live runbook](stripe-live.md)
