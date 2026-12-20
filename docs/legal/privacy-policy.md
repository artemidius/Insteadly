# Insteadly Privacy Policy

**Status:** production draft v1.0 for counsel review — not yet published. Publication
requires counsel approval, DPIA/DPA review and the final provider list described in
[README.md](README.md). **Owner decision (2026-12-20):** the public site omits the
DPO-appointment and redundant "Data protection contact" wording below; this drafting pack
retains it as history. Last updated: 20 December 2026.

This Privacy Policy explains how **Insteadly S.r.l.** (“Insteadly”, “we”, “us”, “our”)
processes personal data when you visit https://insteadly.org, use the Insteadly web app or
ask our AI assistant to call medical practices. It also explains the data we process about
staff at practices that receive our calls.

Insteadly is an appointment-request service. **We are not a medical provider, we do not
provide medical advice or treatment, and we do not replace a doctor.** The medical practice
remains responsible for its own appointment, patient and medical records.

## 1. Controller and contact

**Controller:** Insteadly S.r.l.
**Registered office:** Via Campania 38A, 80017 Melito di Napoli (NA), Italy
**Privacy contact:** contact@insteadly.org
**Data protection contact:** contact@insteadly.org

We will appoint a Data Protection Officer and publish their contact details if required by
applicable law. You can always contact us first at the address above.

## 2. Scope and important limits

This policy applies to:

- visitors to our public website;
- account holders and people who use the app;
- people whose data is included in a call card or appointment request, including a patient
  for whom an account holder makes a request;
- people who contact us or receive a service notification;
- staff at medical practices that receive our calls.

The practice may be an independent controller for its own medical records and its own use of
the information we communicate to it. The practice's privacy notice applies to that use. Our
service is not an emergency service. Do not use it for urgent or emergency medical needs.

## 3. Personal data we process

We may process the following categories.

**Account and authentication data.** Name, email address, password hash (we do not receive
your plaintext password), authentication provider identifiers and tokens from Firebase,
Google or Apple, phone number, phone and email verification status, session data, language
and preferences, account settings, and security/audit records.

**Call-card and health-related data.** The patient's name and, where supplied, contact
details; your relationship to the patient and your authority to request an appointment;
the practice, doctor or specialty; the reason for the appointment; symptoms, conditions,
medications, allergies or other information you choose to provide; appointment preferences
and exclusions; the call brief; and any health-related information that we generate or
receive in connection with the request. This can be **special-category personal data** under
Article 9 GDPR.

**Call and transcript data.** The practice phone number, call timestamps, call metadata,
connection and retry events, the assistant's and practice's spoken words, the live
transcript, machine translations, structured call outcomes, appointment details, callback
requests, cancellation/no-availability outcomes, and call-quality/abuse signals. We do not
currently store call audio in our own systems. Audio is processed to provide speech-to-text
and the live call. If we enable audio recording or storage, we will give the notices and
obtain the consents required by law and update this policy.

**Payment and credit data.** Purchased pack, amount, currency, tax, payment status, Stripe
identifiers, receipt/invoice records, purchase time, credit balance, expiry, reservations,
consumption, release, refunds, chargebacks and reconciliation records. Card data is handled
by Stripe; we do not receive or store full card numbers.

**Communications and support data.** Messages, complaints, support requests, consent/legal
acceptance records and the information needed to respond.

**Usage and security data.** IP address, device/browser information, request logs, roughly
located region, timestamps, security events, rate-limit and fraud signals, and—only where
you consent—analytics data. We do not place health data, transcript content or account
identifiers in URLs used for analytics.

**Practice staff data.** Names, roles, business contact details, spoken content and voices
of staff at practices we call, call metadata and transcript data.

We do not intentionally collect more health information than is needed to request the
appointment you asked for. Please do not include information in a call card that is not
necessary for the request.

## 4. Sources

We receive data from you (including information entered in the app or provided in a call
card), from your authentication provider (Firebase, Google or Apple), from Stripe, from the
medical practice during a call, from our service providers, and from public or licensed
directory sources for practice contact data. If you give us another person's data, you
confirm that you are authorised to do so and that you have informed them where required.

## 5. Why we process data and our legal bases

| Purpose | Data | Legal basis (GDPR) |
|---|---|---|
| Create and operate your account, authenticate you, verify email/phone and keep you signed in | Account, authentication, session and verification data | Performance of a contract (Art. 6(1)(b)); our legitimate interest in security where applicable (Art. 6(1)(f)) |
| Build the call card, contact the practice, make the requested call and provide the transcript/outcome and appointment record | Call-card data, practice/doctor/specialty, call data, transcript, translations, outcomes and appointments | Performance of a contract (Art. 6(1)(b)); **explicit consent** for special-category health data (Art. 9(2)(a)) and, where applicable, for transcription/translation |
| Ask a practice for an appointment on your behalf and record the practice's response | Call-card, patient and call data | Contract; explicit consent for health data; legitimate interests (Art. 6(1)(f)) where the practice communicates about business contact data |
| Process purchases, credits, invoices, taxes, refunds and disputes | Payment, credit, invoice and transaction data | Contract; legal obligation (Art. 6(1)(c)); legitimate interests in fraud prevention and legal claims (Art. 6(1)(f)) |
| Provide customer support, handle complaints and answer questions | communications, account and, where necessary, call request data | Contract; legitimate interests; explicit consent if health data is needed for the support request |
| Keep the service secure, prevent fraud/abuse, enforce limits and investigate incidents | Security, usage, logs and account data | Legitimate interests (Art. 6(1)(f)); legal obligations where applicable |
| Send service notifications and, subject to any required consent, optional communications | account/contact data, notification preferences | Contract; consent for optional communications; legitimate interests for service notices |
| Comply with law, respond to authorities, establish/exercise/defend legal claims | relevant records | Legal obligation; legitimate interests (Art. 6(1)(f)) |
| Optional analytics | device/browser and usage data, subject to cookie consent | Consent (Art. 6(1)(a)) where required |

We do **not** use health data for advertising, profiling for advertising or selling data. We
do not sell personal data.

### Explicit consent for health data

Where a call request involves health or other special-category data, our lawful basis is
your explicit consent under Article 9(2)(a) GDPR. We ask for this separately from the
general acceptance of the Terms and Privacy Policy—see the
[Health Data Consent](health-data-consent.md)—and we record the version and time of the
consent. The consent covers the specific request you confirm. You can withdraw it at
any time before or during processing by contacting us or using the available account
controls; withdrawal does not affect processing already carried out and may mean we cannot
complete the request. If you withdraw consent, we may stop the call and may be unable to
provide the service.

## 6. AI, automated processing and telephone calls

We use artificial intelligence and automated systems for the following:

- converting speech to text and text to speech during a call;
- conducting the call using the call card you reviewed and confirmed;
- translating the live transcript and presenting it as a machine translation;
- extracting a structured outcome from the call;
- scheduling and retrying calls under the configured limits;
- powering the optional intake assistant that helps you fill in a call card.

The assistant identifies itself as an AI at the start of every call. This disclosure also
serves as our AI-transparency notice where the EU AI Act or similar law applies. It uses
the approved call card and must not invent patient facts or give medical advice. AI outputs
can be inaccurate; a transcript is a machine transcript, not a clinical record, and you should
confirm the appointment with the practice.

We do not use automated processing to make medical decisions. A booking is recorded only
after the practice confirms it. We do not use solely automated decision-making that
produces legal or similarly significant effects within the meaning of Article 22 GDPR. If
we introduce a decision of that kind, we will provide information about it and a route for
human review. You can contact support about any automated output.

Our service providers process call content only under our instructions and applicable data
protection contracts. We do not authorise them to use your data for their own advertising
or to train general-purpose AI models. Any provider that cannot meet those requirements
must not be used for health-related call content.

## 7. Who receives personal data

We may share personal data with:

- **the medical practice** you ask us to call, including the information in the call card
  and the outcome; the practice uses it for its own appointment and patient administration;
- **our service providers** for hosting, authentication, payments, email delivery,
  telephony, speech, AI dialogue and translation, customer support, security and analytics;
- our professional advisers, auditors, insurers and legal advisers where needed;
- courts, regulators, law-enforcement or other public authorities where required by law;
- a successor in a merger, acquisition, financing or sale of assets, subject to appropriate
  confidentiality and data protection;
- parties where necessary to protect rights, safety, security or prevent fraud/abuse.

A current list of service providers and their roles is maintained on the
[Subprocessors](subprocessors.md) page. We require processor contracts under Article 28
where the provider processes personal data on our behalf. We do not sell personal data.

Calls are made to practices on your behalf. The practice may record or process the call
under its own policies; we do not control that processing.

## 8. International transfers

We operate from the European Economic Area and use providers that may process data in the
EEA and, for some services, outside it. Where data is transferred outside the EEA, we use an
adequacy decision where available, or appropriate safeguards such as the European
Commission's Standard Contractual Clauses together with supplementary measures. The
[Subprocessors](subprocessors.md) page identifies the providers and locations we use. If a
provider is in a high-risk location for health data, we will not use it for live calls
without legal approval and a transfer impact assessment.

## 9. Retention

We keep personal data only for as long as needed for the purposes above, the retention
schedule and any legal obligations. The intended production schedule is:

| Data | Retention |
|---|---|
| Account and profile data | While the account is active and for up to 30 days after closure (except records kept for legal/financial reasons or legal claims) |
| Call cards, requests, transcripts, translations, outcomes and appointments | Up to 12 months after the last call/request activity, unless you delete them earlier or a longer legal hold applies |
| Call audio | Not stored by us in the current service; if recording/storage is later enabled, a separate notice/consent and period will apply |
| Payment, invoice, tax and accounting records | Up to 10 years after the end of the relevant calendar year, as required by Italian tax/accounting law, or the period required by law |
| Support and complaint records | Up to 24 months after closure |
| Consent and legal-acceptance records | Up to 6 years from acceptance or the end of the relationship, as needed to demonstrate compliance and handle legal claims |
| Security and abuse logs | Up to 12 months unless a longer period is required for an investigation or legal claim |
| Backups | Deleted or overwritten in the normal backup cycle, up to 90 days; restored only if needed for continuity |
| Optional analytics | Up to 14 months, in line with the configured analytics property |
| Marketing preferences | Until withdrawn or as required by law; we currently do not send marketing |

The final retention schedule must be approved by the owner/counsel and reflected in the
configured retention policy. We may keep limited records longer where law, a legal hold, a
dispute, fraud prevention or security requires it. When the period ends, we delete or
anonymise the data.

## 10. Security

We use technical and organisational measures appropriate to the risk, including encrypted
connections, access controls, least-privilege support access, hashed authentication
secrets, service-provider contracts, security logging and incident-response procedures.
No internet service is completely secure. We will notify you and the competent authority of
a personal-data breach where the law requires it.

## 11. Your rights

Subject to applicable law, you may request:

- access to your personal data;
- correction of inaccurate data;
- deletion of data (right to erasure);
- restriction of processing;
- portability of data you provided, where applicable;
- objection to processing based on legitimate interests;
- withdrawal of consent at any time, without affecting prior lawful processing;
- human review of automated processing, where applicable;
- a complaint to a supervisory authority.

To exercise a right, contact **contact@insteadly.org**. We may need to verify your identity.
We will respond within one month, extendable by up to two months for complex requests, and
will explain any extension.

If you are in the EEA, you can complain to the Italian **Garante per la protezione dei dati
personali** (www.garanteprivacy.it) or the supervisory authority where you live or work.

## 12. Cookies and similar technologies

We use strictly necessary browser storage for sign-in and security; optional analytics
requires your consent as described in the Cookie Policy. Cookie settings are available in
the footer. See the [Cookie Policy](cookie-policy.md).

## 13. Children

The account holder must be at least 18 years old. We may process the data of a patient
under 18 only where the account holder is their parent or legal guardian or otherwise has
lawful authority to act for them. If you believe a child's data has been provided without
proper authority, contact us.

## 14. If you work at a medical practice

When we call a practice, we process the staff member's name, role, business contact details,
voice and the content of the call. We use this to make the appointment request and keep the
call record. Our legal basis is the legitimate interest in making the request and, where
required by law (including for recording/transcription), consent. We tell the person at the
start that the call is handled by an AI assistant and how transcription/recording is
handled. A practice can tell the assistant that it does not consent or can contact us to
object or request that its number not be called. We do not use practice staff data for
marketing. Practice staff have the same rights described in section 11.

## 15. Changes

We may update this policy as the service, providers or law change. We will post the updated
version with a new effective date and, where required, notify you. If a change materially
affects health-data processing, we will seek any required consent. The version published at
the time of a processing activity applies to that activity.

## 16. Contact

Questions, requests and complaints:

**Insteadly S.r.l.**
Via Campania 38A, 80017 Melito di Napoli (NA), Italy
**contact@insteadly.org**
https://insteadly.org
