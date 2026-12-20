# Insteadly Legal and Compliance Launch Checklist

**Status:** owner/counsel checklist for production; prepared 2026-12-19. Not legal advice.
This is the internal companion to the public legal documents. See
[README.md](README.md).

**Operator:** Insteadly S.r.l., Via Campania 38A, 80017 Melito di Napoli (NA), Italy.
**Contact:** contact@insteadly.org.

## A. Company and publication

- [x] Owner decision (2026-12-20): the public site must not display VAT number, tax code,
  REA number/court, share capital, PEC, legal representative or DPO; the production legal
  gate requires only the operator name, registered address and contact email. The public
  privacy page no longer carries DPO-appointment or data-protection-contact wording (the
  drafting pack retains it as history). This is an owner publication decision, not
  counsel approval.
- [ ] Confirm the exact registered company name and address (name, registered address and
  contact email are owner-confirmed).
- [ ] Counsel confirms the legal effect of omitting the registration fields from the public
  imprint.
- [ ] Confirm `contact@insteadly.org` is the production privacy/legal/support contact (or
  add role aliases that exist).
- [ ] Confirm the initial production market, call language(s) and launch locales.
- [ ] Finalize legal page versions/effective dates and remove all `provisional` labels only
  after sign-off.

## B. Counsel review and GDPR

- [ ] Italian/EU counsel reviews privacy, terms, cookies, imprint, subprocessors, call
  consents, health-data consent, refund/withdrawal and retention.
- [ ] DPIA for health data, AI/voice and any large-scale/special-category processing is
  completed before live calls (Art. 35 GDPR). Record residual risks and measures.
- [ ] Record of processing activities (Art. 30) is completed.
- [ ] DPO necessity assessment (Art. 37) completed; if required, a DPO is appointed. The
  owner decided the public site must not display a DPO field; counsel confirms whether any
  publication duty still applies.
- [ ] Data subject request procedure, identity verification and response workflow is in
  place.
- [ ] Personal-data breach response/notification procedure is in place.
- [ ] Retention policy approved, versioned and implemented; financial/legal holds defined.
- [ ] Account export/deletion and provider deletion paths tested.
- [ ] No health data, transcript or credentials in logs, URLs, analytics or support
  retention without a valid need.

## C. Providers and transfers

- [ ] A signed Art. 28 DPA exists for every processor (hosting, auth, payments, email,
  telephony, speech, AI/dialogue, translation, analytics/support).
- [ ] Transfer impact assessment/appropriate safeguards for non-EEA providers is complete.
- [ ] Final AI dialogue/translation provider decision documented. **DeepSeek (PRC) is not
  approved for special-category health data without counsel approval, DPIA/TIA and
  appropriate security measures. OpenAI with EU data residency is the recommended default.**
- [ ] Giggy's US processing and any subprocessors are assessed; no provider may train on
  health data or use it for advertising.
- [ ] Subprocessors page matches signed/live providers; do not list unconfirmed providers
  as if contracted.
- [ ] Recheck children's data/authority and vulnerable-person safeguards.

## D. Calls, transcription and AI

- [ ] Local counsel advice on call recording/transcription consent for the launch market is
  obtained.
- [ ] AI disclosure is made at the start of every call; the practice can ask to stop.
- [ ] Clinic-side transcription/recording notice and consent/refusal handling is
  implemented in the call opening and tested; no transcription/recording without required
  consent.
- [ ] The call script and wording are reviewed in the call language.
- [ ] No call audio is stored by us in the current design; if recording is ever enabled, a
  new DPIA/notices/consents and retention are required.
- [ ] AI Act transparency/AI-literacy review completed; no medical advice, emergencies or
  high-risk clinical claims; transcript/translation labelled as machine output.
- [ ] No training on user health data; provider contracts confirm.

## E. Consumer, payments and tax

- [ ] Consumer pre-contract information and Terms of Sale reviewed.
- [ ] D.Lgs. 209/2025 digital withdrawal function and pre-contract requirements assessed;
  implement the required function and confirmation.
- [ ] Refund/withdrawal policy and model form approved; product supports withdrawal,
  cancellation, refund and credit revocation.
- [ ] Pack rules/validity and price disclosure are consistent across the public pricing
  page, app and Terms.
- [ ] Stripe live account/business verification, live tax treatment, invoices/receipts and
  refunds approved by owner/accountant.
- [ ] Chargeback/dispute handling and reconciliation process defined.
- [ ] Financial-record retention (likely 10 years) confirmed and implemented.

## F. Cookie, analytics and content

- [ ] GA4 property/privacy review completed; no analytics before consent; exact cookie names
  and durations reflected in the Cookie Policy.
- [ ] Cookie consent UI and withdrawal tested; no analytics on public pages without consent.
- [ ] Legal page links and version records work in the app and on the site.
- [ ] Launch-locale translations of UI and legal/high-stakes content are human-reviewed;
  unreviewed locales are not published or indexed.
- [ ] Search Console/Bing/GA4 and prompt-baseline ownership recorded.

## G. Sign-off record

| Area | Owner | Date / evidence |
|---|---|---|
| Public legal identity; registration-field omission | Owner | Owner decision 2026-12-20; counsel confirmation of the legal effect open |
| Privacy/terms/cookies/imprint/subprocessors/consents | Owner/counsel | |
| DPIA/ROPA/DPO assessment | Owner/DPO/counsel | |
| Processor DPAs and transfer assessments | Owner/legal/ops | |
| Call recording/transcription/AI Act | Counsel + product | |
| Consumer withdrawal/refund/tax | Counsel/accountant/payments | |
| Retention and account deletion | Owner/counsel/ops | |
| Cookie/analytics | Owner/counsel | |
| Final launch decision | Owner | |
