# Insteadly demo deployment

**Live URL:** <https://insteadly.org>  
**Deployed:** 2026-12-19  
**Status:** demo, code-complete. **Not a production or pilot launch.**

The public server-rendered site is at `/en/`, the embedded SPA at `/app/`, and health at
`/healthz`; `/` redirects to `/en/`. The site replaces the old “Coming soon in Vienna”
placeholder that was served from the same host.

## What is live

- Public SSR site: home, how-it-works, pricing, markets, safety (only the reviewed English
  pages are indexable; Help/About/legal remain drafts/noindex).
- Embedded React SPA at `/app/`, noindex, served by the Go binary.
- `/healthz`, `/robots.txt`, `/sitemap.xml` and `/sitemaps/en.xml`.
- HTTPS with the existing Let’s Encrypt certificate (valid through 2027-03-17).
- The domain remains at its existing DNS; no domain or DNS move was needed. Only the
  `insteadly.org` nginx vhost was replaced. Other vhosts on the host were not changed.

## Host layout (owner-managed host)

- Deployed binary: `/opt/insteadly/bin/insteadly`
- Service: `insteadly.service` (systemd), user/group `insteadly`, `MemoryMax=512M`
- Data: `/var/lib/insteadly/data` (local storage, single process)
- Runtime config: `/etc/insteadly/insteadly.env` (no secrets)
- Nginx vhost: `/etc/nginx/sites-available/insteadly.org` (enabled);
  `nginx -t` was run before reload
- Backup of the old placeholder and vhost: `/var/backups/insteadly-20261219/`
- TLS certificate: `/etc/letsencrypt/live/insteadly.org/` (existing; auto-renewal is the
  host’s existing certbot setup)

## Demo runtime configuration

The deployed environment is deliberately conservative:

```text
INSTEADLY_ENVIRONMENT=development
INSTEADLY_HTTP_ADDR=127.0.0.1:8080
INSTEADLY_HTTP_PUBLIC_URL=https://insteadly.org
INSTEADLY_PUBLIC_SITE_ORIGIN=https://insteadly.org
INSTEADLY_FIREBASE_PROJECT_ID=insteadly-2b9ad
INSTEADLY_AUTH_MODE=off
INSTEADLY_STORAGE_PROVIDER=local
INSTEADLY_STORAGE_LOCAL_DIR=/var/lib/insteadly/data
INSTEADLY_LOG_FORMAT=json
INSTEADLY_LOG_LEVEL=info
INSTEADLY_SCHEDULER_ENABLED=false
INSTEADLY_CALLS_ENABLED=false
INSTEADLY_CALL_PACKS_MODE=disabled
INSTEADLY_CATALOGUE_MODE=shipping
INSTEADLY_CALL_TRANSCRIPT_ENABLED=false
INSTEADLY_NOTIFICATIONS_ENABLED=false
INSTEADLY_SUPPORT_ENABLED=false
INSTEADLY_RETENTION_ENABLED=false
INSTEADLY_RATE_LIMITS_ENABLED=false
INSTEADLY_METRICS_ENABLED=false
INSTEADLY_PAYMENTS_PROVIDER=stub
INSTEADLY_TELEPHONY_PROVIDER=stub
INSTEADLY_DIALOGUE_PROVIDER=stub
INSTEADLY_STT_PROVIDER=stub
INSTEADLY_TTS_PROVIDER=stub
INSTEADLY_NOTIFY_PROVIDER=off
INSTEADLY_AUDIO_ENABLED=false
INSTEADLY_RECORDING_ENABLED=false
INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=off
```

This block records the original placeholder-demo launch configuration. Later stages
(6B–6F) update keys in the same file in separate sections below; the host remains
`environment=development`. No provider key, Stripe secret, staff credential or real user
data was on the host for the original demo; the Resend key is staged later in the
root-only secrets drop-in (Stage 6F below). `INSTEADLY_API_KEY` is unset; the legacy
scheduler is disabled.
The Firebase project ID is recorded for the later auth gate, and the owner has since
provisioned a Firebase Admin service-account file plus Firebase web config on the host for
the Stage 6C rollout (referenced through `INSTEADLY_FIREBASE_CREDENTIALS_FILE`; not
committed). They are not used while `INSTEADLY_AUTH_MODE=off`; `firebase.credentials_configured`
stays false until the owner deploys Stage 6C with that environment.

**Accounts:** `auth.mode=off` is intentional. `/app/` loads the real SPA and redirects to
its safe “Sign-in is not available — user accounts are not configured for this deployment”
state. The SPA does not probe `/api/v1/auth/me` in this mode (a release fix on this
deployment branch), so the page has no console errors. To enable accounts the owner must
complete the legal and Firebase gates below; do not switch to `firebase`/`cookie` before
that review.

## Build and deploy

Run from a clean worktree on the release source (never modify the primary checkout):

```bash
# After frontend tests (does not overwrite the deployable binary):
cd web && npm ci && npm test && cd ..

# The deployable local artifact, exactly as required:
DEVELOPER_DIR=/Library/Developer/CommandLineTools make build

# Linux artifact for the host; same embedded SPA, same webembed tag:
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -tags webembed -trimpath \
  -ldflags "-X main.version=9680a02-demo" \
  -o /tmp/insteadly-linux-amd64 ./cmd/insteadly

# Install on the host and restart:
scp /tmp/insteadly-linux-amd64 root@insteadly.org:/tmp/insteadly-deploy-remote/insteadly
ssh root@insteadly.org '
  systemctl stop insteadly
  install -o root -g root -m 0755 /tmp/insteadly-deploy-remote/insteadly /opt/insteadly/bin/insteadly
  systemctl start insteadly
  systemctl is-active insteadly
  curl -sS http://127.0.0.1:8080/healthz
'
```

`make verify` was not run after the final `make build`; its Go-only build path would
overwrite `bin/insteadly` with the placeholder SPA. Use `make build`, then only targeted
tests/builds that do not replace the artifact. The auth-off regression was verified with
`cd web && npm test` (24 files / 122 tests), including the assertion that `/auth/me` is not
called when auth is off.

## Nginx behavior

The `insteadly.org` vhost proxies all dynamic paths to `127.0.0.1:8080` and preserves the
`Host` header so canonical origin/host checks use `https://insteadly.org`. The old
placeholder CSP (`script-src 'none'`) was removed; the Go public site sets its own CSP.
Nginx still adds `Permissions-Policy`, `Referrer-Policy`, `X-Content-Type-Options`,
`X-Frame-Options`, redirects `www` to the apex, and serves `/favicon.ico`/`/favicon.svg`
from the existing brand icon. SSE paths are proxied HTTP/1.1 with buffering off.

If the vhost is changed, back up the current file, run `nginx -t`, and only then
`systemctl reload nginx`. The deployment used the existing TLS certificate and no DNS
change.

## Verification evidence

Local (rebuilt binary):

- `GET /` → 302 `/en/`
- `GET /en/` → 200, real Insteadly page
- `GET /app/` → 200, embedded SPA (no “web app not built”)
- `GET /healthz` → 200 JSON
- `GET /robots.txt`, `/sitemap.xml`, `/sitemaps/en.xml` → 200

Live HTTPS:

- `curl -I https://insteadly.org/` → 302 `Location: /en/`
- `curl https://insteadly.org/en/` → 200, title “Phone calls to medical practices,
  handled by AI | Insteadly”, canonical `https://insteadly.org/en/`
- `curl https://insteadly.org/app/` → 200, SPA assets; `/app/` redirects to the SPA’s
  sign-in-disabled state
- `curl https://insteadly.org/healthz` → 200 with `auth=off`, stub providers, local storage
- `/robots.txt` → 200 with sitemap; `/sitemap.xml` → 200; `/sitemaps/en.xml` → 200
- assets `/assets/index-B7U1j0y9.js`, `/assets/index-nti3N63C.css` → 200
- `/favicon.ico`, `/favicon.svg`, `/site/assets/favicon.svg`, `/site/assets/site.css` → 200
- `https://www.insteadly.org/` → 301 `https://insteadly.org/`
- `/app/` has `X-Robots-Tag: noindex, nofollow`

Browser (Playwright/Chrome):

- `/en/`: no console errors, no failed requests; 4 requests all 200
- `/app/`: no console errors, no failed requests; 4 requests all 200 after the auth-off
  SPA fix
- Screenshots: [live home](../evidence/live-home.png) and
  [live app sign-in-disabled state](../evidence/live-app.png)

The placeholder title “Coming soon in Vienna” is gone; the live response is the real
Insteadly site.

## Stage 6C deployment inputs (owner action; not applied by this pass)

The Stage 6C branch is implemented and tested locally only. The live host above still runs
`INSTEADLY_AUTH_MODE=off`; do not treat the branch as deployed until the owner installs the
artifact and applies these inputs. Never commit or print the service-account JSON or
Firebase API secrets.

```text
# Keep the current live environment label for now.
INSTEADLY_ENVIRONMENT=development

# Customer app auth (Firebase is the only customer path in the SPA).
INSTEADLY_AUTH_MODE=firebase
INSTEADLY_AUTH_METHODS=password,google,phone    # add apple only after Apple is configured
INSTEADLY_FIREBASE_PROJECT_ID=insteadly-2b9ad
INSTEADLY_FIREBASE_API_KEY=<owner-provided public Firebase web API key>
INSTEADLY_FIREBASE_AUTH_DOMAIN=<owner-provided Firebase auth domain>
INSTEADLY_FIREBASE_APP_ID=<owner-provided Firebase web app id>
INSTEADLY_FIREBASE_CREDENTIALS_FILE=/etc/insteadly/firebase-adminsdk.json

# Owner export works with the provisional policy file while the retention/deletion
# workers stay off. The artifact is not-owner-reviewed; its periods are placeholders.
INSTEADLY_RETENTION_POLICY_FILE=<host path to deploy/phase6c/retention-policy.provisional.json>
INSTEADLY_RETENTION_ENABLED=false
```

Deployment checks and constraints:

- Deploy the 6B design-system/legal artifact first and verify the public legal pages are
  served. `GET /api/v1/public/client-config` must show `legal.ready=true` before any auth
  screen is usable; never fake reviewed versions.
- Verify startup logs show `auth.mode=firebase`, `environment=development` and
  `firebase.credentials_configured=true`. `/healthz` exposes only the sanitized summary.
- Do not flip `INSTEADLY_ENVIRONMENT=production` yet: production currently refuses test-mode
  call packs and Stage 5 notifications/support. Stage 7B also requires Postgres sessions
  (`INSTEADLY_STORAGE_PROVIDER=postgres` + a DSN) and an `https://`
  `INSTEADLY_HTTP_PUBLIC_URL`; neither the local demo store nor this development host is
  production composition. Coordinate the label change with 6D/6F and read
  [auth-production-readiness.md](auth-production-readiness.md). The production startup gate
  (legal readiness, zero legacy password users, no emulator, Postgres/HTTPS and Admin
  credentials) is exercised by Go tests rather than by this deployment. The old
  `INSTEADLY_AUTH_TEST_PHONE_FALLBACK` setting was removed in Stage 7B PR 1; a stale value
  now fails configuration loading as an unknown variable, so remove it from the host
  environment before deploying.
- The Stage 6C export fix sets `INSTEADLY_RETENTION_POLICY_FILE` to the provisional
  `deploy/phase6c/retention-policy.provisional.json` artifact with
  `INSTEADLY_RETENTION_ENABLED=false`. This wires `DataPrivacy` so
  `POST /api/v1/account/exports` no longer returns `503 export_unavailable`; it does not
  run the retention or account-deletion data workers. The provisional version is marked
  `not-owner-reviewed`, its retention periods are placeholders and
  `legal_acceptances.on_account_deletion` is conservatively `retain`. Account deletion
  still removes provider sign-in immediately, tombstones the email and revokes sessions,
  while remaining data deletion stays pending for a later reviewed retention pass. Do not
  enable the workers until owner/counsel review.
- Recommended launch methods while providers are blocked: omit `apple` (Firebase reports
  client ID `Insteadly.org` with an empty `appleSignInConfig`) and keep `phone` only for the
  verification path. Live phone sending is blocked by Firebase billing
  (`BILLING_NOT_ENABLED`); the Stage 6C test fallback was removed in Stage 7B PR 1 and is
  not live phone verification.
- After deployment, re-run the live browser checks for email/password and Google sign-in,
  password reset, email verification, consent recording, reload/session, sign-out, account
  and privacy pages, and record the exact Apple and phone provider errors. Those live
  results are not claimed by this branch's local fixture/Playwright pass.

## Stage 6D payment-test inputs (owner action; not applied by this pass)

The Stage 6D branch is implemented and tested locally only; it does **not** deploy or
run the host purchase. The live host above keeps the shipping catalogue fail-closed. To
run the complete test-mode purchase journey, the owner deploys the artifact and applies
these inputs from the host secret store (never commit or print values):

```text
INSTEADLY_ENVIRONMENT=development
INSTEADLY_CALL_PACKS_MODE=test
INSTEADLY_CATALOGUE_MODE=payment_test
INSTEADLY_STRIPE_SECRET_KEY=<existing test-mode sk_test_ key>
INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=<existing separate pack endpoint secret>
INSTEADLY_HTTP_PUBLIC_URL=https://insteadly.org
INSTEADLY_CALLS_ENABLED=false
```

Do not switch `INSTEADLY_ENVIRONMENT=production`: production refuses both the test pack
mode and the payment-test catalogue. The separate Stripe test-mode webhook endpoint for
`/webhooks/payments/stripe/credits` must be enabled with the event set the handler needs:
`checkout.session.completed`, `checkout.session.async_payment_succeeded`,
`checkout.session.async_payment_failed`, `checkout.session.expired`, `charge.succeeded`,
`charge.refunded`, `charge.dispute.created` and `charge.dispute.closed`.

Deployment and browser checks (owner):

- Startup summary must show `catalogue.mode=payment_test` and `call_packs.mode=test`, with
  no secret values. Shipping config must still refuse test-mode checkout.
- `/en/pricing` shows the visible test-mode notice, each pack has a server-generated Buy
  target `/app/credits?pack=<offer_id>`, and `/en/markets` labels the test market instead of
  advertising a launched market. No Product/Offer JSON-LD is present.
- Open the public pricing page in a private browser, choose the 5-call pack, sign in with a
  synthetic test account, and land on `/app/credits?pack=calls-5` with the pack selected.
  Confirm the server-side phone gate is satisfied by a genuinely provider-verified test
  account, not a new bypass. The Stage 6C test-phone fallback was removed in Stage 7B PR 1;
  do not restore it or add a replacement test button.
- Press Buy once, complete Stripe-hosted **test** Checkout with Stripe's documented test
  card only, and confirm the return `/app/credits?checkout=success&purchase=…`.
- After the signed webhook verify one paid purchase, one 5-credit lot, one `grant` entry,
  the balance/expiry, the receipt link (including the `charge.succeeded` metadata path) and
  one purchase-history row. Replay/redeliver an event to prove no double grant. Refund the
  test purchase and verify the signed refund event revokes available credits. Cancel once
  and confirm no lot. Report console/network errors, mobile/RTL and the phone gate.
- Save redacted screenshots and exact command results under `docs/evidence/phase6d/` with
  test IDs, never keys, webhook secrets or real personal data. Calls and real directory
  data remain out of scope; Stage 6E owns the mock composition.

## Remaining owner gates (accounts and live features)

The demo is intentionally not a pilot. The following are still required before enabling
accounts, calls, payments, or production use:

- **Legal/account gate:** owner/counsel approval of legal identity, privacy, terms,
  cookie, call/transcript consent and published legal versions; then enable the real auth
  mode. The current legal pages are drafts/noindex.
- **Firebase auth gate:** the Firebase project `insteadly-2b9ad` exists; its web config and
  Admin service-account file are provisioned on the host (not committed). The live demo
  still runs `INSTEADLY_AUTH_MODE=off`, so `firebase.credentials_configured` is false and
  accounts remain disabled. To enable accounts the owner deploys the Stage 6C artifact,
  validates legal readiness and provider configuration, and applies the inputs in
  “Stage 6C deployment inputs” above. Apple's provider configuration and Firebase billing
  for phone verification remain blocked; the auth-off `/app/` sign-in is safe; do not
  bypass this gate.
- **Calls/providers:** real telephony, STT/TTS, dialogue and translation provider approval
  and credentials; calls enabled only after the legal/provider/call gates.
- **Payments:** Stripe test/live keys, webhook secret, products/prices, tax/consumer/
  refund/chargeback terms; currently `payments.provider=stub` and no live payment.
- **Email/support:** notification policy/live provider/domain and production staff
  credentials; currently off.
- **Retention/operations:** reviewed retention/export policy, production Postgres/secrets,
  backups/restore, monitoring/alerting/on-call, owner-supplied trusted-proxy/rate-limit
  values and distributed rate limits.
- **SEO/content:** Search Console/Bing/GA4/prompt baseline, content/locale review.
- **Pilot:** cohort/invite mechanism, sign-off owners and all carried Stage 3/4 gates.

No gate is closed by this demo deployment. The public site is live; the authenticated app
and live service remain owner-gated.

## Rollback

The previous placeholder and vhost are preserved in
`/var/backups/insteadly-20261219/`. To revert: stop `insteadly`, restore the saved
`/var/www/insteadly.org` and `/etc/nginx/sites-available/insteadly.org`, run `nginx -t`,
and reload nginx. Do not delete the new binary/data until the owner decides. The demo uses
local storage and no live data; the production rollout still needs its own backup/restore
and cutover plan.


## Stage 6E mock customer flows (development/demo only)

`INSTEADLY_DEMO_MODE=mock` selects the production-importable demo composition; `off` is
the shipping default. The mode is refused in production by config and app composition,
requires 6D's `catalogue.mode=payment_test` (with its own test Stripe/webhook/public-URL
guards), refuses real telephony/STT/TTS/dialogue/translator/intake providers, and forces
the non-dialling mock call runner, the real call scheduler, transcript capture with a 24h
demo retention, the demo translator and checked-in in-app-only notifications. The 6E
composition itself adds no email sender, Resend, real dialing, audio recording, real
directory record or purchase; Stage 6F below can select the development Resend sender
while production notifications remain fail-closed behind the Stage 7E approval/7A legal
gates. Calls complete with a `DEMO-...` confirmation reference and `Demo Doctor`.

The documented browser recipe is development-only: Firebase auth with a genuinely
provider-verified phone (the Stage 6C test-phone fallback was removed in Stage 7B PR 1;
real SMS remains billing-blocked), `catalogue.mode=payment_test`, `call_packs.mode=test`
with test keys, a public site origin, loopback/local storage, stub providers and
`demo.mode=mock`. The local browser fixture seeds a provider-verified phone claim instead
of a product test marker. Use a **separate disposable demo data directory/database**:
demo writes are owner-scoped store data and switching the mode off does not purge or
migrate them. Never point demo mode at a database/storage directory that may become
production data. Do not deploy this recipe with `environment=production`.

The first authenticated dashboard visit (with the provider-verified phone gate met) calls
`POST /api/v1/demo/seed` once. The server creates a labelled demo credit grant (not a
purchase), a completed booked demo request with transcript/appointment/in-app
notification and a labelled draft call card. The route is 404 outside demo mode and
requires the account session plus the shared phone predicate. Seeding and the browser
fixtures are loopback-only; evidence is in `docs/evidence/phase6e/`.

Shipping/default behavior is unchanged: `demo.mode=off` keeps `AllowSynthetic=false`, no
call-consent scope, no calls runner and no demo seeder; production still refuses demo
mode.

## Stage 6F Resend transactional email (development; owner deployment pending)

The product sender is `Insteadly <contact@insteadly.org>` and the public contact email is
`contact@insteadly.org` (Resend domain `insteadly.org` is verified for sending and for the
`contact@insteadly.org` inbox). The product sender/public contact are the only addresses
used in docs and check-in files; no secret value is committed.

The Stage 6F host delta changes only these non-secret keys in `/etc/insteadly/insteadly.env`
(keep every existing auth, pricing, catalogue, directory and mock-flow key):

```text
INSTEADLY_ENVIRONMENT=development
INSTEADLY_NOTIFICATIONS_ENABLED=true
INSTEADLY_NOTIFICATIONS_POLICY_FILE=/etc/insteadly/notifications-policy.provisional.json
INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend
INSTEADLY_NOTIFICATIONS_EMAIL_FROM=Insteadly <contact@insteadly.org>
```

Leave `INSTEADLY_CREDIT_EXPIRY_INTERVAL` unset/0 (the credit-expiry sweep is not enabled by
this pass) and keep `INSTEADLY_PUBLIC_SITE_ORIGIN=https://insteadly.org`. Do not switch
`INSTEADLY_ENVIRONMENT` to production. `/etc/insteadly/insteadly.env` stays
`root:insteadly 0640`; it contains no secrets.

`/etc/insteadly/notifications-policy.provisional.json` is installed from
`deploy/phase6f/notifications-policy.provisional.json`. Its version
`PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed` is explicit: it is a development
fixture, not an owner/counsel-reviewed policy and not a production notification policy.
It defaults in-app on and email off; email requires the account's explicit preference.

`/etc/insteadly/secrets.env` remains `root:root 0600` and is read by systemd only. The
service must load both the base env and the secrets drop-in; verify paths only with
`systemctl show insteadly -p EnvironmentFiles` (never `-p Environment`, which can print
values). The two notification secrets are:

- `INSTEADLY_RESEND_API_KEY` — already staged; verify presence only.
- `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` — generate once on the host if absent, without
  printing it; otherwise reuse the existing value so old suppression hashes stay valid.

Presence-only check (do not echo values; the staged key may be deliberately commented
out while a pre-6F binary is running):

```bash
ssh root@insteadly.org 'f=/etc/insteadly/secrets.env
if grep -Eq "^INSTEADLY_RESEND_API_KEY=.+" "$f"; then echo "resend key: active";
elif grep -Eq "^#[[:space:]]*INSTEADLY_RESEND_API_KEY=.+" "$f"; then echo "resend key: staged-commented";
else echo "resend key: absent"; fi'
```

The Phase 6 live demo uses its own local store at `/var/lib/insteadly/phase6-demo` (set
through `INSTEADLY_STORAGE_LOCAL_DIR` by the 6C/demo recipe). Treat it as a **separate
disposable demo store**; leave `/var/lib/insteadly/data` untouched. Never point demo data
at a directory or database that may become production data.

Before installing the 6F binary, uncomment `INSTEADLY_RESEND_API_KEY` in
`/etc/insteadly/secrets.env`; earlier 6B–6E binaries do not know that name and the strict
env loader rejects it. Back up the binary and the base env (never copy `secrets.env` to a
second location), install the webembed artifact, restart and check `/healthz` and the
read-only `insteadly-preflight` report. Rollback must restore **both** the backed-up binary
and the backed-up base env: the old binary rejects the new `resend` enum while the new env
is in place, and never restore an old secrets copy. Before starting an older (pre-6F)
binary, re-comment the `INSTEADLY_RESEND_API_KEY` line while preserving its value; the
old strict env loader rejects the unknown variable. The generated hash key may stay. After
rollback, confirm `/healthz` and record the reason/config state.

The live host remains `environment=development`. `resend` is a development sender only:
production notifications/email remain fail-closed without the approved policy, approval
record, final 7A legal gate and Resend API/webhook/hash secrets; the signed
bounce/complaint route is implemented but no live webhook secret or production sender is
configured here, and no production-readiness claim is made. Live send checks use only the
owner-approved verified address (handled by the owner); normal tests and the browser
fixtures use loopback/fake senders only.
