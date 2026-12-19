# Stage 6C follow-up — Firebase popup redirect resolver

**Status:** planned · 2026-12-19
**Base:** `main` `2f024a7` (Stage 6C merged) · branch `phase6/auth-popup-fix`

## Problem

The live 6C deployment shows the generic sign-in error for **Continue with Google**.
A browser logpoint on `firebaseErrorMessage` records `{"code":"auth/argument-error",
"method":"google"}`. A probe using `getAuth(app)` + `signInWithPopup` with the same
Firebase config opens the Google OAuth popup, so the provider/config is reachable. The
likely cause is that `initializeFirebase` uses `initializeAuth(firebaseApp, {
persistence: inMemoryPersistence })`, which has no popup/redirect resolver for
`signInWithPopup`.

## Fix

- Import `browserPopupRedirectResolver` from `firebase/auth`.
- Pass `popupRedirectResolver: browserPopupRedirectResolver` in the `initializeAuth`
  options while keeping `inMemoryPersistence`.
- Add a regression test that the auth initialization includes the resolver and in-memory
  persistence.

## Verification

- `cd web && npm run typecheck && npm test && npm run build`
- Relevant Playwright auth spec: `cd web && npx playwright test e2e/account-auth.spec.ts`
  (after `make build` if the embedded binary needs refreshing).

## Out of scope

No auth-flow redesign, no token-persistence change, no Firebase config/credential change
and no deployment. Live Google verification remains an owner deployment check.
