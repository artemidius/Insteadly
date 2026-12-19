# Insteadly Data Retention Policy (internal)

**Status:** proposed production policy for owner/counsel approval and implementation. Not
a public legal page until reviewed; the public summary is in the
[Privacy Policy](privacy-policy.md). Last updated: 19 December 2026.

**Controller:** Insteadly S.r.l., Via Campania 38A, 80017 Melito di Napoli (NA), Italy.
**Contact:** contact@insteadly.org.

This schedule fixes the retention periods the production system must implement. It should
be encoded in the versioned retention policy file and enforced by the production retention
and account-deletion workers, with legal/accounting holds. The periods below are proposals;
do not treat them as approved until the owner/counsel signs this document. If a final
period differs, update the public privacy policy and the code together.

## 1. Retention schedule

| Data class | Examples | Proposed retention | Clock starts | Notes |
|---|---|---|---|---|
| Account/profile | email, name, auth provider ID, phone number, verification status, language, preferences | Account lifetime + 30 days | Account closure | Legal-acceptance and financial records are separate |
| Authentication/security logs | session/security events, IP/device logs, rate-limit and fraud signals | 12 months | Event | Preserve a longer period only for an active investigation or legal claim |
| Call cards, requests, call metadata, transcripts, translations, structured outcomes and appointments | patient name, practice, reason, schedule preferences, call/outcome data, transcript segments | 12 months after last call/request activity | Last call/request activity | Delete sooner on a valid erasure request; account closure triggers cleanup; legal/financial holds can block |
| Call audio | none currently stored by us | Not retained | — | Audio processed in real time for STT. If recording/storage is later enabled, do a new DPIA/consent and set a period |
| Payment, invoice, tax and accounting records | pack, amount, VAT, Stripe/purchase ID, receipt/invoice, credit ledger, reconciliation | 10 years after the end of the relevant calendar year | End of calendar year | Required by Italian tax/accounting law; survives account closure on a tombstoned/limited user record; confirm exact period with accountant |
| Credit ledger and financial holds | grants, reserve/consume/release/refund, chargeback | Retained with payment records as required; operational copy follows the financial hold | Transaction | Do not delete financial reconciliation records until legally allowed |
| Support/complaints | support messages, ticket evidence, operator resolution | 24 months after closure | Ticket closure | If a legal claim arises, retain for the claim |
| Consent and legal-acceptance records | accepted document/version, timestamp, account/request link | 6 years from acceptance or end of relationship | Acceptance or end | To demonstrate compliance and defend claims; confirm with counsel |
| Marketing preferences | opt-in/opt-out, consent record | Until withdrawn + the period needed to honour it | Withdrawal | The product currently sends service messages, not marketing; no marketing without consent |
| Backups | encrypted backup copies of production data | Deleted/overwritten within 90 days of being superseded | Backup date | Restored only for continuity; access restricted; backup restore tests must not reintroduce deleted data into live systems |
| Optional analytics | aggregate usage data | No more than 14 months | Collection | Health/transcript data excluded; provider setting must match |
| Clinic staff/call-recipient data | name, role, voice, call content, metadata | Within the same call/transcript record, up to 12 months after last activity | Last call activity | Legal basis/consent restrictions apply to transcription/recording |

## 2. Holds and exceptions

- A legal hold, active complaint, security investigation, tax/accounting obligation or
  exercise/defence of legal claims can extend retention for the relevant data. Record the
  hold's scope and reason.
- We do not delete data that we are legally required to keep. Financial records are
  retained with sufficient identifiers to reconcile, even after the account is closed.
- We may retain aggregated, irreversibly de-identified statistics that do not identify a
  person; such data is outside this schedule.
- An erasure request is handled under the Privacy Policy; it does not override a legal
  obligation or a valid hold, and we explain the applicable exception.

## 3. Account deletion workflow

1. The account holder confirms deletion/re-authenticates as required.
2. The sign-in account is disabled or deleted at the identity provider (Firebase/Google/
   Apple where applicable) and active sessions are revoked.
3. Active calls/requests are stopped or allowed to reach a safe state; future calls are
   blocked.
4. User-scoped non-financial data (call cards, requests, transcripts, translations,
   notifications, support-accessible content) is deleted under the retention worker,
   subject to holds.
5. Financial records, invoice/tax data and credit-ledger/reconciliation records remain in a
   restricted form, detached from call content to the extent possible, under the financial
   retention period.
6. The deletion is recorded in a proof/audit record without retaining the deleted content.
7. Backups expire through the normal 90-day cycle and are not restored into live systems
   except for continuity.

## 4. Implementation requirements

- Production retention must be fail-closed: no destructive defaults. Require an approved,
  versioned policy and explicit enablement; dry-run/plan before applying.
- Delete or anonymize data when its period ends; do not hide expired transcript reads as a
  substitute for actual deletion.
- Enforce access control and audit, and never log transcript/call-card text, patient data
  or secrets.
- Test deletion, holds, financial retention, transcript expiry, export and account close in
  production-like conditions with synthetic data before launch.
- Update this schedule and the Privacy Policy whenever the law, providers, data use or
  product changes require it.

## 5. Sign-off

Owner/counsel approval: ____________________  Date: ____________
DPO (if appointed): ____________________  Date: ____________
Provider/DPA review: ____________________  Date: ____________
