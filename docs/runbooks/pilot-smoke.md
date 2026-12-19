# Deterministic local pilot smoke

This is the local/test Stage 5C end-to-end smoke. It uses the in-repo browser fixture,
synthetic accounts/requests/credits/transcripts, a fake identity provider, a fake Stripe
API and a fake/no-network email capture. It makes **no** live Search Console/Bing/GA4,
telephony, LLM/translation, Firebase, Stripe, email, backup or crawler call. Passing it is
not a pilot or production launch and does not close any owner gate in
[pilot-readiness.md](pilot-readiness.md).

## Run

```bash
make web-e2e
```

The Playwright config starts the real embedded binary plus the test-only fixture servers
on loopback. The Stage 5C pilot fixture is a second instance of
`TestE2EAccountFixtureServer` on `127.0.0.1:18083` with `INSTEADLY_E2E_PILOT=1`; it is
isolated from the existing account fixture on `18082`. The pilot spec is
`web/e2e/pilot.spec.ts`. All non-loopback browser requests are blocked by the test
context. Synthetic fixture policy/periods are test-only and must not be copied as
production policy.

The preflight command is separate and read-only: `go run ./cmd/insteadly-preflight` (see
[pilot-readiness.md](pilot-readiness.md)).

## Checklist and expected observations

The spec is serial because the journey intentionally progresses through one owner and
then through retention/deletion on separate synthetic users. Shared fixture clock/state
is isolated to the pilot server.

1. **Public boundary and noindex.** From a clean synthetic pilot store, the reviewed
   English pages/sitemaps/robots/JSON-LD remain the Stage 1 set (only reviewed pages
   indexable, origin/host fail-closed); `/app/notifications`, `/app/appointments`,
   `/app/support`, account/export actions and APIs are noindex/no-store and absent from
   public search outputs.
2. **Synthetic account and purchase.** Create/sign in a synthetic account, accept the
   fixture's reviewed legal docs, verify the fixture phone, buy a test pack through the
   fake Stripe checkout, and see the credit lots/expiry. Create/confirm a synthetic call
   card and request.
3. **Booked outcome, appointment, notification and email exactness.** Drive a terminal
   booked outcome; the appointment is visible at `/app/appointments`. Run the
   notification sweep twice: exactly one in-app notification and one captured fake email,
   generic content with no health/card/transcript/practice/doctor detail and no subject ID
   or token in the link. Mark it read; repeated sweeps add nothing.
4. **Preferences, suppression and safe logs/audit.** Toggle call-outcome email off and
   verify a new terminal request adds no email; toggle in-app off and verify no new in-app
   row; re-enable and verify the fake bounce/suppression path stops further mail (the
   pilot uses a credit-expiry in-app notice so it stays under the fixture's per-practice
   24h contact limit). Assert fixture-captured logs and support audit contain no
   synthetic card/patient/transcript sentinels. (Pending email is captured only in the
   test-only fake, never sent.)
5. **Staff support path.** With fixture-seeded staff (a privacy admin and a support
   agent), create a scoped grant for a different actor; use `/app/support` to view the
   metadata and explicitly open the transcript. Verify non-staff/no-grant/expired-grant
   denials, audit rows that contain codes/counts only, and no health content in
   URLs/logs.
6. **Export.** Download the synthetic owner export through the fresh-reauth + confirm
   flow; verify a versioned JSON attachment with the reviewed owner-visible classes and
   policy exclusions (for example support-audit/third-party speech), no stored export
   copy in the fixture, and a cross-user IDOR 404. The synthetic export audit row has
   metadata only.
7. **Credit expiry and retention.** Grant a synthetic lot near expiry, advance the
   fixture clock and run the expiry sweep; verify one expiry notice. With the synthetic
   retention policy, run retention: transcript/call-health/notification rows are removed
   only after their configured clock, a call-health hold blocks that class, financial
   records remain, and the run proof has counts only. Release the hold and confirm the
   held class is then deleted.
8. **Account deletion.** Delete a separate synthetic account through the explicit
   reauth + confirm UI: fake provider deletion happens once, sessions are revoked, a
   fixture-seeded active call attempt makes the data worker report
   `blocked`/`active_calls` instead of deleting under it, finishing the synthetic
   attempt lets the next worker run complete, health data is deleted, financial rows and
   the tombstoned user/support audit/deletion proof remain, pending email is cancelled
   and no further email is captured, and repeating the deletion worker is idempotent.
9. **Kill switch.** Disable dialing and set cancel-active, run the call scheduler and
   verify a new request is not dialled; mutations require actor/reason. Re-enable only
   with actor/reason and verify a queued request can complete. Backup/restore remains the
   separate `make test-backup-restore` drill from Stage 5B, not part of this smoke.

Expected result: all pilot tests and existing Playwright/axe suites pass against
loopback servers with no console errors, no failed non-loopback requests and no live
credentials/providers. Screenshots/videos are off in the Playwright config; evidence is
the test output and the owner-controlled verification record.
