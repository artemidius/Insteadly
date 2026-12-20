# Production notifications (Stage 7E PR1)

This runbook covers the **code path** for production notifications, preferences,
unsubscribe/one-click and Resend feedback. It does not supply or approve a notification
policy, confirmation catalog, template wording, sender identity, public contact, legal
text or retention period. Production notifications remain **fail-closed** until every
owner/counsel input below is installed and approved.

## Gates (in order; none may be bypassed)

1. **7A production legal gate.** `app.New` still calls the public-site
   `ValidateProductionLegal` first. Missing, provisional, unreviewed, undated or
   placeholder legal content refuses startup. Notification code never replaces or
   weakens this gate.
2. **Notification approval record and final policy.** With
   `INSTEADLY_NOTIFICATIONS_ENABLED=true` in production, startup requires:

   - `INSTEADLY_NOTIFICATIONS_POLICY_FILE`: a **versioned** policy with
     `version`, `templates_version`, `confirmation_catalog_version`,
     `defaults`, `categories`, `templates` and `confirmation_catalog`. Every category
     needs an explicit `classification` (`optional_service` or
     `required_confirmation`), `template_version` and
     `channel_defaults.{email,in_app}`; every template needs a matching `version`,
     `subject` and `text`. Optional template text must include `{{unsubscribe_url}}`;
     required confirmation templates must not. Only `{{app_origin}}` and
     `{{unsubscribe_url}}` placeholders are accepted. No final copy is built into the
     binary.
   - The validated `confirmation_catalog` artifact has `version` (which must match the
     top-level `confirmation_catalog_version`) and `confirmations`, a list of approved
     entries: `trigger`, optional `status`, `kind` and optional `delay` (ISO-8601, from
     the committed occurrence before enqueueing). Fixed triggers are
     `withdrawal_received` (no status, kind `withdrawal_received`) and
     `withdrawal_status` (status `refunded`, `rejected` or `closed_no_refund`, kind
     `withdrawal_status` or the status-specific `withdrawal_refunded`,
     `withdrawal_rejected`, `withdrawal_closed_no_refund`). All approved
     `withdrawal_status` entries must share one delay: the status source has one ordered
     cursor, so mixed per-status delays are rejected rather than silently delaying a
     later shorter-delay status behind an earlier one. Duplicate trigger/status entries,
     unknown triggers/statuses/kinds, unapproved categories/templates and invalid delays
     fail parsing. A status or delay absent from the catalog is never triggered; approved
     status-specific kinds select their own approved template copy.
   - `INSTEADLY_NOTIFICATIONS_APPROVAL_FILE`: strict JSON with
     `policy_version`, `templates_version`, `confirmation_catalog_version`,
     `terms_version`, `privacy_version`, `approved_by` and `approved_at` (RFC3339).
     Every version must exactly match the loaded policy and the **final** legal terms
     and privacy documents. Missing, provisional, demo/unreviewed or mismatched values
     refuse startup.
   - The existing `INSTEADLY_PUBLIC_SITE_ORIGIN`, sender
     `INSTEADLY_NOTIFICATIONS_EMAIL_FROM`, secret
     `INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY`, secret `INSTEADLY_RESEND_API_KEY`, and
     secret `INSTEADLY_RESEND_WEBHOOK_SECRET`. Production requires
     `INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend` (not `off`/`log`). An approval file
     without notifications enabled is refused by config.
3. **Version records.** Approval must name the confirmation catalog actually shipped in
   the policy. Confirmation categories are present only when the approved catalog lists
   them; absent categories stay off. No code default copy, mandatory/optional
   classification or sender is supplied.

The repository intentionally commits no production policy, approval record, final
template, sender/public-contact confirmation or webhook secret. `contact@insteadly.org`
remains the 6F/7A public-contact material; the owner must confirm the production sender
and monitor address before any live send.

## Implemented categories and triggers (Stage 7E PR1)

- Existing optional categories: `call_outcome`, `credit_expiring`, `credit_expired`.
- Confirmation triggers come only from the validated approved
  `confirmation_catalog`: `withdrawal_received` (committed withdrawal request
  creation) and `withdrawal_status` (approved terminal statuses only, with optional
  timing and status-specific kind/copy). Fixed dedupe keys are
  `withdrawal_received:<request_id>` and `withdrawal_status:<request_id>`; events are
  derived by a watermark sweep over committed state, never inside the withdrawal
  transaction. A replay or later status change cannot duplicate the confirmation.
  Enablement is tracked atomically with the source watermark: first enablement and
  re-enablement after a disabled period start at enablement time, so disabled-period
  withdrawals are never backfilled. The initial enablement happens at service start,
  before the first tick. Deploying over an existing notifications store adopts its
  pre-existing source cursor instead of resetting it. A failed start-time sync retains
  the start timestamp and retries on the next loop pass; concurrent first starts of one
  trigger are serialized by a transaction-scoped lock so only one creates the cursor.
- Support-intake and account-deletion confirmations are not added by this PR. Any such
  category requires the later service implementation, approved copy and, for deletion,
  an explicit counsel decision; the safe default remains no post-deletion email.

Required confirmations follow the approved channel defaults and ignore customer
optional-category preferences. Optional categories remain preference-controlled;
saving email-off cancels queued mail for that category. In-app preferences/rows remain
available when email is disabled.

## Unsubscribe, preferences and one-click

- Optional versioned emails render the approved `{{unsubscribe_url}}` and send the
  RFC 8058 headers `List-Unsubscribe` and `List-Unsubscribe-Post:
  List-Unsubscribe=One-Click`.
- The token is an AES-GCM authenticated opaque value built from the email hash secret
  with a separate derived purpose key. It carries no raw user ID, email address,
  subject, body or provider payload in the URL, logs or audit. A tampered or unknown
  token is rejected; a required category has no unsubscribe token.
- `GET /unsubscribe?token=...` is a no-store, no-referrer confirmation page and does
  **not** change state. `POST /unsubscribe` (the page form or a one-click client posting
  the same URL) turns email off for that optional category and cancels queued mail for
  it. Required confirmations return 400 and are unchanged.
- In-account preferences remain at
  `GET/PUT /api/v1/account/notification-preferences`. The response carries each policy
  category's authoritative classification and effective channel state; the PUT accepts
  a generic `categories` list (`kind`, `email`, `in_app`) for optional categories,
  including newly approved optional confirmations, and the legacy four booleans remain
  accepted for compatibility (they map to `call_outcome` and both legacy credit kinds).
  Required confirmations ignore opt-out attempts. The UI reads effective category
  state, so required checkboxes show their approved effective values and cannot be
  changed. Re-enabling an optional category in the account reverses an unsubscribe.
  The email footer/preferences-link copy must come from the approved template.

## Resend feedback webhook

- `POST /webhooks/email/resend` exists only when the Resend provider and
  `INSTEADLY_RESEND_WEBHOOK_SECRET` are configured; otherwise it answers 404.
- The secret must be the Resend/Svix `whsec_...` value. The handler verifies the
  Svix-style signature and timestamp tolerance, maps `email.bounced`/`email.complained`
  `data.email_id` through `ApplyEmailFeedback`, records a keyed suppression and
  suppresses queued rows. Signed feedback that arrives before the outbox row stores the
  provider id/hash is held as a safe pending provider-id record and applied once the
  row is linked (or on the next dispatcher pass); no recipient content is stored.
  Queued rows for the same current recipient are suppressed safely, while a changed
  email does not lose unrelated mail. Pending provider-id records are scanned with
  keyset pagination (all pages per dispatcher pass), so the oldest 100 cannot starve a
  later record; no TTL/retention period is invented while that retention decision is
  open, and unresolved rows contain only provider id/kind/time. Unknown event types are
  acknowledged with no side effect; malformed or unsigned requests change nothing and
  return 4xx.
- Never log recipients, subjects, bodies, provider payloads, signatures or secrets.
  Event payloads are bounded and not retained. Replays are idempotent through the
  suppression/hash and outbox state.

## Configuration presence checks (no values)

```bash
[ -n "${INSTEADLY_NOTIFICATIONS_POLICY_FILE:-}" ] && echo "notification policy path: present" || echo "notification policy path: absent"
[ -n "${INSTEADLY_NOTIFICATIONS_APPROVAL_FILE:-}" ] && echo "notification approval path: present" || echo "notification approval path: absent"
[ -n "${INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY:-}" ] && echo "email hash key: present" || echo "email hash key: absent"
[ -n "${INSTEADLY_RESEND_API_KEY:-}" ] && echo "resend api key: present" || echo "resend api key: absent"
[ -n "${INSTEADLY_RESEND_WEBHOOK_SECRET:-}" ] && echo "resend webhook secret: present" || echo "resend webhook secret: absent"
```

`cmd/insteadly-preflight` reports configured policy/template/catalog/approval versions
and presence flags only; it never prints values. `cmd/insteadly-notify status` reports
PII-free outbox counts; `cancel --user <id> --actor <a> --reason <r>` cancels one user's
queued email and writes the operator audit row.

## Launch, rollback and incident

- Do not enable the host until the 7A gate closes, the final policy/approval and legal
  versions are recorded, sender/domain/SPF/DKIM/DMARC are verified and a live send to an
  owner-controlled address is authorized. This PR performs no live send and no host
  change.
- Kill switch: set `INSTEADLY_NOTIFICATIONS_ENABLED=false` and restart (also keep the
  legacy notify provider off). Use `cmd/insteadly-notify cancel` for a user; a provider
  failure never rolls back the withdrawal, deletion or support state that triggered it.
- Roll back a bad template/policy by restoring the previously approved version and
  matching approval record; a version mismatch refuses startup rather than falling back
  to built-in copy. Rotate the Resend key/webhook secret/hash key under the owner secret
  process; hash-key rotation affects suppression lookups (see
  [secrets.md](secrets.md)).
- Preserve request IDs, safe status/outcome counts and the operator commands used.
  Never copy emails, tokens, provider payloads, trial message bodies or secrets into
  tickets, logs or evidence.

## Still-blocked owner/counsel inputs

The final notification policy and confirmation catalog, optional/required
classification, approved copy/template versions, sender/footer identity and public
contact, legal position on unsubscribe/one-click, final terms/privacy versions, Resend
webhook signing secret and hash key, production store/7A legal gate and live acceptance
remain open. No source in this PR supplies any of them; keep production fail-closed until
they are supplied and version-recorded.
