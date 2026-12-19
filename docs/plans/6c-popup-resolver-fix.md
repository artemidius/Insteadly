# Stage 6C follow-up — popup resolver and export policy

**Status:** planned · 2026-12-19
**Base:** `main` `2f024a7` (Stage 6C merged) · branch `phase6/auth-popup-fix`

## Finding 1 — Firebase popup redirect resolver

The live 6C deployment shows the generic sign-in error for **Continue with Google**.
A browser logpoint on `firebaseErrorMessage` records `{"code":"auth/argument-error",
"method":"google"}`. A probe using `getAuth(app)` + `signInWithPopup` with the same
Firebase config opens the Google OAuth popup, so the provider/config is reachable. The
cause is that `initializeFirebase` uses `initializeAuth(firebaseApp, {
persistence: inMemoryPersistence })`, which has no popup/redirect resolver for
`signInWithPopup`.

**Fix:** import `browserPopupRedirectResolver` from `firebase/auth` and pass
`popupRedirectResolver: browserPopupRedirectResolver` in the `initializeAuth` options while
keeping `inMemoryPersistence`. Add a regression test that the auth initialization includes
the resolver and in-memory persistence.

## Finding 2 — owner export needs a policy file without enabling retention

The live Privacy page shows a generic error because `POST /api/v1/account/exports` returns
`503 export_unavailable`: the live config has no retention/export policy file, so
`DataPrivacy` is nil. `app.New` already loads a configured policy file even when
`Retention.Enabled=false`, but there is no committed schema-valid artifact to point at.

**Fix:**

- Add `deploy/phase6c/retention-policy.provisional.json`, a schema-valid, clearly
  provisional artifact whose version is marked `not-owner-reviewed`, with explicit export
  choices (`include_support_audit_summaries=false`, `include_third_party_speech=false`) and
  a conservative placeholder `legal_acceptances.on_account_deletion=retain`.
- Add an app test that `app.New` with `Retention.PolicyFile` set and `Retention.Enabled=false`
  wires `DataPrivacy`, verifies the provisional version and leaves the retention worker off.
- Document `INSTEADLY_RETENTION_POLICY_FILE` in the deployment runbook, that the retention
  worker stays off, and that account deletion's immediate provider/tombstone/session
  revocation remains unchanged while remaining data deletion awaits a later reviewed pass.

## Verification

- `cd web && npm run typecheck && npm test && npm run build`
- Relevant Playwright auth spec: `cd web && npx playwright test e2e/account-auth.spec.ts`
  (after `make build` if the embedded binary needs refreshing).
- Focused Go: `go test ./internal/app ./internal/core/dataprivacy`; `make verify` if time
  permits.

## Out of scope

No auth-flow redesign, no token-persistence change, no Firebase config/credential change,
no retention/deletion worker enablement, no legal/retention review claim and no deployment.
Live Google verification remains an owner deployment check.
