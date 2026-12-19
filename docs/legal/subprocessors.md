# Insteadly Subprocessors

**Status:** production draft v1.0 — not yet published. This list must be finalized against
signed contracts before production calls/payments are enabled. See
[README.md](README.md). Last updated: 19 December 2026.

**Controller:** Insteadly S.r.l., Via Campania 38A, 80017 Melito di Napoli (NA), Italy.
**Contact:** contact@insteadly.org.

We use the following service providers (processors or, where stated, independent
controllers) to operate the Service. They may process personal data only as described in
our Privacy Policy and their contracts with us. We require Article 28 GDPR data-processing
terms and appropriate transfer safeguards where data leaves the EEA. A provider is added to
this page before it receives live production data.

## 1. Hosting, authentication, payments and email

| Provider (contracting entity) | Purpose | Location |
|---|---|---|
| **Hetzner Online GmbH** | Cloud hosting, application servers and storage | Germany / Finland (EU) |
| **Google Ireland Limited / Google LLC (Firebase)** | Account authentication (email/password, Google sign-in, phone verification), security/reCAPTCHA and related identity services | Ireland / United States |
| **Apple Distribution International Limited** | “Sign in with Apple” authentication | Ireland / United States |
| **Stripe Payments Europe, Ltd. / Stripe, Inc.** | Payment processing, hosted Checkout, receipts/invoices, fraud and payment dispute handling | Ireland / United States |
| **Resend, Inc.** | Transactional email delivery and bounce/complaint processing | United States |

## 2. Call processing and AI providers

These providers are enabled only after the corresponding production gates, DPAs and
transfer assessments are approved. They are the intended production stack; the final list
must be confirmed with counsel/owner and kept current.

| Provider | Purpose | Location / transfer position |
|---|---|---|
| **Twilio Inc. / Twilio Ireland Limited** (final contracting entity to be confirmed) | Outbound telephony, caller ID, call control and media streams | Ireland / United States; DPA/SCC required |
| **GRQ Digital Capital LLC (Giggy)** | Speech-to-text, text-to-speech and live voice processing | United States; DPA/SCC and transfer assessment required |
| **OpenAI (OpenAI Ireland Limited / OpenAI OpCo, LLC)** — recommended production provider | Dialogue/AI call handling, translation and/or intake assistance, with EU data-residency arrangements where available | EU/US; DPA, SCC and transfer assessment required |
| **DeepSeek** | Not approved for production health data. It is not part of the approved production stack unless counsel expressly approves it with a DPIA/TIA and the provider is added here. | PRC; high-risk transfer — do not enable for live health data without approval |

The final production provider selection must respect the health-data restrictions in the
Privacy Policy and the legal pack. The subprocessor list must not be published with a
provider that is not under contract.

## 3. Other processing

- We use **Firebase/Google** authentication data and **Stripe** hosted checkout; those
  providers may act as independent controllers for some of their own fraud/security or
  payment functions under their terms. Their notices apply to those functions.
- Payment card data is handled by Stripe; we do not store full card numbers.
- Email notifications are sent through Resend with the approved sender identity. The
  production sender is **contact@insteadly.org**.
- Medical practices that receive a call are separate service recipients/controllers for
  their own records. They are not listed as our subprocessors.

## 4. International transfers

Our main hosting is in the EU. Some providers process data in the United States or, if
approved, another country. Where required, we use adequacy decisions or the European
Commission's Standard Contractual Clauses with supplementary measures. Contact us at
contact@insteadly.org for information about the applicable safeguards.

## 5. Changes

We will update this page before adding or changing a processor that receives live personal
data. You can contact us for the current list or for a copy of the relevant processing
terms where required by law.
