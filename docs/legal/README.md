# Insteadly — production legal pack

**Prepared:** 2026-12-19
**Status:** final-form drafts for owner instructions and legal review. **Not yet published and
not legal advice.** Do not remove the `provisional` labels on the live site, mark a document
`reviewed`, or enable production auth/payments/calls until the applicable items below are
completed and counsel has signed off.

**Controller/operator (owner-confirmed):** Insteadly S.r.l., Via Campania 38A, 80017
Melito di Napoli (NA), Italy. Contact: **contact@insteadly.org**. The live Resend domain
`insteadly.org` is verified for sending and receiving and the `contact@insteadly.org` inbox
exists. Do not publish the earlier `insteadly@job-adapter.com` address.

**Owner decision (2026-12-20):** the public site must not display the VAT number, tax
code, REA number/court, share capital, PEC, legal representative or DPO. The public legal
identity model and the production legal gate require only `entity_name`,
`registered_address` and `contact_email`. This records an owner publication instruction,
not counsel approval: the drafting pack and its bracketed fields remain as history, and
counsel should confirm the legal effect of omitting these fields from the public imprint.
The same decision removed the public privacy page's DPO-appointment sentence and redundant
"Data protection contact" line; the drafting-pack [privacy policy](privacy-policy.md)
retains that wording as history.

## Documents

| File | Purpose | Live page / use |
|---|---|---|
| [privacy-policy.md](privacy-policy.md) | GDPR/Italian Privacy Code notice, including health data, AI/voice, transfers, retention and rights | `/en/legal/privacy`; link from sign-up and app privacy |
| [terms-of-service.md](terms-of-service.md) | Terms of use and sale for call packs and calls (no subscriptions), liability, withdrawal, disputes | `/en/legal/terms` |
| [cookie-policy.md](cookie-policy.md) | Cookie/local-storage inventory, consent and analytics | `/en/legal/cookies`; cookie settings |
| [legal-notice.md](legal-notice.md) | Italian e-commerce/company imprint information | `/en/legal/imprint` |
| [subprocessors.md](subprocessors.md) | Current processors and international-transfer list | `/en/legal/subprocessors` |
| [call-consent-and-ai-disclosure.md](call-consent-and-ai-disclosure.md) | User authority, AI disclosure, call handling and clinic-side notice/consent | `/en/legal/call-consent`; call-card confirmation |
| [health-data-consent.md](health-data-consent.md) | Separate explicit Art. 9 consent to health/special-category data processing | `/en/legal/health-data-consent`; call-card confirmation |
| [call-transcript-consent.md](call-transcript-consent.md) | Separate explicit consent for transcription, translation and transcript storage | `/en/legal/call-transcript-consent`; call-card confirmation |
| [refund-and-withdrawal-policy.md](refund-and-withdrawal-policy.md) | Consumer withdrawal/refund terms and process | `/en/legal/refund-and-withdrawal`; linked from pricing and terms |
| [data-retention-policy.md](data-retention-policy.md) | Internal retention schedule to implement and summarize in the privacy policy | Internal; implement before production |
| [compliance-checklist.md](compliance-checklist.md) | Counsel/owner sign-off list and known open legal risks | Internal |


## Phase 7A pack-to-site mapping and status

The Phase 7A implementation ported the public policy bodies from this pack, section by
section, into the public-site content model. All nine public legal pages remain
**internally provisional and noindex**: temporary published version
`phase7-temporary-1`, effective date 2026-12-20. Under the owner's 7F temporary
publication authorization the provisional banner and label are suppressed; the source
content remains provisional. This mapping records engineering work only; it is not legal
approval, counsel review or an acceptance record for final terms.

| Pack file | Site page ID / path | Status |
|---|---|---|
| [privacy-policy.md](privacy-policy.md) | `privacy` / `/en/legal/privacy` | Ported; provisional |
| [terms-of-service.md](terms-of-service.md) | `terms` / `/en/legal/terms` | Ported including Annex A model withdrawal form; provisional |
| [cookie-policy.md](cookie-policy.md) | `cookies` / `/en/legal/cookies` | Ported; provisional |
| [legal-notice.md](legal-notice.md) | `imprint` / `/en/legal/imprint` | Ported; owner-confirmed name/address/contact only; the seven registration fields were removed from the public site by the 2026-12-20 owner decision and remain only in the drafting pack |
| [subprocessors.md](subprocessors.md) | `subprocessors` / `/en/legal/subprocessors` | Ported; final provider list and contracts still pending |
| [call-consent-and-ai-disclosure.md](call-consent-and-ai-disclosure.md) | `call-consent` / `/en/legal/call-consent` | Ported; provisional; one of the three call-card consents |
| [health-data-consent.md](health-data-consent.md) | `health-data-consent` / `/en/legal/health-data-consent` | Ported; provisional; one of the three call-card consents |
| [call-transcript-consent.md](call-transcript-consent.md) | `call-transcript-consent` / `/en/legal/call-transcript-consent` | Ported; provisional; one of the three call-card consents |
| [refund-and-withdrawal-policy.md](refund-and-withdrawal-policy.md) | `refund-and-withdrawal` / `/en/legal/refund-and-withdrawal` | Ported; provisional; linked from terms and pricing |
| [data-retention-policy.md](data-retention-policy.md) | Not ported | Internal; implement and approve before production |
| [compliance-checklist.md](compliance-checklist.md) | Not ported | Internal |

The account-creation consent manifest remains privacy + terms only. The call-card consent
manifest requires the three separate documents in the fixed order `call-consent`,
`health-data-consent`, `call-transcript-consent`. Production startup now runs a strict
read-only legal gate: it requires the three known identity fields and refuses while any
legal page is provisional, unresolved or not versioned/dated. With today's content,
production startup is intentionally refused.

**Stage 7F mechanism (not an approval):** 7F-PR1 adds the production-only,
version-pinned owner launch authorization and the page-by-page inventory mechanism
described in [the launch-authorization runbook](../runbooks/launch-authorization.md).
No owner launch authorization record is present in this repository and none is recorded
by that code change. With today's legal content the provisional labels, internal
`provisional:true` status, noindex treatment and production legal-gate refusal remain in
force. A future recorded temporary authorization can hide only the presentation labels
for its exact pages; it does not make the documents final, supply the missing tax/VAT or
withdrawal wording, or open counsel/law-department, GA4, notification, retention or final
withdrawal gates. The §4.1 tax/VAT and withdrawal inputs remain owner/legal department
decisions.

## Drafting-pack placeholders and owner decision

The owner supplied the company name, registered address and contact email. **Owner
decision (2026-12-20):** the company-registration and legal fields below are not displayed
on the public site and are no longer required by the production legal gate. They remain in
this drafting pack and its bracketed placeholders as history; counsel should confirm the
legal effect of omitting them from the public imprint. The remaining items are still
needed for counsel/contracts or production:

- **VAT number** and tax code (if different)
- **REA number** and the Italian chamber/court of registration
- **Share capital** (if applicable)
- **PEC** (certified email)
- **Legal representative** (name/role)
- **DPO** appointment/contact **or** confirmation that no DPO is required under Art. 37 GDPR
- Address of any local representative if one is required
- Final **email addresses** for privacy/legal contact if they differ from `contact@insteadly.org`
- Final production **subprocessor list** and contracts (see below)
- Final **retention schedule** and retention policy version
- Final **tax/refund/withdrawal** instructions and terms
- Final **launch-locale** translations/reviews

Do not put real IDs, credentials or personal data in this repository unless they are
intended to be public.

## Legal risks that must be resolved before live calls/payments

These are not optional polish items.

1. **Health data / Art. 9 GDPR.** Appointment specialties, reasons, patient details, call
   audio/transcripts and translations can be special-category health data. The product must
   obtain separate, explicit, granular consent for this processing (not a bundled sign-up
   checkbox) and keep an auditable consent version per call. See the privacy policy and call
   consents.
2. **Call recording and transcription in the launch market.** Recording/transcribing a call
   can engage local criminal/telecommunications and data-protection rules. The product must
   disclose that it is AI at the start of every call, explain the transcription/recording,
   and obtain the required consent from the practice before transcription. If the practice
   refuses, the system must not transcribe/record and must handle the call safely. The current
   user-side consent alone is not enough. Obtain local counsel advice for the launch market
   and implement the clinic notice before any live clinic call. Audio storage remains off
   unless separately approved.
3. **DeepSeek/PRC processing.** The current stack can use DeepSeek for dialogue/translation.
   Sending special-category health data to a PRC provider is a high-risk international
   transfer. This pack recommends OpenAI API with EU data residency (or another approved EEA
   provider) for production. Do not enable any provider's `health_data_approved` setting
   without a signed DPA, a transfer assessment/TIA and counsel approval. The subprocessors
   page, privacy policy and call consents must match the final provider choice.
4. **Consumer withdrawal and the 2026 Italian Consumer Code.** The sale of prepaid call
   credits and the use of the app may trigger the consumer withdrawal rules and the digital
   withdrawal-function/pre-contract information requirements introduced by D.Lgs. 209/2025.
   Counsel must confirm the exact implementation. The product needs a working withdrawal
   path and the model form, not only a negative "no refunds" clause. Verify whether the
   digital withdrawal function is mandatory here.
5. **AI Act (Regulation (EU) 2024/1689).** Calls must disclose AI interaction at the outset;
   AI-generated transcripts/translations must not be presented as human medical advice.
   Confirm whether any additional transparency or AI-literacy obligations apply.
6. **DPIA, ROPA, DPO.** The combination of health data, voice processing and AI is likely to
   require a DPIA (Art. 35 GDPR) and a documented processing inventory. Do the DPO necessity
   assessment before launch. The team has no legal authority to invent these conclusions.
7. **Cookie/analytics consent.** Production GA4 must not load before consent; the cookie
   policy must list the actual cookies/local storage and their durations once GA4 is enabled.
8. **Financial/accounting retention.** Italian accounting/tax law may require payment and
   invoice records to be kept for 10 years. Account deletion must preserve what the law
   requires and detach/delete the rest. Counsel/accountant must confirm.
9. **DeepSeek/Giggy/Twilio/Resend/Stripe DPAs and transfers.** Each processor needs a signed
   Art. 28 DPA; non-EEA providers need a transfer mechanism and, where required, a TIA.
   Hetzner is the hosting provider; the production call and AI providers must be added to the
   public subprocessor list only when approved and live.
10. **Translations.** Only English is currently published. Do not publish German/Italian or
    other languages for legal/high-stakes content without a human review. A locale is not a
    translation file dropped into the UI.

## Publishing checklist

- [ ] Public legal identity (name, registered address, contact email) complete; owner
  decision on registration fields recorded; counsel confirms the legal effect of omission
- [ ] Counsel approval recorded for privacy, terms, cookie, imprint, subprocessors and all
  three call consents (call, health-data and transcript)
- [ ] DPIA, DPO assessment, ROPA and processor DPAs/TIAs complete
- [ ] Retention schedule approved and the retention worker implemented/tested
- [ ] Clinic-side call notice/consent live in the call opening; local recording law reviewed
- [ ] Final provider list, contracts and approvals reflected in the documents
- [ ] Digital withdrawal/refund function and consumer pre-contract terms live
- [ ] GA4/cookie inventory matches what is deployed
- [ ] Legal pages published and document versions recorded
- [ ] Remove `provisional` and set final reviewed/effective versions
- [ ] Remove all demo/test/provisional labels from customer flows

## Source references

- GDPR (Regulation (EU) 2016/679)
- Italian Personal Data Protection Code (D.Lgs. 196/2003, as amended)
- Italian Consumer Code (D.Lgs. 206/2005, as amended, including D.Lgs. 209/2025)
- Italian e-commerce law (D.Lgs. 70/2003)
- EU AI Act (Regulation (EU) 2024/1689)
- Garante per la protezione dei dati personali: <https://www.garanteprivacy.it>
