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

No provider key, Stripe secret, Firebase Admin credential, email credential, staff
credential or real user data is on the host for this demo. `INSTEADLY_API_KEY` is unset;
the legacy scheduler is disabled. `firebase.credentials_configured` is false. The
Firebase project ID is recorded for the later auth gate, but accounts are disabled.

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

## Remaining owner gates (accounts and live features)

The demo is intentionally not a pilot. The following are still required before enabling
accounts, calls, payments, or production use:

- **Legal/account gate:** owner/counsel approval of legal identity, privacy, terms,
  cookie, call/transcript consent and published legal versions; then enable the real auth
  mode. The current legal pages are drafts/noindex.
- **Firebase auth gate:** the Firebase project `insteadly-2b9ad` exists (the web SDK
  config snippet is in the preserved primary checkout; it is not committed here), but the
  host has no Firebase Admin credentials and no live staff/auth configuration. To enable
  accounts, provide a Firebase Admin service account (or workload identity), configure
  Firebase Auth providers/authorized domains (including `insteadly.org`), phone/reCAPTCHA
  if used, and set `INSTEADLY_AUTH_MODE=firebase`. Current `firebase.credentials_configured`
  is false. The auth-off `/app/` sign-in is safe; do not bypass this gate.
- **Calls/providers:** real telephony, STT/TTS, dialogue and translation provider approval
  and credentials; calls enabled only after the legal/provider/call gates.
- **Payments:** Stripe test/live keys, webhook secret, products/prices, tax/consumer/
  refund/chargeback terms; currently `payments.provider=stub` and no live payment.
- **Email/support:** notification policy/live provider/domain and production staff
  credentials; currently off.
- **Retention/operations:** reviewed retention/export policy, production Postgres/secrets,
  backups/restore, monitoring/alerting/on-call, trusted-proxy/distributed rate limits.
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
