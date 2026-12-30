# Plans — team-zygote runs

## Giggy speech adapters (2026-12-17)

Approved at kickoff. Repo `artemidius/Insteadly`, base `main` (`79d0402`).
Merge authority: granted for this run (squash, delete branch after merge).

**Boundaries:** no changes to telephony/Twilio, dialogue, runner/agent, scheduler,
web UI, or the existing Mistral adapters. No port/domain changes unless the plan flags
them and the user approves. Default tests use fake servers only; no real provider
traffic except an explicitly gated live smoke (run only with user approval).

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | Giggy TTS adapter (`internal/adapters/tts/giggy`) + its config enum/wiring — streaming WS TTS → canonical PCM16 16k, voice/config, Abort, fake-WS tests | `feat/giggy-tts` | `docs/plans/giggy-tts.md` | ✅ merged PR #19 (0d6eecf) |
| 2 | Giggy STT adapter (`internal/adapters/stt/giggy`) + its config enum/wiring — live WS + batch `TranscribeFile`, config, fake-WS/HTTP tests | `feat/giggy-stt` | `docs/plans/giggy-stt.md` | ✅ merged PR #20 (fe9a9f3) |
| 3 | Integration + live smoke + docs — swapability integration test, gated live smoke (explicit approval only), docs + PROGRESS | `feat/giggy-integration` | `docs/plans/giggy-integration.md` | ✅ merged PR #21 (a1b8ada) |
| 4 | **Live-protocol fixes (from the gated live smoke)** — STT handshake tolerates `generation_updated` before `ready`; TTS switches from the 503 WS `stream-input` to working REST `mode=streaming`; valid German default voice; live smoke passes | `feat/giggy-live-fixes` | `docs/plans/giggy-live-fixes.md` | ✅ merged PR #22 (0dde76b) |

## Provider switch: Giggy speech + DeepSeek dialogue (2026-12-17, run 2)

Approved at kickoff: drop Mistral; Giggy for STT/TTS; DeepSeek `deepseek-flash` for dialogue.
Repo `artemidius/Insteadly`, base `main` (`357c1a2`). Merge authority: granted (squash, delete branch).

**Decisions:** Giggy TTS mode is configurable (`INSTEADLY_GIGGY_TTS_MODE`): default `fast`
(cheap; MP3), switchable to `streaming` (progressive PCM). Live STT stays streaming; batch
`TranscribeFile` moves to `mode=fast`. Mistral adapters/config/env/live tests/docs are retired
(removed) — git history keeps them. Merge authority is the same as run 1.

**Boundaries:** no Twilio adapter changes; no runner/agent/scheduler/web UI changes; no
port/domain changes; all default tests fake; live tests gated; no new deps except a pure-Go
MP3 decoder required for the Giggy Fast TTS mode.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 5 | DeepSeek dialogue adapter (`internal/adapters/dialogue/deepseek`) + config/wiring — OpenAI-compatible SSE, tool calls, non-thinking low-latency, model `deepseek-flash` | `feat/deepseek-dialogue` | `docs/plans/deepseek-dialogue.md` | ✅ merged PR #23 (26b7e7d) |
| 6 | Giggy TTS mode switch + batch STT fast — `INSTEADLY_GIGGY_TTS_MODE` fast(default)/streaming; fast via MP3 (pure-Go decode), streaming via PCM; STT `TranscribeFile` mode=fast | `feat/giggy-tts-modes` | `docs/plans/giggy-tts-modes.md` | ✅ merged PR #24 (2dd31ec) |
| 7 | Retire Mistral + provider switch — remove Mistral adapters/env/config/live tests/targets/docs; add `deepseek` dialogue provider; phone/no-phone live harnesses → Giggy+DeepSeek gates; docs + PROGRESS | `feat/provider-switch` | `docs/plans/provider-switch.md` | ✅ merged PR #25 (5ac2560) |
| 8 | **Live-gate robustness (from the first real runs)** — STT handshake buffer (64→~10 s) so Giggy's 10 s STT handshake can't overflow the listener; M0 live harness paced feeding; DeepSeek live-smoke script asks to finish | `feat/live-gate-fixes` | `docs/plans/live-gate-fixes.md` | ✅ merged PR #26 (cb8ea5c) |

## Insteadly MVP (2026-12-18)

Kickoff: the user asked for autonomous end-to-end delivery of the MVP using this team process.
Repo `artemidius/Insteadly`, base `main` (`5dd7f5d`). Merge authority: granted for this run
(squash, delete branch after merge). External gates that need a human or live provider remain
explicit gates; no live calls, live payments, real credentials or real health data are used.

**Boundaries:** preserve the pre-existing uncommitted Stripe Billing/Invoicing expansion in
the primary checkout; do not make subscriptions, WhatsApp/Telegram, native apps, clinic portals
or other out-of-MVP features; do not rewrite the Go hexagon or existing call engine; no real
clinic calls or live charges; no internal commercial analysis in the repository. The pack
numbers in `docs/mvp/agent-team-brief.md` are the only committed commercial facts. Use the
documented defaults: market-agnostic configuration; English is the only reviewed/indexable
locale until owner review; Austria/Vienna from the existing project README is the initial
market candidate but cannot be enabled for ordering until every Phase 0 market gate passes;
Stripe test mode and Firebase emulators/fakes for normal verification.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | Phase 1A — public SSR/SSG site, i18n/RTL, legal/consent, SEO/LLM foundation, server-side pricing catalogue and public pricing page | `feat/mvp-phase1` | `docs/plans/mvp-phase1.md` | ✅ merged [PR #28](https://github.com/artemidius/Insteadly/pull/28) (`46c23a4`) |
| 2 | Phase 1B — Firebase Auth (email/Google/Apple), server-side token exchange, phone verification, account/consent/deletion request | `feat/mvp-phase2` | `docs/plans/mvp-phase2.md` | ✅ merged [PR #29](https://github.com/artemidius/Insteadly/pull/29) (`36288b6`) |
| 3 | Phase 2 — directory/search, call-card form and assistant, Stripe test-mode call packs, expiring credit ledger and balance (reviewable increments 3A directory/card, 3B payments/credits) | `feat/mvp-phase3a` (3A), `feat/mvp-phase3b` (3B) | `docs/plans/mvp-phase3.md` | ✅ 3A merged [PR #30](https://github.com/artemidius/Insteadly/pull/30) (`3661e64`); 3B merged [PR #31](https://github.com/artemidius/Insteadly/pull/31) (`920f51c`); real test-mode purchase/refund verified, dispute/tax/legal gates open |
| 4 | Phase 3 — request scheduling, calls, appointments, live translated transcript, credit reserve/consume/release (reviewable increments 4A scheduling/calls/appointments/credits, 4B live transcript) | `feat/mvp-phase4a` (4A), `feat/mvp-phase4b` (4B) | `docs/plans/mvp-phase4.md` | ✅ 4A merged [PR #32](https://github.com/artemidius/Insteadly/pull/32) (`8bf1034`); 🔵 4B in review/open ([PR #33](https://github.com/artemidius/Insteadly/pull/33)) (owner transcript/migration 0008; live gates unrun) |
| 5 | Phase 4 — pilot readiness: notifications, support/audit, retention/export/delete, ops/runbooks, SEO/LLM launch (reviewable increments 5A notifications/support, 5B retention/ops, 5C SEO/pilot) | `feat/mvp-phase5a` (5A), `feat/mvp-phase5b` (5B), `feat/mvp-phase5c` (5C) | `docs/plans/mvp-phase5.md` | ✅ **all merged**: 5A [PR #34](https://github.com/artemidius/Insteadly/pull/34) (`c257b03`), 5B [PR #35](https://github.com/artemidius/Insteadly/pull/35) (`f7a248c`), 5C [PR #36](https://github.com/artemidius/Insteadly/pull/36) (`bee5612`). **Stage 5 code complete; live gates, policy/sign-offs and pilot launch remain open.** |

The stage list is a budgeted roadmap; a stage may be split into separately reviewed PRs if its
plan shows it cannot be reviewed safely as one increment.

## Phase 6 — launch completion (2026-12-19, run 3)

Kickoff: continue the accepted `docs/plans/mvp-phase6.md` under its §0 pass definition
(mock data, placeholder legal identity `Dohn Doe, Foobar GmbH`, Stripe test mode, Resend
sender `Insteadly <contact@insteadly.org>`, real Firebase auth). The release commit is already
merged to main as `06a0949` (PR #38). Base: `main` (`06a0949`). Merge authority: granted for
this run (squash, delete branch). The primary checkout is stale and is not used; the run
works from a clean worktree. Boundaries per `mvp-phase6.md` §8: no subscriptions/trials/
coupons, no WhatsApp/Telegram, no native apps, no extra markets/locales, no real clinic
calls, no real charges, no internal commercial analysis, and no final-production claims for
placeholder legal/real directory/live telephony/live payments.

This run's customer-facing completion stages (all acceptable under §0, deployed to
https://insteadly.org as each stage merges):

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | 6B — shared design system, redesigned public site, provisional legal pages, pricing page entry | `phase6/design-public` | `docs/plans/6b-design-public.md` | ✅ merged [PR #40](https://github.com/artemidius/Insteadly/pull/40) (`b4e2bfe`) |
| 2 | 6C — real Firebase auth (email/Google/Apple), consent, phone-verification attempt + blocker report, app shell and new personal dashboard replacing the legacy order landing | `phase6/auth-app` | `docs/plans/6c-auth-app.md` | ✅ merged [PR #41](https://github.com/artemidius/Insteadly/pull/41) (`2f024a7`), follow-up [PR #42](https://github.com/artemidius/Insteadly/pull/42) (`e9b2c6c`); live deployed/verified 2026-12-19; Firebase SMS billing and Apple provider-config blockers remain |
| 3 | 6D — Stripe test-mode pricing/checkout, credit grants/expiry, balance, receipts and purchase history | `phase6/payments-test` | `docs/plans/6d-payments-test.md` | ✅ merged [PR #43](https://github.com/artemidius/Insteadly/pull/43) (`7ea314d`) |
| 4 | 6E — clearly separated mock-backed directory/search, call cards + assistant, requests, live transcript, outcomes and appointments | `phase6/mock-flows-1` / `phase6/mock-flows-2` | `docs/plans/6e-mock-flows.md` | ✅ 6E1 merged [PR #44](https://github.com/artemidius/Insteadly/pull/44) (`cd2ee51`); 6E2 merged [PR #45](https://github.com/artemidius/Insteadly/pull/45) (`da53ad8`) |
| 5 | 6F — Resend email integration (`Insteadly <contact@insteadly.org>`, public contact `contact@insteadly.org`), live deployment, browser/E2E verification, screenshots, docs and final acceptance record | `phase6/email-launch` | `docs/plans/6f-email-launch.md` | ✅ merged [PR #46](https://github.com/artemidius/Insteadly/pull/46) (`ddcf5d2`); live deployed/verified 2026-12-19 (`ddcf5d2-phase6f`); see `docs/evidence/phase6f/live-verification.md` |

The visual baseline recovered from the host backup is recorded under
`docs/design/placeholder-baseline/`. Real legal identity/documents, real directory,
live telephony/transcripts and live payments remain the next pass and must not be claimed
as final production.

## Phase 7 — full production launch (2026-12-19, run 4)

Kickoff: take Insteadly fully into production under `docs/plans/mvp-phase7-production.md`.
Repo `artemidius/Insteadly`, base `main` (`8aeb4f9`), clean worktree
`/Users/q/Insteadly-phase7`. The stale primary checkout and its uncommitted B2B
subscription-billing work are not used. Merge authority: granted for this run (squash,
delete branch after merge). Worktree/branch: `phase7/production`.

Owner-confirmed inputs: operator **Insteadly S.r.l.**, Via Campania 38A,
80017 Melito di Napoli (NA), Italy; Firebase for phone verification; Stripe must move to
live production mode. The legal pack is final-form but still needs Italian/EU counsel
review. **Owner decision (2026-12-20):** the public site must not display VAT, tax code, REA
number/court, share capital, PEC, legal representative or DPO, and the production legal
gate requires only the operator name, registered address and contact email. This is not
counsel approval; counsel should confirm the legal effect. No registration data, legal
approval, directory record or provider agreement may be invented.

**Boundaries:** one-time call packs only (5/€3.99/1 month, 10/€6.99/3 months,
20/€12.99/6 months) with expiring credits; no subscriptions, clinic B2B plans, coupons,
new prices, WhatsApp/Telegram, native apps or extra markets; keep the Phase 6 redesign;
no demo/test data, test-phone fallback, mock providers, test-mode UI or provisional legal
pages in production; no real payments or calls to real clinics until the owner approvals
and legal gates are recorded.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | 7A — final legal identity/pages, consent/version design, withdrawal review, DPIA/ROPA/DPA/TIA and owner decisions | `phase7/legal-decisions` | `docs/plans/7a-legal-decisions.md` | ✅ merged [PR #48](https://github.com/artemidius/Insteadly/pull/48) (`fdc4fc6`); **engineering complete, publication blocked** on counsel/DPIA/DPA/TIA and withdrawal advice; owner decision 2026-12-20 removed registration/legal fields from the public site and production gate |
| 2 | 7B — Firebase production auth, real phone/SMS, Apple, production Admin/OAuth, Postgres sessions, remove test phone and demo accounts | `phase7/firebase-auth` | `docs/plans/7b-firebase-auth.md` | ✅ PR1 merged [PR #49](https://github.com/artemidius/Insteadly/pull/49) (`d8b96a2`); PR2 merged [PR #50](https://github.com/artemidius/Insteadly/pull/50) (`2a6af35`); **engineering complete, production blocked** on Blaze/SMS, Apple, Postgres DSN/backup, authorized domains and demo/test-account cleanup |
| 3 | 7C — Stripe live mode, live Prices/tax, Checkout/webhook/receipts, refunds/withdrawal, reconciliation | `phase7/stripe-live` / `phase7/stripe-withdrawal` | `docs/plans/7c-stripe-live.md` | ✅ PR1 merged [PR #51](https://github.com/artemidius/Insteadly/pull/51) (`b74ef36`) (live pack core and mode isolation); PR2 implemented in [PR #53](https://github.com/artemidius/Insteadly/pull/53) (withdrawal request/credit lifecycle behind the closed legal gate); PR3 refund execution/signed refund events/reconciliation/status UI implemented in [PR #54](https://github.com/artemidius/Insteadly/pull/54) (fake Stripe only; restricted `rk_live_` app key supported); **live mode still disabled**, no live key/Price/tax/receipt/charge/refund; all owner/counsel and 7D/7E/7F gates blocked |
| 4 | 7D — real sourced directory, market gates, production telephony/calls, clinic consent/AI disclosure, live transcript/outcome/appointment | `phase7/directory-calls` | `docs/plans/7d-directory-calls.md` | ⏳ planned |
| 5 | 7E — production notifications, support, retention/export/deletion, Postgres/secrets/backups/monitoring/rate limits | `phase7/production-ops` (plan) | [`docs/plans/7e-account-ops.md`](7e-account-ops.md) | 📝 plan in review ([PR #55](https://github.com/artemidius/Insteadly/pull/55)); production operations remain blocked on the owner/counsel inputs in the plan; implementation PRs pending |
| 6 | 7F — remove demo mode/labels/seeds/test data, production environment, SEO/analytics, launch locales, full journey and owner sign-off | `phase7/launch` | [`docs/plans/7f-launch.md`](7f-launch.md) | 📝 plan in review (temporary checkout-only launch authorized; full 7D/7E/legal exit blocked) |

## MVP unstick — invite-only UI + Stripe notes (2026-12-24, run 5 · team-morula)

Kickoff: restore control after a dirty pre-Phase-6 tree and wrong-direction Stripe Billing
work. Repo `artemidius/Insteadly`, base `main` (`f12eb03`). Merge authority: granted
(squash, delete branch after merge).

**Preserve (done before stages):** unique Billing/Invoicing experiment parked and pushed as
`wip/stripe-billing-experiment` (`fa5260b`); local `main` hard-reset to `origin/main`.
Do not merge the park branch into MVP.

**Product decisions:**
- Get service runnable; phone-call testing is the next goal after this run.
- Payments stay one-time call packs already on main; no new Stripe product work.
- Disable **public sign-up UI only** (hide buttons/links/routes); existing users sign in.
  Backend register/exchange may remain for tests/ops — do not invent API hard-blocks unless
  a route is purely a public CTA surface.
- Leave clear README notes: parked Billing vs live packs, how to run, payments after service.

**Boundaries:** no live Stripe keys, no telephony/provider live calls in this run, no
subscriptions/Billing merge, no force-push, no secrets, no large refactors. UI hide only
for sign-up. Prefer the smallest diff that makes CTAs and the sign-up page unreachable
from normal navigation.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| A | Hide public sign-up (public site CTAs + SPA route/links; tests updated) | `fix/hide-signup-ui` | `docs/plans/hide-signup-ui.md` | ✅ merged [PR #68](https://github.com/artemidius/Insteadly/pull/68) (`98bb0dc`); web e2e pilot support flake deferred |
| B | README Stripe wrap-up notes + local service boot verification | `docs/stripe-mvp-notes` | `docs/plans/stripe-mvp-notes.md` | ✅ merged [PR #69](https://github.com/artemidius/Insteadly/pull/69) (`efafa59`); `/healthz` 200 stubs verified; pilot e2e flake deferred |

## User roles, admin page and promo codes (2026-12-30, run 7 · team-zygote)

Kickoff: add `user` and `admin` roles; admins always see 1000 points, get an **Admin** entry
in the Account menu, and can manage users and promo codes. Repo `artemidius/Insteadly`,
base `main` (`3b7983b`). Worktree `/Users/q/Insteadly/.local/admin-run`; the primary stale
checkout and its uncommitted files are not touched. Merge authority: granted for this run
(squash, delete branch after merge).

**Owner decisions:** "points" means the existing spendable credits balance (1 point = 1
credit). An admin's displayed balance is always 1000. A promo code has an activation limit
(default 1), a points value and an "activate before" date. `ps.sborets@gmail.com` is seeded
as the first admin manually; admins can promote/demote users in the Users tab. Later owner
decisions: the activate-before date is an exclusive 00:00 UTC instant; promo points last
12 months from activation and are global across markets. Boundaries:
no live payments/provider traffic, no Stripe product/pricing changes, no new dependencies
unless the plan flags them, no unrelated refactors, no secrets, and do not overload the
existing account-lifecycle `status` field.

| # | Stage | Branch | Plan | Status |
|---|---|---|---|---|
| 1 | Roles + admin access + Users tab: role/suspension, admin-only API and route, Account menu **Admin**, Users tab (user stats, suspend/unsuspend, promote/demote), admin balance always 1000, seed `ps.sborets@gmail.com` as admin | `feat/admin-users` | `docs/plans/admin-users.md` | ✅ merged [PR #75](https://github.com/artemidius/Insteadly/pull/75) (`005cfea`); deployed to `insteadly.org` 2026-12-30 (migration 0019, 47 tables, health version `005cfea`, target account seeded admin via operator CLI); Postgres-gated Go tests and backup-restore tests passed; CI skipped on owner instruction (queued platform backlog) |
| 2 | Promotions tab: admin-only promo-code creation with points, activation limit (default 1) and activate-before date | `feat/admin-promotions` | `docs/plans/admin-promotions.md` | ✅ merged [PR #76](https://github.com/artemidius/Insteadly/pull/76) (`d5e6b07`); deployed to `insteadly.org` 2026-12-30 (migration 0020, 49 tables, health version `d5e6b07`); full Go/Postgres/race, web and admin Playwright suites passed; CI skipped on owner instruction (queued platform backlog) |
| 3 | Promo redemption on the payments section: validate code and expiry, respect activation limit, credit points/credits | `feat/promo-redemption` | `docs/plans/promo-redemption.md` | ✅ merged [PR #77](https://github.com/artemidius/Insteadly/pull/77) (`ceb75a7`); deployed to `insteadly.org` 2026-12-30 (no new migration; 1–20 / 49 tables, health version `ceb75a7`); full Go/Postgres-gated/race, web (194/194) and credits Playwright (8/8) suites passed; CI skipped on owner instruction (queued platform backlog) |
