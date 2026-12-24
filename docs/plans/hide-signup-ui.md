# Stage A — Hide public sign-up UI

**Status:** planned · 2026-12-24  
**Base:** `origin/main` `f12eb03` · branch `fix/hide-signup-ui`  
**Decision:** UI hide only. Existing users sign in. Do **not** hard-block Firebase/backend register or `/auth/firebase/exchange`. No payments/Stripe/telephony changes.

## Approach

Smallest surface cut so normal navigation never offers account creation:

1. **Public site header** — remove the primary “Get started” → `/app/sign-up` control in `layout.html`; keep **Sign in**.
2. **Marketing CTAs** — retarget every content `href: "/app/sign-up"` to `/app/sign-in` (and soften labels/copy that say “Create your account” / “Get started” where they imply new signup). Prefer sign-in over deleting whole CTA blocks so pages stay coherent.
3. **SPA route** — `/app/sign-up` must not render `FirebaseSignUp`. Redirect signed-out visitors to `/app/sign-in` (preserve safe `return` query via existing router helpers). Signed-in users keep existing redirect into the app.
4. **Sign-in screen** — remove the “Need an account? / Create one” switch that navigates to sign-up.
5. **Leave in place** — `FirebaseSignUp.tsx`, exchange APIs, `signup_completed` analytics plumbing, `allowedAppPaths["/app/sign-up"]` (harmless if unused). Unit tests of the component may stay as regression coverage for a future re-open; they are not a public entry.

Optional polish (only if needed for green tests/copy): i18n closed-signup strings are **not** required if the route only redirects.

## Files (expected)

| Area | Paths |
|---|---|
| Header | `internal/publicsite/templates/layout.html` |
| CTAs | `internal/publicsite/content/en/pages/{home,help,about,safety,pricing,how-it-works}.json` |
| SPA | `web/src/App.tsx` (`SignUpRoute`), `web/src/auth/FirebaseSignIn.tsx` |
| Tests | `internal/publicsite/publicsite_test.go`; `web/e2e/public-content.spec.ts`, `mobile-rtl.spec.ts`, `auth-app-evidence.spec.ts`; `web/e2e/account-auth.spec.ts` cases that `goto('/app/sign-up')` and create accounts |
| Touch lightly if asserted | `web/src/router.tsx` / `router.test.tsx` only if sign-up path helper usage is removed from SignIn |

Do **not** edit Stripe, telephony, Firebase Admin config, or backend auth handlers.

## Risks

- **Direct URL** `/app/sign-up` still reachable until redirect lands — must not show create form.
- **E2E signup flows** (`account-auth`, evidence screenshots) will fail if they expect the create form; retarget those tests to assert redirect/closed entry, or skip creation scenarios with an explicit invite-only note. Prefer assert redirect + keep `FirebaseSignUp` unit tests.
- **CTA copy** left saying “create account” while linking to sign-in confuses users — update labels/block text with CTAs.
- **Docs/design examples** (`docs/design/design-system.md`) still show sign-up hrefs; out of scope unless a test scrapes them.
- Backend register remains callable (accepted for this stage); do not treat UI hide as anti-abuse.

## Test plan

1. `go test ./internal/publicsite/ -count=1` — no header/home href to `/app/sign-up`; sign-in remains.
2. `cd web && npm test` — SignIn has no create-account switch; SignUp unit suite may still pass in isolation; App route behavior covered if present.
3. `cd web && npx playwright test e2e/public-content.spec.ts e2e/mobile-rtl.spec.ts` — header/hero CTAs are sign-in (or absent), not sign-up.
4. Adjust `e2e/account-auth.spec.ts` / `auth-app-evidence.spec.ts`: visiting `/app/sign-up` → sign-in (or closed); no “Create account” primary flow from public nav.
5. Manual smoke: public pages + `/app/sign-in` work; existing account can sign in; `/app/sign-up` does not create accounts.

## Out of scope

API/Firebase disable-registration, invite tokens, feature flags, multi-locale content (en-only tree today), README Stripe notes (Stage B), merge/deploy.
