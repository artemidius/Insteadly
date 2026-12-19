# Stage 6E2 live verification (loopback only)

Date: 2026-12-19 (Europe/Vienna). No host deployment was performed. No real provider,
telephony, STT/TTS, dialogue, translator, Stripe or email call was made. All values below
are local/fake test values; no secrets, session cookies or real patient data are recorded.

## Production refusal

Command (fake/non-secret values only):

```sh
INSTEADLY_ENVIRONMENT=production \
INSTEADLY_AUTH_MODE=firebase INSTEADLY_AUTH_METHODS=password \
INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly \
INSTEADLY_FIREBASE_API_KEY=public-demo-key \
INSTEADLY_FIREBASE_AUTH_DOMAIN=demo-insteadly.firebaseapp.com \
INSTEADLY_FIREBASE_APP_ID=1:123456:web:demo \
INSTEADLY_PUBLIC_SITE_ORIGIN=https://example.test \
INSTEADLY_DEMO_MODE=mock INSTEADLY_CATALOGUE_MODE=payment_test \
INSTEADLY_HTTP_PUBLIC_URL=https://example.test ./bin/insteadly
```

Observed: exit 1,
`config: demo.mode=mock is refused in production`.
The app-level refusal is also covered by `TestStage6EDemoCompositionRefusesUnsafeConfigs`.

## Documented demo recipe and the real-Firebase blocker

The documented recipe is development-only: `auth.mode=firebase`, 6C's
`INSTEADLY_AUTH_TEST_PHONE_FALLBACK`, `catalogue.mode=payment_test`,
`call_packs.mode=test` with test keys, `demo.mode=mock`, loopback/local storage and stub
providers. The loopback binary was started with that recipe (fake/non-secret values only):

```sh
INSTEADLY_ENVIRONMENT=development INSTEADLY_DEMO_MODE=mock \
INSTEADLY_CATALOGUE_MODE=payment_test INSTEADLY_CALL_PACKS_MODE=test \
INSTEADLY_STRIPE_SECRET_KEY=sk_test_local_demo_only \
INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_local_demo_only \
INSTEADLY_HTTP_PUBLIC_URL=https://example.test \
INSTEADLY_HTTP_ADDR=127.0.0.1:18091 \
INSTEADLY_STORAGE_LOCAL_DIR=<disposable /tmp demo dir> \
INSTEADLY_AUTH_MODE=firebase INSTEADLY_AUTH_METHODS=password,phone \
INSTEADLY_AUTH_TEST_PHONE_FALLBACK=true \
INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly \
INSTEADLY_FIREBASE_API_KEY=public-demo-key \
INSTEADLY_FIREBASE_AUTH_DOMAIN=demo-insteadly.firebaseapp.com \
INSTEADLY_FIREBASE_APP_ID=1:123456:web:demo \
INSTEADLY_PUBLIC_SITE_ORIGIN=http://127.0.0.1:18091 \
INSTEADLY_TELEPHONY_PROVIDER=stub INSTEADLY_STT_PROVIDER=stub \
INSTEADLY_TTS_PROVIDER=stub INSTEADLY_DIALOGUE_PROVIDER=stub \
INSTEADLY_TRANSLATOR_PROVIDER=off INSTEADLY_INTAKE_ASSISTANT_PROVIDER=off \
./bin/insteadly
```

Observed: exit 1,
`identity provider: firebase identity: initialize auth client`.
This is the precise blocked condition: no real Firebase Admin credentials/service
account and no Firebase Auth emulator are available on this machine, so the real binary
cannot verify Firebase ID tokens. No credentials were invented or fetched and no
`auth.mode=off` substitution is used as evidence.

## app.New demo composition end-to-end (loopback test identity fixture)

With real Firebase credentials unavailable, the loopback test identity fixture lives in
`internal/app/demo_test.go`
(`TestStage6EDemoAppNewCompositionEndToEndWithTestIdentity`). It uses the composition
root's existing unexported test identity-provider seam (the same seam used by the
existing Firebase app tests; no environment switch can select it) and runs the real
`app.New` demo composition with `auth.mode=firebase`, `auth.test_phone_fallback=true`, the
6D payment-test catalogue and stub providers. The test then:

1. exchanges a loopback fake identity token for a real app session/account;
2. records 6C's isolated test-phone marker (`PhoneTestVerified=true`,
   `PhoneVerified=false`) and proves the demo composition allows it for mock calls;
3. creates the first-run demo data through `app.DemoSeeder` (the same seeder the
   `POST /api/v1/demo/seed` route invokes) and verifies a completed `booked` request,
   four-segment transcript with ready translations, one appointment and one in-app
   notification, with no purchase;
4. asserts the runner is the non-dialling `*callsdemo.Runner` with the shared positive
   `callsdemo.DemoPacing` (250ms), the same constant used by the browser fixture.

The actual HTTP route `POST /api/v1/demo/seed` is exercised end-to-end by the browser
fixture below (account session + test-phone marker, 404 outside demo, 403 without the
phone gate), and `TestDemoSeedRouteOnlyExistsInDemoMode` pins its registration/middleware
boundary. No real Firebase credential, provider, phone verification or network call is
claimed. SMS/provider verification remains the known 6C billing-blocked owner gate.

## Browser fixture

`INSTEADLY_E2E_DEMO=1` starts a separate loopback fixture (port 18085) that shares the
production-importable demo directory, assistant, mock runner and translator with the
test-only auth provider/local test database. It is not the default synthetic fixture.
Playwright specs: `web/e2e/mock-flows.spec.ts` (journey + idempotent seed/phone gate) and
`web/e2e/mock-flows-evidence.spec.ts` (screenshots under `docs/evidence/phase6e/`).
All requests are loopback-only; the specs assert no console/page errors and no external
request host.

## Screenshots

Desktop 1440×900 and mobile 390×844 captured for: triggered dashboard with seeded data,
search, call card/assistant, provisional consent, request live transcript, and
booked outcome/appointment. See the `*-desktop.png` / `*-mobile.png` files in this
directory.

## Commands and observed results

- Focused Go: `go test ./internal/core/config ./internal/core/auth ./internal/core/calls ./internal/core/transcript ./internal/adapters/calls/... ./internal/adapters/translator/... ./internal/app ./internal/httpapi -count=1` → all PASS.
- `make verify` → gofmt/vet/check-deps PASS, full race-enabled Go suite PASS, `build-go` PASS.
- `cd web && npm run typecheck && npm test` → typecheck PASS, 150 Vitest tests PASS.
- `cd web && npm run build` → PASS.
- `make build` (after verify) → embedded binary PASS.
- `cd web && npx playwright test e2e/mock-flows.spec.ts` → 2 PASS.
- `cd web && npx playwright test e2e/mock-flows-evidence.spec.ts` → 1 PASS (12 screenshots).
- `cd web && npm run test:e2e` → 115 Playwright tests PASS (including existing suites).
- `go test ./internal/app -run TestStage6E -count=1` → PASS, including:
  `TestStage6EDemoSeedCreatesLabelledDataIdempotently` (one grant, one completed seeded
  request/transcript/appointment/in-app notification, one draft card, no purchases;
  repeat seed is idempotent), `TestStage6EDemoSeedIsConcurrentSingleFlight` (two
  concurrent seed calls produce one request/card set and one grant),
  `TestStage6EDemoAppNewCompositionEndToEndWithTestIdentity` (app.New composition with
  Firebase auth + 6C test-phone fallback) and
  `TestStage6ENonDemoCallCompositionNeverAllowsTestMarker`.
