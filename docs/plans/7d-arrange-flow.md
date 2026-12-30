# Stage 7D PR 2 — Enable the arrange flow

**Status:** ready to implement · 2026-12-30
**Base:** `main` `7483e5d` (PR #73 directory promotion merged)
**Branch:** `phase7/directory-arrange`
**Source of truth:** [`7d-directory-calls.md`](7d-directory-calls.md), §"PR 2 — Enable the arrange flow"

This PR adds the arrangement flow only. It must not add dialing, a scheduler thread,
telephony, speech or dialogue providers, providers adapters, prices, migrations or a
different directory/call-card/request implementation. PR 1 is done; PR 3 (turn on and
walk) is out of scope.

## Decisions taken here

1. **`arrange-calls` is additive for the launch.** It keeps the existing temporary
   checkout/legal publication surface (the launch document still pins `at-vienna`, the
   three offers and the withdrawal section) and adds the arrangement surfaces. Sites
   that used to mean "any launch authorization" become `checkoutOnly || arrangeCalls`.
   Sites that are checkout-launch-specific stay on `checkoutOnly`. The old scope's
   behavior does not change.
2. **The market overlay is the minimum that makes the directory/call-card flow work.**
   It enables `at-vienna`, marks the directory gate and the call-language gate, and
   supplies the certified call language. It does not flip the other call gates, so the
   public market projection still reports `available:false`; enabling those gates while
   dialing is refused would be a false readiness claim. The SPA's `calls_available`
   flag, not the market's `available` flag, opens the search/cards/requests surfaces.
3. **The existing call-card read routes are part of the flow.** The SPA's
   `CallCardForm`, `CallCardDetailPage` and `CallCardListPage` call `requirements`, `get`
   and `list`. Without the first two the confirm panel never enables. Those read routes
   are mounted with the arrange write routes; none of them dials.
4. **The tabs are a client-side partition of the existing request list.** A completed
   request with no outcome or a `booked` outcome is `done`; a completed request with any
   other outcome is `failed`. This keeps `done` and `failed` disjoint (a literal reading
   of "done = completed" would show the same row in both tabs). `callback_needed`,
   `failed` and `aborted` are all non-successful outcomes.

## 1. Launch authorization

File: `internal/core/launch/authorization.go` (+ `authorization_test.go`).

- Add `ScopeArrangeCalls = "arrange-calls"` next to `ScopeTemporaryCheckoutOnly`; update
  the comment because it is no longer the only scope.
- Add two small predicates on `Authorization`:
  - `CheckoutOnly() bool` — `Scope == ScopeTemporaryCheckoutOnly`
  - `ArrangeCalls() bool` — `Scope == ScopeArrangeCalls`
- Change `Validate` from the single-scope equality to a whitelist of exactly those two
  values. Unknown values (including `full-production`) still fail. The scope remains one
  value; do not introduce a scope array.
- Keep every other authorization requirement unchanged (pinned locales, markets,
  offers, legal pages, temporary copy, withdrawal, deferred controls, production-only).
- Tests: assert an otherwise-valid `arrange-calls` record validates and loads, assert the
  existing unknown-scope rejection still works, and assert the temporary-checkout record
  is unchanged.

## 2. App composition: explicit scope predicates

Files: `internal/app/app.go` (+ `stage7f_test.go`, `stage3a_test.go` if a compile
reference needs updating).

- Rename the `App` field `TemporaryCheckoutOnly` to `CheckoutOnly`; add
  `ArrangeCalls bool`. Update the field's comment: `CheckoutOnly` is the old
  checkout-only scope, `ArrangeCalls` is the new scope, and neither is set without a
  valid production launch authorization.
- In `New`, replace the bare `launchAuthorization != nil` tests with local predicates:
  `checkoutOnly` and `arrangeCalls`, set immediately after `LoadAuthorization` succeeds
  from `auth.CheckoutOnly()` / `auth.ArrangeCalls()`. The only remaining nil test is the
  load guard itself.
- Call-site table (base line numbers; use the site, not the number, after edits):

  | Site in `internal/app/app.go` | New condition |
  |---|---|
  | `publicsite.Options{TemporaryCheckout: ...}` (base ~301) | `checkoutOnly || arrangeCalls` |
  | `applyTemporaryPublication` block (base ~311) | `if checkoutOnly \|\| arrangeCalls` |
  | temporary withdrawal fallback (base ~411) | `(checkoutOnly \|\| arrangeCalls)` guard, then the existing `Withdrawal` checks |
  | live `PreCallNotice` requirement (base ~435) | `(checkoutOnly \|\| arrangeCalls) && packMode == "live"` |
  | `var callConsent ports.CallConsentSource` wiring (base ~454) | see §4: `arrangeCalls` only |
  | `credits.Service{TemporaryCheckout: ...}` (base ~478) | `checkoutOnly \|\| arrangeCalls` |
  | `App{...}` construction (base ~857) | `CheckoutOnly: checkoutOnly`, `ArrangeCalls: arrangeCalls` |

- Keep `validateTemporaryLaunchComposition(cfg)` called for both scopes; see §6.
- Update the stale comments that say the call-consent source is always absent and that
  the temporary flag unmounts every call surface. The arrange scope now mounts a subset.
- Tests: update `stage7f_test.go` to use the renamed field; add arrange variants.

## 3. HTTP surface: predicates and route mounting

Files: `internal/httpapi/server.go`, `internal/httpapi/public.go`,
`internal/httpapi/identity.go` (+ `stage7f_test.go`, new arrange route test).

### Predicates and helpers

- Add `func (a *API) checkoutOnly() bool` and `func (a *API) arrangeCalls() bool`, each
  reading the corresponding `App` field with the existing nil guards.
- Replace every `a.app.TemporaryCheckoutOnly` use:
  - `server.go` credit-checkout phone skip: only `a.checkoutOnly()`. Arrange checkout
    therefore follows the normal verified-phone path; checkout-only keeps skipping phone.
  - `server.go` `callSurface`: block when `a.checkoutOnly() || a.arrangeCalls()`.
  - new `arrangeSurface(handler)`: block only when `a.checkoutOnly()`. It allows both
    arrange and full mode.
  - `public.go` `CheckoutAvailable`: `a.checkoutOnly() || a.arrangeCalls()` for the
    exact `catalogue.TemporaryCheckoutMarketID`, plus the existing resolver check.
  - `identity.go`: `CallsAvailable: !a.checkoutOnly()`;
    `TemporaryCheckoutOnly: a.checkoutOnly()`. The JSON key
    `temporary_checkout_only` is unchanged; in arrange it is false and calls are
    available, so the SPA opens search, call cards and requests.
- Leave `TemporaryCheckoutOnly` out of the arrange predicate: `CallsAvailable` must be
  true in arrange or the new list UI and the flow are unreachable.

### Route set

Use `arrangeSurface` for:

| Method and path | Why it is in arrange |
|---|---|
| `POST /api/v1/directory/search` | mandatory for finding a practice |
| `GET /api/v1/directory/practices/{id}` | mandatory for the practice/card page |
| `GET /api/v1/call-cards/requirements` | existing SPA consent/cap requirement; confirm panel needs it |
| `POST /api/v1/call-cards` | create the arrangement |
| `GET /api/v1/call-cards` | existing card list page |
| `GET /api/v1/call-cards/{id}` | existing detail page after create |
| `PUT /api/v1/call-cards/{id}` | update a draft before confirm |
| `POST /api/v1/call-cards/{id}/confirm` | creates the confirmed request |
| `GET /api/v1/call-requests` | tabbed list |
| `GET /api/v1/call-requests/{id}` | existing detail page, including cancel UI |
| `POST /api/v1/call-requests/{id}/cancel` | existing cancel action |

Keep `callSurface` (blocked in both restricted scopes) for: intake assistant drafts,
call-request events, transcript reads/streams, appointments reads, support call-request
reads and the legacy order place-call route. They stay off in arrange. Checkout-only
remains 404 for all of the above because both wrappers reject when `checkoutOnly()` is
true. Full mode (no authorization) continues to serve everything.

Do not mount transcripts/appointments. Do not change the handlers themselves; the
existing phone/account middleware remains the authorization boundary.

Tests: the arrange route test must prove the list above serves, confirm creates a
`confirmed` call request, and the engine-adjacent routes above still 404. Assert the
client-config operations flags for arrange (`calls_available:true`,
`temporary_checkout_only:false`). Checkout-only's existing 404 test must keep passing
after the field rename.

## 4. Call consent wiring

File: `internal/app/app.go` only. The public site already implements
`ports.CallConsentSource`; do not touch `internal/publicsite/legal.go`.

In `New`, at the declaration currently reading

`var callConsent ports.CallConsentSource`

add `if arrangeCalls { callConsent = publicSite }` before constructing
`callCardService`. This makes `callCardService.Legal` non-nil only for arrange (which
enables requirements and confirmation). The same variable continues into
`callsService.Consent` and the `App.CallConsent` field; that is intentional, but the
startup guard keeps calls/transcript off in this scope. Checkout-only and full
compositions keep the variable nil, preserving fail-closed behavior.

Tests: extend the existing checkout-only composition test's nil-consent assertion; add
an arrange composition assertion that `App.CallConsent`, `App.CallCards.Legal` and
`App.Calls.Consent` are the public site (and that no call runner/agent/transcript was
built).

## 5. `at-vienna` market overlay

Files: new `internal/core/catalogue/arrange.go` (+ new arrange test), and
`internal/app/app.go`.

- Add `WithArrangeMarket(source ports.CatalogueSource) ports.CatalogueSource`, a small
  source decorator. Its `Snapshot` asks the wrapped source for the snapshot, clones the
  packs/markets (never mutates the source or the embedded seed), finds the existing
  `at-vienna` market and fails if it is absent.
- Overlay exactly:
  - `Enabled = true`
  - `Gates.DirectoryVerified = true`
  - `Gates.CallLanguagesVerified = true`
  - `CallLanguages = []string{"de"}`
  - leave every other gate false, and leave packs, prices, tax treatment and version
    untouched. `de` matches the PR 1 promotion default and the temporary launch's
    certified call language; without a market language the call-card validation that
    intersects market/practice languages cannot produce any allowed language. Pin the
    value in this overlay; do not add a config knob or edit the seed.
- In `New`, after `buildCatalogue` succeeds and before `publicsite.New`, wrap only when
  `arrangeCalls`: `catalogueSource = catalogue.WithArrangeMarket(catalogueSource)`.
  Wrapping the configured source (shipping or live) keeps the live Price/tax overlay;
  deriving a fresh source from the embedded seed here would break live checkout. All
  catalogue modes already derive from the seed, so the market facts still come from it.
- Do not edit `internal/adapters/catalogue/embedded/catalogue.json` or any embedded
  fixture. `Gates.All()` must stay false, so the public market's `available` stays false
  in arrange; `checkout_available` remains scoped by the temporary resolver.
- Tests: the overlay enables the listed fields and preserves packs/gates/version and the
  source snapshot; the embedded seed still reports `Enabled:false` when read directly
  before and after wrapping; missing `at-vienna` is an error. Add an app-level test that
  an arrange composition actually uses the wrapped source.

## 6. Refuse dialing in the arrange scope

File: `internal/app/app.go` (+ tests).

The existing `validateTemporaryLaunchComposition` already refuses `calls.enabled`,
`scheduler.enabled`, `call_transcript.enabled`, active telephony providers, active
STT/TTS/dialogue providers, an active intake assistant or translator, and GA4. It is
called whenever a launch authorization loads, so it already covers `arrange-calls`.

- Keep that single guard; do not add a second no-dialing path that can drift. Update its
  comment to say it applies to both temporary scopes. Its stricter checks (transcript,
  intake, translator, GA4) stay; do not relax them for arrange.
- Tests: add an arrange-authorized table test for calls, scheduler, telephony, speech
  and dialogue (keep the existing checkout-only cases), asserting `New` fails before
  starting. The arrange scope must also still produce no call runner/agent/transcript.

## 7. Phone auth in production

Files: `internal/core/config/config.go`, `internal/app/app.go` (+ config tests, app
test if desired).

- Both production allowlists currently accept only `password` and `google` and reject
  `phone`. Change both to accept exactly `password`, `phone`, `google`; keep `apple`
  rejected. Update the error text to name the three allowed methods.
- The list stays explicit: do not auto-add `phone` to `auth.methods`, do not change the
  enum, defaults or client config. The SPA's `PhoneVerification` already renders when
  `config.auth.methods` includes `phone`, so no frontend change is needed.
- Tests: update
  `TestProductionAuthMethodsAdmitOnlyPasswordAndGoogle` to accept `password`, `phone`,
  `google` combinations and keep rejecting `apple`; add an app-level production
  composition check if the allowlist is changed in both places.

## 8. Requests list UI

Files: new `web/src/requests/requestTabs.ts`, `web/src/requests/RequestsPage.tsx`,
`web/src/i18n/index.tsx` (+ tests).

- Data model in `requestTabs.ts`:
  - `RequestTab = 'upcoming' | 'done' | 'failed' | 'canceled'`; fixed order
    `upcoming`, `done`, `failed`, `canceled`.
  - `requestTab(request)`:
    - `cancelled` -> `canceled`;
    - `completed` with an outcome whose `kind` is not `booked` -> `failed`;
    - any other `completed` (no outcome or `booked`) -> `done`;
    - `confirmed`, `needs_credits`, `scheduled`, `calling` -> `upcoming`;
    - unknown statuses -> `upcoming` (do not drop rows).
  - `groupRequests(requests)` returns the four ordered buckets, preserving server order.
- `RequestsPage`: fetch as today (`api.listCallRequests()`), compute the groups with
  `useMemo`, default the active tab to `upcoming`, and render an accessible tablist
  (`role="tablist"`, buttons with `role="tab"` and `aria-selected`) for the four labels.
  Render only the active group's existing request cards and the existing detail
  navigation. Use `requests_empty` when there are no requests and a new
  `requests_tab_empty` when the active group is empty. Do not add a second cancel
  implementation; the cancel action stays in `RequestDetailPage`, which is already
  reused and whose cancel route is mounted above.
- Add English i18n keys for the four tab labels, a tablist label and the empty-group
  message (e.g. `requests_tab_upcoming/done/failed/canceled`,
  `requests_tabs_label`, `requests_tab_empty`).
- Tests: a pure `requestTabs` test for all partitions (including `booked` vs
  `callback_needed`/`failed`/`aborted`), plus a `requestPages` test with one request in
  each tab: default shows only upcoming, and clicking Done/Failed/Canceled shows the
  corresponding row. Keep the existing detail/cancel/SSE tests green.

## 9. Test plan (minimum)

1. **Authorization**: arrange scope accepted/loaded; unknown scopes refused;
   checkout-only still valid.
2. **Catalogue/app composition**: overlay fields, source/seed immutability, seed has no
   enabled market; arrange app has `ArrangeCalls`, `CheckoutOnly=false`, public-site
   consent wired, no call workers/transcript, and the wrapped market.
3. **Startup refusal**: arrange rejects calls, scheduler, telephony, speech and dialogue
   (and the existing stricter cases).
4. **HTTP**: arrange serves search, practice detail, call-card requirements/create/list/
   get/update/confirm, request list/get/cancel; confirm persists a `confirmed` request;
   engine-adjacent routes remain 404; checkout-only's existing all-404 test stays green;
   client config flags are correct.
5. **Phone**: production config accepts explicit password/phone/google, rejects apple;
   no implicit phone addition.
6. **UI**: tab partition tests and tab interactions.

Run at least: `go test ./internal/core/launch/ ./internal/core/catalogue/
./internal/core/config/ ./internal/app/ ./internal/httpapi/` and the affected Vitest
files (`web` test command used by the repo). PR 3's manual walk is not part of this PR.

## 10. Out of scope

No dialing/telephony/scheduler/speech/dialogue/providers, no provider adapters, no
prices, no new migrations, no edits to the embedded shipping seed, no changes to the
PR 1 promotion/import, no appointments/transcripts routes, no transcript SSE, no new
call-request status or server-side tab API, and no unrelated frontend/refactor work.
