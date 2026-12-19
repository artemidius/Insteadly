# Postgres session restart drill (local/test only)

This drill proves the Stage 7B durable-session requirement against a real Postgres store.
It is **local test evidence**, not a production restart drill and not a production
readiness claim. A production drill stays blocked until the owner supplies the production
DSN, a backup and host access.

## Automated proof

The two tagged tests start ephemeral `postgres:16-alpine` containers through testcontainers
(Docker required) and use synthetic credentials/fixtures only:

```sh
/Library/Developer/CommandLineTools/usr/bin/make test-postgres
# or, when the macOS make shim is healthy:
make test-postgres
```

Focused runs:

```sh
CGO_ENABLED=0 go test -tags postgres -count=1 \
  -run '^TestFirebaseSessionSurvivesStoreReopen$' -v ./internal/adapters/storage/postgres

CGO_ENABLED=0 go test -tags postgres -count=1 \
  -run '^TestPostgresSessionSurvivesHandlerRestart$' -v ./internal/httpapi
```

- `TestFirebaseSessionSurvivesStoreReopen` exchanges a verified fixture token through the
  Firebase service, closes the store, reopens against the same DSN, authenticates the same
  raw session, logs out, reopens again and confirms the session is revoked.
- `TestPostgresSessionSurvivesHandlerRestart` does the production-config HTTP exchange,
  tears down the handler and store, rebuilds them against the same DSN, verifies
  `/api/v1/auth/me` returns the same user with the original cookie, and proves logout and
  the cleared `Secure HttpOnly SameSite=Lax` cookie persist across another reopen.

## Manual local process restart recipe

This starts a real test HTTP process against a local Postgres container, signs in, kills
the process, starts a new process against the same database and checks the same cookie.
It uses the test-only local drill server (`TestPostgresSessionDrillServer`, build tag
`postgres`, skipped unless `INSTEADLY_POSTGRES_DRILL=1`), the test-only token resolver and
the fixture legal source. No production credential, real SMS or production data is used.

```sh
# Terminal A: synthetic local Postgres. Use a disposable container only.
docker run --rm --name insteadly-session-drill \
  -e POSTGRES_DB=insteadly -e POSTGRES_USER=insteadly -e POSTGRES_PASSWORD=insteadly \
  -p 127.0.0.1:55432:5432 -d postgres:16-alpine
until docker exec insteadly-session-drill pg_isready -U insteadly -d insteadly >/dev/null; do sleep 1; done
```

```sh
# Terminal B: local drill server (it blocks; the process is restarted below).
INSTEADLY_POSTGRES_DRILL=1 \
INSTEADLY_POSTGRES_DSN='postgres://insteadly:insteadly@127.0.0.1:55432/insteadly?sslmode=disable' \
INSTEADLY_DRILL_ADDR=127.0.0.1:18095 \
CGO_ENABLED=0 go test -tags postgres -count=1 \
  -run '^TestPostgresSessionDrillServer$' -timeout 0 -v ./internal/httpapi
```

Wait for `local session drill listening on http://127.0.0.1:18095`, then in another
terminal sign in through the real exchange route. The token format, fixture legal versions
and identity provider are test-only:

```sh
curl -sS -c /tmp/insteadly-drill.cookies \
  -H 'Content-Type: application/json' \
  --data '{"id_token":"local-drill:alice","accepted_legal":[{"document_id":"privacy","version":"fixture-privacy-1"},{"document_id":"terms","version":"fixture-terms-1"}]}' \
  http://127.0.0.1:18095/api/v1/auth/firebase/exchange

curl -sS -b /tmp/insteadly-drill.cookies http://127.0.0.1:18095/api/v1/auth/me
```

Expected: exchange `200` with `created:true`; `/api/v1/auth/me` returns the same user.
Now **stop terminal B (Ctrl-C)** and start the exact same drill-server command again. Then
check the same cookie against the new process:

```sh
curl -sS -b /tmp/insteadly-drill.cookies http://127.0.0.1:18095/api/v1/auth/me
```

Expected: the same user ID/email. This is the Postgres session surviving a process restart.
Then revoke it and restart once more:

```sh
curl -sS -b /tmp/insteadly-drill.cookies -c /tmp/insteadly-drill.cookies \
  -X POST -o /dev/null -w '%{http_code}\n' \
  http://127.0.0.1:18095/api/v1/auth/logout
# expect 204; restart the drill server, then:
curl -sS -o /dev/null -w '%{http_code}\n' \
  -b /tmp/insteadly-drill.cookies http://127.0.0.1:18095/api/v1/auth/me
# expect 401
```

The local drill uses a loopback `http://` origin, so its cookie is intentionally not
`Secure`; production requires the HTTPS origin and the production HTTPS cookie test covers
that. The exchange token is one-time: a second exchange with the same
`local-drill:alice` token returns `409 identity_token_reused`. Use another
`local-drill:<new-id>` token for another account. Clean up with
`docker rm -f insteadly-session-drill`.

## Production drill (blocked)

Do not run or claim this yet. After the owner supplies the production DSN (and authorizes
the drill), sign in with a real production account on the production HTTPS origin, restart
the production service through the normal supervisor, and verify `/api/v1/auth/me` still
returns the same user; then log out and confirm `/api/v1/auth/me` is `401`. Record the
exact commands and redacted results in `docs/evidence/phase7b/`. A production restart drill
is blocked until those owner inputs exist and is not replaced by the local evidence above.
