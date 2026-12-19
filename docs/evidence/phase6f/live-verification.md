# Phase 6F live verification and final pass record

**Live URL:** <https://insteadly.org>  
**Artifact:** `ddcf5d2-phase6f` (main `ddcf5d2`)  
**Date:** 2026-12-19 (Europe/Vienna)  
**Host backup:** `/var/backups/insteadly-20261219T145437Z-phase6f`  
**Environment:** `development` (this pass is **not** a production launch). The host runs
real Firebase auth with 6C's isolated test-phone fallback, 6D's `catalogue.mode=payment_test`
and Stripe test-mode call packs, 6E's `demo.mode=mock`, and 6F's notifications with the
`resend` email provider. The shipping catalogue and production remain fail-closed/refused.

**Account:** synthetic owner-alias test account
`ps.sborets+insteadly-phase6@gmail.com`. No real patient data, real calls, real money or
real user recipients were used. The test account's phone is the labelled 6C test marker
`+43000000000` (no SMS was sent); real SMS remains blocked by Firebase billing.

## Deployment checks

- `/healthz` → 200, `version=ddcf5d2-phase6f`.
- The startup summary reported `demo.mode=mock`, `auth.mode=firebase`,
  `notifications.enabled=true`, `notifications.policy_file_configured=true`,
  `notifications.email_provider=resend`, `notifications.email_key_configured=true` and
  `notifications.email_from=contact@insteadly.org` (no secret values).
- Read-only preflight as the `insteadly` user confirmed
  `notifications.enabled=true`, `notifications.policy_file_configured=true`,
  `notifications.policy_version=PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed`,
  `notifications.email_provider=resend`, `notifications.email_key_configured=true`,
  `notifications.credit_expiry_interval=0s`, `notifications.outbox.pending=0`,
  `notifications.outbox.state.sent=1`, `local_preflight=ok`.
- The Resend domain `insteadly.org` is verified for sending and receiving; the
  `contact@insteadly.org` inbox exists and received the direct sender tests. Production
  notifications/email remain refused; no live mode or live payment was enabled.

## Customer journey observed live

1. **Public site and legal.** The redesigned `/en/` home, `/en/pricing` (visible test-mode
   notice and server-generated per-pack Buy targets) and provisional legal pages render.
   The Imprint contact and Help contact are `contact@insteadly.org`; the old
   `insteadly@job-adapter.com` no longer appears. The footer links the provisional call
   consent and call transcript consent pages. `/app/` returns `X-Robots-Tag: noindex,
   nofollow`; robots and the sitemap load. The public pages had no "coming soon",
   "not orderable", "Sign-in unavailable" or raw/unavailable core screens.
2. **Auth and dashboard.** Email/password sign-in through real Firebase returned to the
   new `/app/` dashboard (not the legacy order page). The demo seed is idempotent across
   the deploy restart: the dashboard retained the same two seeded/confirmed requests and
   added the new email-triggering request. The live dashboard shows demo-labelled
   practices, 13→12 available credits, the paid 10-call purchase and refunded 5-call
   purchase, three booked outcomes, a next appointment, the three in-app notifications
   and the account email/phone status.
3. **Mock-backed flows.** `/app/search` lists six clearly labelled demo practices with
   reserved dummy phone numbers. The call-card form and deterministic demo assistant
   returned suggestions (reason, `de`, dermatology) without an external provider. The
   call-card review required the two call-consent documents and the reviewer/authority
   confirmations. Confirming created a request, the real scheduler + non-dialling mock
   runner completed the call, and the request page showed the booked outcome
   (`Demo Dermatology Practice One`), a `DEMO-...` confirmation reference, the four
   original/translated live-transcript segments, call history and demo-labelled practice
   snapshot. The request subtitle now correctly says the final transcript appears below
   when captured.
4. **Notifications and Resend email.** `/app/notifications` now shows the email options
   with no "email not enabled" notice. Checking **Email** for **Call outcomes** and saving
   persisted across reload. A new call-card request (`73cf93d7a79ca952c2620e9f546e1f5f`)
   completed at 15:55 Europe/Vienna; the worker's outbox showed `sent=1`. Resend reports
   one delivered email from `contact@insteadly.org` to the verified test account, subject
   "Insteadly: update about your call request", with a generic body linking to the app and
   no health/practice/card/transcript content. The matching in-app notification is listed.
   The contact inbox also receives mail at `contact@insteadly.org`.
5. **Test-mode payments.** The 6D test purchases remain on the host: a €6.99 10-call pack
   (paid, 10 credits, expiry 2027-03-20, receipt) and a €3.99 5-call pack (refunded,
   credits revoked, receipt). No real charge was made. The credits/purchase history and
   receipts are visible in the app. The 6D live evidence is in
   [phase6d/live-verification.md](../phase6d/live-verification.md).
6. **Mobile.** At 390×844 the dashboard and public home render without horizontal
   overflow; the browser reported no console errors and no failed same-origin requests.
   The desktop public home, pricing, dashboard, notifications, request transcript and
   legal/contact pages were also checked.

## Evidence files

- [live home](live-home.jpg), [live home mobile](live-home-mobile.jpg)
- [live pricing](live-pricing.jpg)
- [live dashboard](live-dashboard-final.jpg), [live dashboard mobile](live-dashboard-mobile.jpg)
- [live request/transcript](live-request-transcript.jpg)
- [live notifications and email preference](live-notifications-email.jpg)
- [live legal imprint and contact](live-legal-contact.jpg)
- [live 6E dashboard after demo seed](../phase6e/live-dashboard-host.jpg)
- [live 6C auth/dashboard checks](../phase6c/live-verification.md)
- [live 6D purchases/refund](../phase6d/live-verification.md)
- [local 6F verification (fake Resend, no host)](local-verification.md)

## Not claimed / next pass

- The host remains `environment=development`; this is a test/demo pass, not production.
- Real phone SMS is blocked by Firebase billing (`BILLING_NOT_ENABLED`); the isolated
  6C test marker is labelled and refused on the real call path.
- Apple sign-in is enabled in Firebase but has no Apple key/team/service ID; the button
  reports that exactly. Google's OAuth popup opens and requires the owner's Google
  account to complete.
- Real legal identity/consents, a real reviewed directory, live telephony/transcripts,
  live payments/tax and production Postgres/session durability remain the next pass.
- The live local-storage session store is in memory, so a service restart signs users
  out; production session durability is not implemented here.
