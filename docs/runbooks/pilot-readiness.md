# Pilot readiness, sign-off checklist and owners

**Status:** Stage 5 is code complete and all increments are merged; a public demo is live
at <https://insteadly.org> (2026-12-19). This checklist does **not** claim a pilot or
production launch. Merging Stage 5A/5B/5C, a green build, the local preflight, the local
browser smoke and the demo deployment are not the Stage 5 exit. The exit still requires
every live/legal/provider/backup/support sign-off in
[docs/plans/mvp-phase5.md §10.2 and §11.3](../plans/mvp-phase5.md). The demo runs auth off,
local storage, stub providers and calls/scheduler/packs/notifications/support/retention/
metrics/rate limits off; its runtime details and owner gates are in
[demo-deployment.md](demo-deployment.md).

## Local preflight (read-only, no live calls)

Run from the repo with the same non-secret config the process uses:

```bash
go run ./cmd/insteadly-preflight
```

It opens the configured store read-only (local `OpenReadOnly` never creates directories;
Postgres `postgres.New` + `AppliedMigrationVersions` + `TableCount` +
`CleanStoreCounts` never migrates), loads configured policy files, and prints only safe
state/counts. It fails non-zero for missing local storage/config, invalid configured
policies, a migration-set or table-count mismatch, a reserved version-3 gap, or
non-zero clean-store markers.
It reports outbox backlog, credit-expiry interval/due users, retention last run/blocked
deletions, support operator/grant counts and metrics/rate-limit config. It does not call
Search Console, Bing, GA4, email, Stripe, telephony, Firebase, an LLM, a backup store or
any other provider, and it does not prove a live gate.

Local example (synthetic empty store; expected `local_preflight=ok` and all
`owner_gate.*=open`):

```bash
dir="$(mktemp -d)"
INSTEADLY_STORAGE_LOCAL_DIR="$dir" go run ./cmd/insteadly-preflight
rmdir "$dir"
```

Expected migration reporting: for Postgres, the embedded set
`{1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20}` exactly, `migrations.expected_tables=49`
(public base tables including `schema_migrations`), version 3 absent and
`clean_store.clean=true`; for local storage the report marks migrations and clean-store
checks not applicable. The production database baseline before the owner-authorized
migration window is 1–16/44 tables; use
[production-migration.md](production-migration.md) for the controlled checks and
[backup-restore.md](backup-restore.md) for the Postgres 18 encrypted/off-site restore
recipe. Never point this command at production just to "check" a live provider — external
gates require the owner sign-offs below.

## Deterministic local pilot smoke

Run `make web-e2e`; see [pilot-smoke.md](pilot-smoke.md) for the fixture boundary, exact
journey and expected observations. Both fixtures are loopback-only, use synthetic data
and make no live calls. A separate encrypted/off-site restore drill is
`make test-backup-restore` (local synthetic Postgres 16 containers) and is not production
backup evidence; the production restore recipe remains an owner-authorized operation.

## Open gates and required sign-off (owner/counsel/ops)

Every row remains **OPEN** until the owner records dated evidence. Checkboxes are for the
launch record, not a checkout change.

- [ ] **Live email provider/domain/legal:** provider selection, sender domain,
  SPF/DKIM/DMARC, DPA/retention, bounce/complaint feedback + signature mapping,
  idempotency-key support, legal basis/consent/preferences and reviewed notification
  policy. Only `log`/test fake exist in the repo.
- [ ] **Legal/counsel/DPO:** reviewed privacy/terms/cookie/imprint/subprocessor and
  email/notification policy; retention schedule/periods, financial/legal holds,
  legal-acceptance retention, export scope (support-audit/third-party speech), support
  access policy, incident notification, Help/About/legal content and reviewed locales.
  No period or legal text is committed by 5C.
- [ ] **Support/admin credentials and operating model:** production staff accounts,
  allowlist provisioning, privacy-admin operators, grant workflow/two-person operation,
  production admin credentials and host/DB authentication. No production staff credential
  exists here.
- [x] **Demo deployment:** public site + embedded SPA are live at
  <https://insteadly.org> (2026-12-19), on the existing nginx/TLS host. This is a
  code-complete demo only: auth off/accounts disabled, local storage, stub providers,
  calls/scheduler/packs/notifications/support/retention/metrics/rate limits off. It does
  not close any production/pilot gate.
- [ ] **Operations/deployment:** production deployment, data region, secret store and
  rotation, backup schedule/encryption/off-site storage, production restore drill,
  monitoring/alert routing/on-call, owner-supplied trusted-proxy/rate-limit values and
  distributed rate limits. Metrics/rate limits remain default-off/local and 5B backup
  evidence is local only.
- [ ] **Payments/credits:** live Stripe mode, tax/consumer/refund/chargeback/dispute/
  receipt evidence, live-provider reconciliation and published credit/refund/expiry
  terms. No live payment was made by 5C.
- [ ] **SEO/LLM measurement:** Search Console/Bing verification and sitemap submission,
  GA4 property/privacy/consent review, production crawler/CDN/WAF evidence, Core Web
  Vitals, prompt baseline and referral measurement. Owner steps are in
  [seo-measurement.md](seo-measurement.md); no live call is made by tests.
- [ ] **Reviewed content/locales:** only the Stage 1 reviewed English pages are indexable.
  New locales/pages require translation, legal/medical/claims review, locale metadata,
  hreflang/sitemap/allowlist, RTL/QA, support/legal contact and market enablement. A
  locale is never added by a code/config flag alone.
- [ ] **Carried Stage 3/4 gates:** real-phone/telephony, production telephony/caller ID,
  call/transcript consent, directory/licensing, live/partner journeys, provider and
  health-data approvals, live translator/provider approval, production
  Firebase/Apple/phone setup. No 5C code or local smoke substitutes for these.
- [ ] **Pilot cohort/invite and success metrics:** owner defines eligibility,
  invitation, staffing/support process and success-metric definitions; no self-service
  invite/cohort system is added. Record the owner-approved definitions without
  committing internal commercial analysis or targets.

## Sign-off owners

| Area | Required owner | Evidence to record |
|---|---|---|
| Scope, pilot cohort, success metrics, launch decision | Product owner | Dated approval; cohort eligibility/invite/staffing; metric definitions (no health data in the record) |
| Legal documents, retention/holds/export/support/email policy, notifications, locales/content review | Counsel/DPO | Reviewed document versions, policy file version/path outside repo, locale/content approval |
| Deployment, data region, secrets, backups/restore, monitoring/alerts, on-call, incident/kill switch | Security/ops | Production run record, restore drill result, alert route, incident owner |
| Stripe live, tax, receipts, refunds/chargebacks, reconciliation, published credit terms | Payments/finance | Live-mode/property evidence and reconciliation result |
| Staff allowlist/grant process and support runbooks | Support lead | Named operator workflow, two-person/ticket process, runbook review |
| Implementation, tests, migrations, rollback | Engineering | This branch's test/lint/build evidence and the 5C rollback note (`docs/plans/mvp-phase5.md §10.3`) |

No sign-off is implied by this document. Keep production/legal/provider/payment/phone/
retention/support gates open until the named owner records evidence. This checklist
never asserts that a pilot or production launch happened.
