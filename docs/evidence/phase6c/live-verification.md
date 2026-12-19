# Phase 6C live Firebase auth, shell and dashboard verification

**Live URL:** <https://insteadly.org>  
**Artifacts:** `2f024a7-phase6c` and the follow-up `e9b2c6c-phase6c-fix`  
**Environment:** `development`, `auth.mode=firebase`, methods `password,google,apple,phone`,
`auth.test_phone_fallback=true` (non-production only), Firebase project `insteadly-2b9ad`.
**Date:** 2026-12-19  
**Account:** synthetic test account `ps.sborets+insteadly-phase6@gmail.com` (the owner alias).

> **Stage 7B PR 1 update (2026-12-19):** the isolated test-phone fallback was removed from
> the product: the config flag, client field, `POST /api/v1/account/test-phone-verification`,
> `phone_test_verified` field, UI panel and `test_phone_verified_at` marker are gone;
> migration `0013_drop_test_phone_verification.sql` clears test-only phone numbers and drops
> the 0012 marker column. The 6C statements below remain as history and are not a current
> contract.

## Verified live

- `GET /api/v1/public/client-config` reported `auth.mode=firebase`, `available=true`,
  methods `password,google,apple,phone`, the Firebase web config, and `legal.ready=true`
  with the provisional privacy/terms documents.
- Email/password **sign-up** on `/app/sign-up`, with both provisional legal checkboxes
  accepted, created a real Firebase user and landed on `/app/verify-email` with the
  dashboard reachable via "Continue to the app". No legacy order form appeared.
- The verification email was sent. For the synthetic test account the address was marked
  verified through the Firebase Admin API (test setup), then "I've verified — refresh"
  synced the server state and the dashboard showed "Email status: Verified".
- **Sign-out** from the account menu revoked the session and returned to sign-in;
  email/password **sign-in** returned to the dashboard. Browser reloads kept the durable
  HttpOnly session while the process stayed up. A server restart signs the test account out
  because the local development session store is in memory; the production Postgres
  session store/restart durability remains next-pass work and was not claimed.
- **Forgot password** sent the Firebase reset email and showed the generic success state.
- The **test-only phone fallback** works end to end: the account now shows
  `+43000000000 · Test mode — no SMS was sent`; the dashboard recognises the test marker,
  and the 6D test checkout accepted it. The real send path was attempted: Firebase presents
  an interactive reCAPTCHA and the SMS provider then returns `BILLING_NOT_ENABLED` while
  billing is disabled. Real phone verification is therefore **not** claimed; the exact
  blocker is Firebase project billing disabled. The automated check used the same
  `/api/v1/account/test-phone-verification` endpoint the test panel calls, because the
  interactive reCAPTCHA challenge cannot be solved by the automation; a human can complete
  it and use the panel.
- **Google:** after the follow-up fixed the popup resolver, "Continue with Google" opens
  Google's real OAuth sign-in page (`accounts.google.com`) for the Firebase project. The
  owner's Google account is required to finish; the integration code and provider
  configuration are wired. Before the fix the live error was `auth/argument-error`.
- **Apple:** the Firebase provider is enabled but reports client ID `Insteadly.org` and an
  empty `appleSignInConfig`. The live button shows "Apple sign-in is not configured for
  this deployment. Use email or Google instead." The remaining owner input is the Apple
  Developer Service ID/key/team configuration; this is an exact blocker, not a UI bug.
- **Privacy & data:** current/accepted legal versions and the five legal-document links
  render. **Export** returned `200` and downloaded the account JSON after the follow-up
  added the provisional retention/export policy; the retention worker remains off. Account
  deletion removes sign-in immediately and the page states honestly that orders, calls and
  transcripts are not erased by that action yet; full retention/deletion is next-pass.
- No staff `Support` link is in the customer shell. Help goes to the reviewed public
  `/en/help` page; `/app/support` remains a direct operator route.

## Evidence

- [live dashboard](live-dashboard-6c.jpg) — the new personal dashboard at `/app/` after the
  live 6D purchase, with credits, purchase history, phone test-mode state and the
  notifications card still showing the expected pre-6F error.
- Stage-branch evidence is in [README.md](README.md) and the 15 sign-in/sign-up/dashboard/
  account/privacy screenshots in this directory.

## Remaining blockers / next pass

- Real phone verification needs Firebase billing enabled (or an owner-approved fallback);
  `BILLING_NOT_ENABLED` is the provider response.
- Apple needs the Apple Developer Service ID/key/team configuration in Firebase.
- Google end-to-end completion needs the owner's Google account; the OAuth popup opens.
- The live host stays `development` with test-mode payments and provisional legal/retention
  documents; production Postgres, session durability across restarts, final legal and live
  providers are not claimed.
