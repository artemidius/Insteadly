# Stage 6F — Resend transactional email and final Phase 6 launch evidence

**Status:** implemented (code/config/tests/docs) · 2026-12-19; [PR #46](https://github.com/artemidius/Insteadly/pull/46) open; owner deployment and live verification pending
**Branch:** `phase6/email-launch`
**Base:** current `main` after 6B–6E are merged and deployed
**Parent plan:** [mvp-phase6.md](mvp-phase6.md) §0, §5.6, §5.7
**Live URL:** <https://insteadly.org>

This stage does two things:

1. Finish the real transactional-email path: a config-selectable Resend sender, the
   staged API key, safe retry/error classification, and a development-only notification
   worker with an explicitly provisional policy. The personal notifications page must
   offer working in-app and email preferences.
2. Deploy the combined 6B–6F build to the live domain, verify the customer journey in a
   real browser on desktop and mobile, save screenshots and an evidence record, and
   hand over the remaining blockers.

The live host stays `INSTEADLY_ENVIRONMENT=development`. This is **not** a production
launch: the existing production refusals for notifications/support/retention remain, and
no production-readiness claim may be made. The only real side effect is email to
owner-approved addresses. Auth, payments, mock directory/call content, real telephony,
legal documents and production storage/ops are owned by 6B–6E or the next pass; do not
re-implement or extend them here.

## 1. Verified starting point

- Resend domain `insteadly.org` is verified with sending and receiving enabled. A direct
  test from `Insteadly <contact@insteadly.org>` to the contact inbox succeeded, and the
  `contact@insteadly.org` inbox exists.
- The real key is already on the host as `INSTEADLY_RESEND_API_KEY` in
  `/etc/insteadly/secrets.env`. It must never be printed, committed, logged or returned
  to a browser.
- The Go server currently accepts only
  `notifications.email_provider=off|log`. `resend` is not in the enum, no Resend adapter
  exists, and `buildEmailSender` rejects it. The notification worker refuses
  `environment=production`. The host runs the base env plus a systemd secrets drop-in.
- The durable machinery already exists and is reused: outbox rows, stable idempotency
  key, claim lease, at-most-five attempts with exponential backoff, preference and
  suppression checks, `EmailAvailable()`, the settings API and
  `/app/notifications`. The adapter must feed this machinery; do not build a second
  sender, retry loop or preference store.
- Email currently requires `INSTEADLY_NOTIFICATIONS_EMAIL_FROM`,
  `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` and a configured public origin. The hash key
  may not yet exist on the host; it is a secret and must be generated there, not in the
  repository.
- The live host is still on the demo/local-storage topology. 6B–6E may have updated the
  base env; 6F must preserve those values and change only the keys listed in §4.3.

## 2. Resend adapter

Add `internal/adapters/email/resend` (package `resend`) implementing the existing
`ports.EmailSender`; no new Go dependency is needed.

Constructor input: `APIKey`, `From`, optional test-only `BaseURL` and `HTTPClient`
(default `https://api.resend.com`, standard client). The production composition always
uses the default base URL; nothing in the env selects another endpoint.

`Send(ctx, ports.EmailMessage)`:

- `POST {baseURL}/emails` with `Authorization: Bearer <key>`, `Content-Type:
  application/json`, a bounded body, and only the fixed server template:
  `from` = configured sender (bare address or display-name form such as
  `Insteadly <contact@insteadly.org>`, passed verbatim), `to` =
  `[message.Recipient]`, `subject`, `text`; include `html` only when the message
  supplies it.
- Forward `message.IdempotencyKey` in Resend's `Idempotency-Key` header. The outbox item
  ID is stable across claims, so a crash after provider acceptance retries the same
  logical email. See Resend's idempotency documentation:
  <https://resend.com/docs/dashboard/emails/idempotency-keys>.
- Do not follow redirects (`CheckRedirect` returns `http.ErrUseLastResponse`) so a
  redirect cannot carry the bearer key to another host.
- Read a bounded response body and return the Resend `id` on success. A success response
  without an ID is a retryable `invalid_response`, not a fabricated message ID.
- Never put the key, recipient, subject, body or provider response body in an error or
  log line. Errors use only the existing `ports.EmailDeliveryError{Class, Permanent}`
  contract; the notification worker already turns it into the safe outbox state.

Classification (the worker owns scheduling; the adapter never sleeps or retries
internally):

| Provider outcome | Class | Permanent? |
|---|---|---|
| 2xx with an `id` | success | — |
| 400 / 422 | `invalid_request` | yes |
| 401 / 403 | `auth_failed` | yes |
| other 4xx (including 3xx not followed) | `provider_rejected` | yes |
| 408 | `timeout` | no |
| 429 | `rate_limited` | no |
| 5xx, transport/network failure | `provider_unavailable` / `network` | no |
| malformed JSON or missing ID | `invalid_response` | no |

`context` cancellation/timeout is classified as retryable. The worker's five-attempt
backoff remains the only retry policy. A later 401/403 is terminal for the queued row;
after rotating the key the operator must not assume failed rows will retry. No live
bounce/complaint webhook is added in this stage (existing `ApplyEmailFeedback` remains
an internal seam only) — see the handoff blockers.

## 3. Configuration, key handling and composition

- Add a secret field on `Notifications` (for example `ResendAPIKey`), read from exactly
  `INSTEADLY_RESEND_API_KEY`. Register it in the strict env registry with `secret: true`
  so it is subject to the same unknown-variable and redaction rules as the other
  credentials.
- Add `"resend"` to `notificationEmailProviders`. Keep `"fake"` unselectable. Keep the
  existing validation that email requires notifications enabled, a valid sender,
  hash key and public origin.
- When the provider is `resend`, require a non-empty key (trim whitespace; reject
  embedded whitespace/control characters). Fail configuration loading with a
  key-free error such as
  `config: notifications.resend_api_key: required when notifications.email_provider=resend`.
  Never include the value in the error.
- Leave the production refusal in both `config.Validate` and `app.New` untouched. Add a
  regression test that production + notifications enabled + resend is still refused.
- Add `case "resend"` to `buildEmailSender`, passing the key, `EmailFrom` and logger to
  the adapter. Keep `off`/`log` behavior and the test-only fake unchanged.
- Extend `Config.Summary` and/or the read-only preflight with presence-only reporting,
  for example `notifications.email_provider` and `notifications.email_key_configured`;
  never the value. Update the `EmailAvailable`/builder comments that still say only a
  no-network sender exists.
- Update the examples/counts in `internal/app`, config and adapter tests so an
  unsupported provider still fails clearly.

## 4. Development worker and provisional policy

### 4.1 Provisional policy artifact

Add `deploy/phase6f/notifications-policy.provisional.json` (the only policy file
committed in the repository, and explicitly not owner/counsel reviewed):

```json
{
  "version": "PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed",
  "defaults": {
    "call_outcomes": { "email": false, "in_app": true },
    "credit_expiry": { "email": false, "in_app": true }
  }
}
```

In-app notifications default on; email defaults off and requires the account's explicit
preference. No reminder lead is invented. The version string and filename must make its
provisional status obvious wherever it is displayed or logged. Update the policy-loader
comments and `docs/notifications.md` that currently say no policy file is committed to
say no **reviewed/production** policy is committed; this file is a development fixture
for this pass and must not be presented as reviewed.

### 4.2 Host base env delta

Set only these non-secret keys in `/etc/insteadly/insteadly.env` (preserve every auth,
pricing, catalogue, directory and mock-flow key already there):

```text
INSTEADLY_ENVIRONMENT=development
INSTEADLY_NOTIFICATIONS_ENABLED=true
INSTEADLY_NOTIFICATIONS_POLICY_FILE=/etc/insteadly/notifications-policy.provisional.json
INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend
INSTEADLY_NOTIFICATIONS_EMAIL_FROM=Insteadly <contact@insteadly.org>
```

Leave `INSTEADLY_CREDIT_EXPIRY_INTERVAL` unset/0: the credit-expiry sweep is not enabled
by this pass. The public origin must remain `https://insteadly.org` for the generic
login links. Do not change `INSTEADLY_ENVIRONMENT` to production.

### 4.3 Secret handling

`/etc/insteadly/secrets.env` remains root-owned and unreadable by others. `resend` needs
two secrets:

- `INSTEADLY_RESEND_API_KEY` — already staged; verify presence only.
- `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY` — generate once on the host if absent,
  without printing it. Otherwise reuse the existing value so old suppression hashes stay
  valid.

The systemd service must load both the base env and the secrets drop-in. Verify paths
only; never run a command that prints the environment values.

**Deployment note (2026-12-19):** the earlier 6B–6E binaries do not know the
`INSTEADLY_RESEND_API_KEY` variable and the strict env loader rejects unknown variables, so
that line is temporarily commented out in `/etc/insteadly/secrets.env` (the value is
preserved in the comment). The §7.3 secret step below uncomments it for the 6F install,
before the §7.4 restart. The Resend inbox `contact@insteadly.org` exists for the product
contact email and the product sender. The host base env is kept `root:insteadly 0640` (not
0644);
only the service reads it via systemd. The Phase 6 live demo also uses a separate local
demo store at `/var/lib/insteadly/phase6-demo` (6C sets
`INSTEADLY_STORAGE_LOCAL_DIR`); `/var/lib/insteadly/data` is left untouched. Document this
separate-demo-store rule in the runbook and evidence.

## 5. Personal notifications page

The existing page and API are reused. Once the worker is enabled with the Resend sender,
`GET /api/v1/account/notification-preferences` must report `email_available=true`, the
page must not show “Email delivery is not enabled”, and saving the in-app/email toggles
must persist after a reload. The in-app list, mark-read and open links must keep working
under the 6C shell. Update only tests/copy needed by the new available state; if 6C
already changed the page, preserve its design and routes. Email delivery still requires
an active, verified account email and an opted-in preference; do not weaken those
existing checks.

## 6. Tests

Go:

- Resend adapter table tests with `httptest`: success request (URL, bearer header, from,
  recipient, subject, text, idempotency key, bounded body), parsed message ID, no
  redirect following, 400/401/403/422, 408/429/5xx, malformed/missing-ID response,
  network error and context timeout, and assertions that the key, recipient, subject and
  body never appear in returned errors/logs.
- Config tests for the new env name and secret flag: resend accepted only with the key;
  missing key fails safely; fake/unknown providers rejected; production still refused;
  the existing sender/hash/origin requirements still hold.
- Composition tests in `internal/app`: resend builds the sender, off/log unchanged, and
  missing key fails startup. Add a focused service/outbox test using the real adapter
  against a loopback `httptest` server if the existing fake-sender retry tests do not
  cover the new error classes.
- Run `go test -race ./internal/adapters/email/resend ./internal/core/config
  ./internal/core/notifications ./internal/app ./internal/httpapi` first, then `make
  verify`. Run the Postgres-gated suite where Docker is available.

Web/browser:

- Unit-test `NotificationsPage` with `email_available: true` (no unavailable notice,
  toggles enabled and persisted) and keep the false/error/empty/read cases.
- Extend the existing test-only account fixture with its in-memory fake sender (never
  config-selectable) so the Playwright notification check exercises
  `email_available=true`, toggles email on/off, saves, reloads and asserts persistence,
  while the pilot fake-email assertions remain. Browser checks must still have no
  console errors or failed same-origin requests.
- Commands: `cd web && npm ci && npm test && npm run build`, then
  `make web-e2e` (requires the Playwright chromium install). Do not let `make verify` be
  the final build step; its `build-go` target writes the placeholder binary.

## 7. Final deployment and verification

### 7.1 Prerequisites

Confirm 6B–6E are merged to `main`, the worktree is clean, and no stage is still editing
the live host. Use the clean worktree, not `/Users/q/Insteadly`. Merge/squash according
to the roadmap before taking the deploy artifact. Deploy once, after the final 6F tests.

### 7.2 Build the deployable artifact

```bash
cd /Users/q/Insteadly-phase6
git fetch origin && git status --short
make verify
(cd web && npm ci && npm test && npm run build)
make web-e2e
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags webembed -trimpath \
  -ldflags "-X main.version=$(git rev-parse --short HEAD)-phase6f" \
  -o /tmp/insteadly-phase6f-linux-amd64 ./cmd/insteadly
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath \
  -o /tmp/insteadly-preflight-linux-amd64 ./cmd/insteadly-preflight
file /tmp/insteadly-phase6f-linux-amd64
shasum -a 256 /tmp/insteadly-phase6f-linux-amd64
```

The web bundle must be built before the `-tags webembed` build so the artifact contains
the 6B–6E SPA. Record the commit, version string and SHA-256 in the evidence file; do
not commit the binaries.

### 7.3 Back up and update the host

Back up (never copy `secrets.env` into a second location):

```bash
ssh root@insteadly.org 'bash -s' <<'EOF'
set -euo pipefail
b=/var/backups/insteadly-$(date -u +%Y%m%dT%H%M%SZ)-phase6f
mkdir -p "$b"
cp -a /opt/insteadly/bin/insteadly "$b/insteadly"
cp -a /etc/insteadly/insteadly.env "$b/insteadly.env"
[ -f /etc/insteadly/notifications-policy.provisional.json ] && \
  cp -a /etc/insteadly/notifications-policy.provisional.json "$b/"
systemctl cat insteadly > "$b/insteadly.service.txt"
printf '%s\n' "$b"
EOF
```

Upload the policy and artifacts, then apply the non-secret env delta without rewriting
unrelated keys:

```bash
scp deploy/phase6f/notifications-policy.provisional.json \
  root@insteadly.org:/tmp/notifications-policy.provisional.json
scp /tmp/insteadly-phase6f-linux-amd64 \
  root@insteadly.org:/tmp/insteadly-phase6f-linux-amd64
scp /tmp/insteadly-preflight-linux-amd64 \
  root@insteadly.org:/tmp/insteadly-preflight-linux-amd64

ssh root@insteadly.org 'bash -s' <<'EOF'
set -euo pipefail
envfile=/etc/insteadly/insteadly.env
tmp=$(mktemp)
cp "$envfile" "$tmp"
set_kv() {
  key=$1; value=$2
  if grep -q "^$key=" "$tmp"; then
    sed -i "s|^$key=.*|$key=$value|" "$tmp"
  else
    printf '%s=%s\n' "$key" "$value" >> "$tmp"
  fi
}
set_kv INSTEADLY_ENVIRONMENT development
set_kv INSTEADLY_NOTIFICATIONS_ENABLED true
set_kv INSTEADLY_NOTIFICATIONS_POLICY_FILE /etc/insteadly/notifications-policy.provisional.json
set_kv INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER resend
set_kv INSTEADLY_NOTIFICATIONS_EMAIL_FROM "Insteadly <contact@insteadly.org>"
install -o root -g insteadly -m 0640 "$tmp" "$envfile"
rm -f "$tmp"
install -o root -g insteadly -m 0640 /tmp/notifications-policy.provisional.json \
  /etc/insteadly/notifications-policy.provisional.json
EOF
```

The pre-6F binary requires `INSTEADLY_RESEND_API_KEY` to stay commented out. Activate the
staged key now, after the old binary is backed up and before the §7.4 install/restart,
then verify presence and generate the hash key only if absent, printing only
presence/status:

```bash
ssh root@insteadly.org 'bash -s' <<'EOF'
set -euo pipefail
f=/etc/insteadly/secrets.env
# Uncomment the staged value (no restart happens until §7.4, after the 6F install).
sed -i -E 's/^#[[:space:]]*(INSTEADLY_RESEND_API_KEY=)/\1/' "$f"
grep -Eq '^INSTEADLY_RESEND_API_KEY=.+' "$f"
if ! grep -Eq '^INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=.+' "$f"; then
  umask 077
  printf 'INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=%s\n' "$(openssl rand -hex 32)" >> "$f"
fi
chown root:root "$f"
chmod 0600 "$f"
stat -c '%a %U:%G %n' "$f"
EOF
ssh root@insteadly.org "systemctl show insteadly -p EnvironmentFiles"
```

`systemctl show` must show the base env and the secrets drop-in. Do not use
`systemctl show -p Environment`; it can expose values. Before restart, the env diff may
be reviewed against the backup (the base env has no secrets):

```bash
# use the backup directory printed by the backup command above
ssh root@insteadly.org 'diff -u <printed-backup-dir>/insteadly.env /etc/insteadly/insteadly.env'
```

### 7.4 Install, restart and check services

```bash
ssh root@insteadly.org 'bash -s' <<'EOF'
set -euo pipefail
systemctl stop insteadly
install -o root -g root -m 0755 /tmp/insteadly-phase6f-linux-amd64 /opt/insteadly/bin/insteadly
install -o root -g root -m 0755 /tmp/insteadly-preflight-linux-amd64 /opt/insteadly/bin/insteadly-preflight
systemctl start insteadly
systemctl is-active insteadly
curl -fsS http://127.0.0.1:8080/healthz
EOF
```

Run the read-only preflight with the same env files (its safety contract is in
`cmd/insteadly-preflight`):

```bash
ssh root@insteadly.org 'systemd-run --quiet --wait --pipe --collect \
  --service-type=oneshot --uid=insteadly --gid=insteadly \
  --property=EnvironmentFile=/etc/insteadly/insteadly.env \
  --property=EnvironmentFile=/etc/insteadly/secrets.env \
  /opt/insteadly/bin/insteadly-preflight'
```

Expected, with no secret values in the output:
`notifications.enabled=true`, `notifications.policy_file_configured=true`,
`notifications.policy_version=PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed`,
`notifications.email_provider=resend`, and a successful storage/migration check. A
startup that fails with the missing-key config error is a blocker, not a reason to
weaken validation. Check `journalctl -u insteadly` only for safe startup/error lines; do
not paste recipients, tokens or message bodies.

### 7.5 Live checks and customer journey

First check the public/live surface with curl: `/healthz` 200 and the expected version,
`/en/`, `/en/pricing`, `/app/` (noindex), robots/sitemap and the TLS host:

```bash
curl -fsS https://insteadly.org/healthz
curl -fsS -o /dev/null -w '%{http_code} %{redirect_url}\n' https://insteadly.org/
curl -fsS -o /dev/null -w '%{http_code}\n' https://insteadly.org/en/
curl -fsS -o /dev/null -w '%{http_code}\n' https://insteadly.org/en/pricing
curl -fsSI https://insteadly.org/app/ | grep -i '^x-robots-tag:'
curl -fsS https://insteadly.org/robots.txt
curl -fsS https://insteadly.org/sitemap.xml
```

Then use an isolated browser session (not the everyday Chrome profile) on
<https://insteadly.org>:

1. Public home/pricing → sign in or create a synthetic test account (use 6C's real
   Firebase path) → accept the provisional legal documents → land on the new
   `/app/` dashboard, not the legacy order page.
2. Search the 6E mock directory, create a call card and a request, complete the mock
   call flow, and view the request/outcome/appointment/transcript screens. Do not make a
   real call.
3. Open `/app/notifications`. Confirm the email option is available and the page lists
   the in-app notification. Enable the email preference for the category, save, reload
   and confirm it persisted; toggle it off/on and verify the API's `email_available`
   remains true.
4. Use an **owner-approved** account address that is verified. Trigger one more
   completed mock call outcome with email enabled, wait for the worker tick, and confirm
   exactly one email arrives from `contact@insteadly.org` with the generic subject
   and no health/practice/card/transcript content. Confirm the matching in-app row and
   mark it read. Do not send to any other address. If the mock flow cannot produce a
   new completed outcome, record that as a blocker; do not substitute a fake provider
   for the live check.
5. Complete the 6D test-mode purchase journey (test card only) and verify credits,
   expiry, purchase history and receipt link. Verify the final public-suite evidence
   still shows no raw/unavailable core screens.
6. At mobile width (390×844), repeat the key public and app screens and confirm no
   horizontal overflow, no console errors and no failed same-origin/network requests.
   Record the exact commands and observed results, not just “verified”.

The live check must not claim real calls, real money, real legal approval or production
readiness. Any skipped step needs its reason in the evidence.

### 7.6 Evidence, docs and handoff

Save under `docs/evidence/phase6f/`:

- `deployment.md`: commit/version, artifact SHA-256, host config keys (no values for
  secrets), preflight output, service/health check results, exact live check commands and
  observations, and the test commands/results.
- Redacted desktop and mobile screenshots of the main public and app screens (at least
  home, pricing, dashboard, notifications/preferences, and the request/credits journey).
  Use synthetic/mock data; do not publish real patient data, session cookies or the
  owner's full address.
- The Resend live-send evidence: timestamp, sender, approved recipient class (not the
  raw address), generic subject and delivery/message ID. Error-classification evidence
  comes from the adapter tests; do not intentionally break the production key.

Update `README.md` (env table/status), `PROGRESS.md`, the plan status row in
`docs/plans/README.md`, `docs/notifications.md`, `docs/runbooks/demo-deployment.md`,
`docs/runbooks/secrets.md`, and the runbook index where needed. The deployment record
must clearly say the live host is still `development`, the policy is provisional and
unreviewed, and 6F is customer-facing completion under §0, not the final production
launch.

### 7.7 Rollback

Stop the service, restore the backed-up binary **and the backed-up base env** (the old
binary rejects the new `resend` enum if the new env is left in place), then start it and
check `/healthz`. The policy file may remain. Never restore an old secrets copy. Before
starting an older (pre-6F) binary, re-comment the `INSTEADLY_RESEND_API_KEY` line while
preserving its value: the old strict env loader rejects the unknown variable. The
generated hash key can stay. Log the rollback reason and current config state in the
deployment record.

## 8. Likely files

- `internal/adapters/email/resend/{resend.go,resend_test.go}` (new)
- `internal/core/config/{config.go,env.go}` and config tests; `internal/app/{providers.go,app.go}`
  and composition tests; `internal/core/notifications` tests/comments as needed;
  `cmd/insteadly-preflight/main.go` presence-only reporting and tests
- `deploy/phase6f/notifications-policy.provisional.json` (new, provisional)
- `web/src/notifications/NotificationsPage.test.tsx`; the existing Playwright
  notification spec and test-only account fixture; i18n only if copy changes
- `docs/plans/6f-email-launch.md` (this plan), `docs/plans/README.md`,
  `docs/evidence/phase6f/*`, `README.md`, `PROGRESS.md`, `docs/notifications.md`,
  `docs/runbooks/{demo-deployment,secrets}.md`
- No auth, payments, directory/call-card, live telephony, retention/support or
  production-storage feature code.

## 9. Risks and mitigations

- **Real email to the wrong person.** Only the owner-approved verified test address is
  used; email defaults off; worker re-checks verification/preference/suppression. Never
  use real patient data.
- **Key leak.** Secret env registration, no value in config errors/summary/preflight,
  no recipient/body in adapter errors, redirects disabled, no command that prints the
  env file. The key already on the host is never copied to the repo or docs.
- **Retries duplicate an accepted email.** Stable outbox ID is forwarded as Resend's
  idempotency key; no second internal retry loop; only the worker's bounded backoff.
  Permanent 401/403/4xx means a rotated key does not automatically revive failed rows.
- **Accidentally shipping production readiness.** Keep the production refusal and its
  tests, keep the live environment development, label the policy provisional and state
  the limits in every final document.
- **Stale/placeholder artifact.** Build the web bundle before the webembed cross-build;
  never make `make verify` the last step; compare the live `/healthz` version and
  artifact hash.
- **Host config drift or rollback failure.** Change only the listed keys, back up the
  base env and binary, and restore both on rollback. 6B–6E own their keys; do not
  overwrite them.
- **Mock flow cannot produce a live email.** Treat it as an explicit blocker and report
  it; do not claim email delivery was verified through a fake sender.

## 10. Exit criteria and next-pass blockers

Exit only when:

- The Resend provider is config-selectable, requires `INSTEADLY_RESEND_API_KEY`, maps
  provider failures safely, and has passing adapter/config/composition tests.
- The development worker is enabled with the provisional policy and the live host
  shows `email_available=true`; in-app and email preferences work in a browser and an
  owner-approved live email is received through the worker with the generic template.
- The Linux webembed artifact is deployed, `/healthz` matches it, the live customer
  journey is browser-verified on desktop/mobile, screenshots and an evidence record
  exist, and README/PROGRESS/runbook/plan records agree on the actual state.
- The following blockers are recorded for the next pass, not silently closed: host
  environment still development; provisional unreviewed notification policy/consent;
  no live bounce/complaint webhook or production email operations; placeholder legal
  identity/documents; mock directory/calls/transcripts/appointments; Stripe test mode
  only with no live tax/consumer terms; local storage rather than production
  Postgres/backups; monitoring/rate limits/retention/support staff gates; and any auth
  provider/phone blocker still open from 6C.
