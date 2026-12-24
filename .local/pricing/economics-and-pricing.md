# Insteadly MVP — Internal Economics & Pricing Model

**INTERNAL WORKING NOTE — NOT FOR COMMIT.** Saved under `.local/` (git-ignored). The public
repo contains only the confirmed pack numbers and validity periods.

**Status:** draft for review · 2026-12-18
**Companions (public docs):** [MVP product definition](../../docs/mvp/README.md) · [high-level implementation plan](../../docs/mvp/implementation-plan.md) · [SEO & LLM visibility](../../docs/mvp/seo-and-llm-visibility.md)
**Scope:** variable cost per connected call, pack economics, margin targets, credit rules and
payment requirements for the MVP. It is a model, not a promise: the first real calls and the
first provider invoices must replace the assumptions below.

---

## 1. Bottom line

- **Telephony is the dominant variable cost.** DeepSeek, Giggy and translation are cheap
  relative to a phone call. A 3-minute call costs roughly **$0.096 on a landline destination and
  $0.19 on a mobile destination** at Twilio's published EEA rates, including
  AI. At the current 5-minute agent cap, mobile can reach **$0.32**.
- At the proposed prices — **5 calls / €3.99**, **10 / €6.99**, **20 / €12.99** — and after an
  illustrative 20% VAT, Stripe card fees and Stripe Tax, net revenue is about
  **€0.60 / €0.54 / €0.52 per call**.
- **"500% margin" is not possible as a gross-margin percentage.** I interpret it as a
  **500% markup on variable cost**: price = 6× cost, i.e. an 83.3% gross margin. The minimum
  "100% margin" is interpreted as a **100% markup**: price = 2× cost, i.e. a 50% gross
  margin. Both readings are shown below.
- On those definitions, the proposed prices are **not reliably at the 5× target**:
  - At 3-minute landline calls with Twilio, 5-pack and 10-pack are near 6× (571% and 509%
    markup), and 20-pack is 477%.
  - At 3-minute mobile calls with Twilio, the packs are 189–235% markup — profitable, but
    well below the 5× target.
  - At the 5-minute cap on mobile, the 10-pack is **83% markup (45.4% gross margin)** and the
    20-pack **74% (42.5%)**, below the 100% minimum markup (50% gross margin).
  - A cheaper telephony route changes the answer materially. Telnyx's published representative EEA
    rate deck can be several times cheaper than Twilio's mobile rate; at approximately
    $0.0121/min all-in, 3-minute calls are 738–873% markup and 5-minute calls 408–490%. That
    must be verified for the actual markets and account before it is used in pricing.
- **Recommendation:** keep the proposed prices as an introductory catalogue, but treat
  **"500% markup" as a stretch goal**, not a promise. Enforce the call/credit rules, measure
  actual duration and destination mix, run a Twilio/Telnyx cost bake-off, and reprice after
  the first 50–100 connected calls. The 50% gross-margin floor is viable for typical short
  calls; it can be breached only in the expensive stress case (mobile, 5 minutes, larger
  packs) and must be covered by caps, provider choice or repricing.

---

## 2. Definitions

Use the terms consistently; "margin" alone is ambiguous.

| Term | Formula | Example |
|---|---|---|
| **Markup / ROI on variable cost** | (net revenue − variable cost) / variable cost | 500% markup → revenue is 6× cost |
| **Gross margin percentage** | (net revenue − variable cost) / net revenue | 500% markup → 83.3% gross margin |
| **Price multiple** | net revenue / variable cost | 6× |
| **Net revenue** | gross price − VAT/sales tax − payment-provider fees | after tax and Stripe fees |

- 500% markup = 6× price multiple = **83.3% gross margin**.
- 100% markup = 2× price multiple = **50% gross margin**.
- A 500% gross margin is mathematically impossible; the maximum is 100%.
- This analysis is **contribution margin** after variable costs, before fixed costs such as
  hosting, number rental, monitoring, support, insurance and staff. Fixed costs must also be
  covered in aggregate.

---

## 3. Provider prices (retrieved 2026-12-18)

All rates are in USD unless stated. Public list prices change; verify the account currency,
taxes, carrier passthrough and the tariff for each market.

### 3.1 Telephony

| Provider / item | Price | Notes |
|---|---:|---|
| Twilio outbound to a representative EEA landline (from EEA) | $0.0176/min | Twilio Programmable Voice |
| Twilio outbound to a representative EEA mobile | $0.0495/min | Same page; mobile can be several times landline |
| Twilio Media Streams | $0.0044/min | Needed for the live voice agent |
| Twilio local number | $1.00/month | Number/rental; additional regulatory fees may apply |
| **Twilio all-in, landline example** | **$0.0220/min** | $0.0176 + $0.0044 |
| **Twilio all-in, mobile example** | **$0.0539/min** | $0.0495 + $0.0044 |
| Telnyx Voice API | $0.002/min platform fee | SIP trunking is billed on top |
| Telnyx SIP outbound, representative EEA route | from $0.0066/min on the public rate deck | Verify origination, destination and mobile applicability |
| Telnyx media streaming | $0.0035/min | |
| **Telnyx all-in, illustrative EEA route** | **≈$0.0121/min** | $0.002 + $0.0066 + $0.0035; must be validated |
| Telnyx local number | from $1.00/month | Destination/country dependent |

The difference between Twilio mobile and the cheaper Telnyx route is large enough to change
whether the 500% target is achievable. The codebase already has both adapters; provider
choice should be part of the Phase 0 pricing/cost review, not an afterthought.

### 3.2 DeepSeek (dialogue and translation)

`deepseek-flash` prices per 1M tokens:

| Item | Peak | Off-peak |
|---|---:|---:|
| Input, cache hit | $0.006 | $0.003 |
| Input, cache miss | $0.30 | $0.15 |
| Output | $1.20 | $0.60 |

- Peak hours are 01:00–04:00 and 06:00–10:00 UTC, Monday–Friday (excluding Chinese public
  holidays); all other hours are off-peak.
- Cache misses and peak hours are the conservative assumption. Cache hits, off-peak calls
  and a shorter prompt make the cost lower.
- DeepSeek's own speech APIs are not used in the current stack. At list prices, DeepSeek TTS
  (per character) and ASR (per hour) are not cheaper than the Giggy Streaming rates.

### 3.3 Giggy (speech)

| Item | Price | Notes |
|---|---:|---|
| TTS Fast | $0.80 per 1M characters | Pro/Studio/Scale rate; Starter $0.92 |
| TTS Streaming, REST Latin script | $5.00 per 1M characters | Needed for the live conversational path if selected |
| TTS Streaming, non-Latin / other surfaces | $10.00 per 1M characters | |
| STT Batch | $0.02 per audio hour | Post-call, lowest priority |
| STT Fast | $0.021 per audio hour | |
| STT Streaming | $0.08 per audio hour | Live call |
| Plans | from $3/month; Pro $10/month buys 1M credits | Purchased credits expire after 1 calendar year |
| Minimums | TTS/STT requests have per-request minimum credits and rounding | Many short requests cost more than the aggregate estimate |

The current adapter supports both Fast and Streaming TTS. Streaming lowers conversational
latency; Fast is much cheaper. The model must use the mode actually selected, and the
actual character count per call should be measured.

### 3.4 Payment and verification

| Item | Price | Notes |
|---|---:|---|
| Stripe standard EEA cards | 1.5% + €0.25 per charge | EEA card example |
| Stripe UK cards | 2.5% + €0.25 | Higher card fees |
| Stripe premium EEA cards | 2.8% + €0.25 | Higher card fees |
| Stripe Tax | 0.5% per transaction | If used; recommended for multi-market VAT/sales tax |
| Stripe Billing | €2/month active account + 0.25% of payout volume | Only if the Billing product is used; subscriptions are not in the initial scope |
| Firebase/Identity Platform phone verification | $0.01–$0.46 per SMS by country (current table; check destination) | First 10 SMS/day are not billed; one-time per verified user, not per call |
| Firebase/Identity Platform MAU | Free up to 50,000 monthly active users | Then tiered |

International card acceptance, local payment methods, currency conversion and taxes vary by
market. Use the Stripe account's actual fee schedule and tax calculation; do not assume the
EEA card rate globally.

### 3.5 Currency, tax and other assumptions

- **ECB reference rate, 2026-12-18:** 1 EUR = **1.0704 USD**. Costs are USD, pack prices are
  EUR. FX moves against margin.
- **Illustrative VAT: 20%.** Some markets are lower or higher; some non-EU markets use sales
  tax. Prices are modelled as tax-inclusive consumer prices. Tax is not revenue.
- **No audio recording.** This avoids storage/recording cost but not transcription cost.
- **No-answer attempts** are modelled as not consuming per-minute telephony spend (verify
  with the provider invoice). Outbound attempts still consume rate-limit/operational budget.
- **Refunds, chargebacks, fraud and unpaid invoices are excluded** from the table. Reserve
  perhaps 2–5% of revenue and add fraud controls; this will lower realised margin.
- **One-time phone verification SMS** and **fixed hosting/number costs** are excluded from
  the per-call table and shown separately.
- **Pack fully used**, within a single tax period; no breakage or expiry benefit is assumed.
- **AI token volumes are estimates**, not measured. Use the first real call invoices to
  replace them.

---

## 4. Cost of one connected call

### 4.1 AI estimate per call

Illustrative 3-minute call, one language, with live transcript translation:

| Component | Assumption | Cost |
|---|---|---:|
| DeepSeek dialogue | 30k input cache-miss + 4k output, peak | $0.0090 + $0.0048 = **$0.0138** |
| Translation | 2k input + 1k output, peak | **$0.0018** |
| STT | 3 min at $0.08/hour (Streaming) | **$0.0040** |
| TTS | 2,000 characters at $5/M (Streaming, Latin) | **$0.0100** |
| **AI + speech total** | | **≈$0.0296** |

At 5 minutes the estimate is roughly **$0.048** (more tokens, 5 minutes of STT and more TTS
characters). Non-Latin TTS adds roughly $0.010 at 3 minutes and $0.017 at 5 minutes.
Using Fast TTS instead of Streaming would save about $0.008 at 3 minutes, but changes the
latency/quality trade-off. Very long or repair-heavy conversations can increase dialogue
tokens; every extra 100k peak cache-miss input tokens adds about $0.03.

### 4.2 Telephony and total

| Scenario | Telephony | AI | **Total variable cost** |
|---|---:|---:|---:|
| Twilio, landline, 3 min | $0.066 | $0.030 | **≈$0.096** |
| Twilio, mobile, 3 min | $0.162 | $0.030 | **≈$0.191** |
| Twilio, landline, 5 min | $0.110 | $0.048 | **≈$0.158** |
| Twilio, mobile, 5 min | $0.270 | $0.048 | **≈$0.318** |
| Telnyx-like EEA route, 3 min | $0.036 | $0.030 | **≈$0.066** |
| Telnyx-like EEA route, 5 min | $0.061 | $0.048 | **≈$0.109** |

Not included: one-time phone-verification SMS (one per new verified user, roughly $0.01–$0.46),
fixed monthly number rental and hosting, refunds/chargebacks, and any support cost.

**Cost drivers, in order:** telephony minutes (destination and provider) > payment fees >
VAT > AI/speech. An LLM token reduction matters far less than a telephony rate reduction.

---

## 5. Pack economics at the proposed prices

### 5.1 Net revenue per pack

Assumptions: tax-inclusive consumer prices, 20% illustrative VAT, Stripe standard card
1.5% + €0.25, Stripe Tax 0.5%, full pack used, no refunds/chargebacks, no verification SMS.

| Pack | Gross | VAT (20%) | Card + Stripe Tax | Net | **Net per call** |
|---|---:|---:|---:|---:|---:|
| 5 calls | €3.99 | €0.665 | €0.330 | €2.995 | **€0.599** |
| 10 calls | €6.99 | €1.165 | €0.390 | €5.435 | **€0.544** |
| 20 calls | €12.99 | €2.165 | €0.510 | €10.315 | **€0.516** |

At the ECB rate, that is **$0.641 / $0.582 / $0.552 per call**. The one-time verification SMS
(if each purchase is a new customer) would reduce the 5/10/20 pack by roughly
$0.03 total, i.e. about $0.006/$0.003/$0.0015 per call. At scale, the cost per transaction
matters; at a 5-pack it is material.

### 5.2 Margin under the three scenarios

`Multiple` = net revenue per call ÷ variable cost per call. Parentheses show markup and
gross margin. **5× cost (500% markup) is the stated target; 2× (100% markup) is the floor.**

| Call scenario | Cost/call | 5-pack | 10-pack | 20-pack |
|---|---:|---:|---:|---:|
| Twilio landline, 3 min | $0.096 | 6.71× (571% / 85.1%) | 6.09× (509% / 83.6%) | 5.77× (477% / 82.7%) |
| Twilio mobile, 3 min | $0.191 | 3.35× (235% / 70.2%) | 3.04× (204% / 67.1%) | 2.89× (189% / 65.3%) |
| Twilio landline, 5 min | $0.158 | 4.06× (306% / 75.3%) | 3.68× (268% / 72.8%) | 3.49× (249% / 71.4%) |
| Twilio mobile, 5 min | $0.318 | 2.02× (102% / 50.5%) | 1.83× (83% / 45.4%) | 1.74× (74% / 42.5%) |
| Telnyx-like, 3 min | $0.066 | 9.73× (873% / 89.7%) | 8.83× (783% / 88.7%) | 8.38× (738% / 88.1%) |
| Telnyx-like, 5 min | $0.109 | 5.90× (490% / 83.1%) | 5.36× (436% / 81.3%) | 5.08× (408% / 80.3%) |

### 5.3 Maximum allowable variable cost per call

Before fixed costs and one-time verification:

| Pack | Net/call (USD) | Max cost for 500% markup | Max cost for 100% markup |
|---|---:|---:|---:|
| 5 calls | $0.641 | **$0.107** | **$0.321** |
| 10 calls | $0.582 | **$0.097** | **$0.291** |
| 20 calls | $0.552 | **$0.092** | **$0.276** |

This is the clearest planning constraint: to claim a 500% markup, **the entire variable cost
of a call must stay under roughly $0.09–$0.11**. A 5-minute mobile call at Twilio's list
rate is $0.32, three times the ceiling. A 3-minute mobile call at $0.19 is profitable but
nowhere near the 5× target.

### 5.4 What the result means

- **VAT and payment fees are not rounding errors.** They take roughly 25% off a 5-pack
  before any call is made. Show prices tax-inclusive, model net-of-tax revenue, and use
  Stripe Tax or an equivalent process.
- **Larger packs currently earn less per call while costing the same per call.** The only
  volume benefit is a lower fixed card fee per call:
  €0.050 → €0.025 → €0.0125. That does not compensate for the drop from €0.80 → €0.70 → €0.65
  gross per call. Do not deepen volume discounts unless per-call cost falls.
- **Destination mix matters.** A practice landline is several times cheaper than a mobile
  number on Twilio. The product should measure the destination type; mobile-heavy markets
  need different pricing or a cheaper telephony provider.
- **Provider choice is the largest controllable lever.** The code already supports Twilio and
  Telnyx. The rate difference in this example is larger than every AI cost combined.
- **Call duration cap protects the floor.** The current agent cap is 5 minutes. At 5-minute
  mobile calls, the 10- and 20-pack fall below the 100% minimum markup. Either accept that
  the cap is a stress case and monitor averages, lower the included duration, or reprice.
- **Unused credits, breakage or expiry are not counted.** Do not use them to make the
  pricing case look better; they are also a consumer-law/accounting question.

---

## 6. Recommended pricing and margin position

1. **Use the proposed prices as the first paid catalogue:**
   - 5 calls — €3.99
   - 10 calls — €6.99
   - 20 calls — €12.99
   All three packs are in the initial catalogue, each with its confirmed expiry period
   (1/3/6 calendar months). Keep the catalogue server-driven and versioned so
   prices/currencies can change without a client release. Do not launch promotions or deeper
   volume discounts yet.
2. **Treat 500% markup as a stretch target.** At Twilio rates it is achievable at 3-minute
   landline, not at mobile or at the 5-minute cap. The realistic target range in this model
   is roughly 3–9× cost depending on market/provider/duration. Set a dashboard alert when
   cost per connected call exceeds the per-pack ceiling in §5.3.
3. **Run a Twilio vs Telnyx live cost comparison for each initial market** before setting
   prices. Use the actual destination rate deck, media-stream fees, number rental, taxes and
   currency conversion. The current adapter boundary makes this a configuration decision.
4. **Fix the credit rule now** (see §7). Without it, the same price can mean very different
   costs. Recommended: one credit per connected call; no-answer/system failures do not
   consume; bounded retries and duration caps.
5. **Measure before reprice:** average connected duration, landline vs mobile mix, no-answer
   and retry rates, LLM token usage (including repair turns), TTS mode, translation cost,
   refund/chargeback rate, payment-method mix, tax rate and FX. Re-evaluate after 50–100
   connected calls. The first real invoice, not this table, becomes the source of truth.
6. **Do not sell below the floor.** If the data shows cost per call approaching the floor,
   pause the affected pack/promotion, reduce included duration, switch provider or raise
   prices. A negative-contribution pack is worse than no pack.
7. **All three packs are confirmed for the initial catalogue.** Monitor the 20-pack
   especially closely (its per-call net revenue is lowest); use the cost ceilings and caps
   above to catch pressure and reprice if the data requires.

---

## 7. Payment, credits and pricing requirements

### 7.1 Credit definition (recommended decision)

- **1 call credit = 1 connected outbound call to 1 practice**, including AI conversation and
  the live transcript.
- **No-answer, busy, rejected/blocked-before-connect and system-failed attempts do not consume
  a credit**, subject to bounded retries. This aligns the user's cost with real usage.
- Calls that connect to an IVR/voicemail or to a human consume a credit; the UI must explain
  this. Consider a short grace policy for clearly failed connections after review.
- A request to "find any suitable practice" uses credits per connected practice called. The
  user sets a maximum number of practices or a maximum credit spend before the request is
  scheduled; the UI shows the rule and the remaining balance.
- The system enforces a hard per-call duration cap, retry/backoff limits, one active call per
  request and per-user/global spend caps. No unlimited calls.
- **Pack validity (confirmed):** 5 calls = 1 month, 10 calls = 3 months, 20 calls = 6
  months from successful purchase. Unused credits expire; model each purchase as a separate
  credit lot and consume the earliest-expiring lot first. The exact month-end/timezone
  semantics and consumer terms must be specified and tested. Do not count breakage in the
  margin table above until measured.

### 7.2 Payment flow

- **One-time call packs via Stripe Checkout**; no subscriptions/recurring billing initially.
- Reuse `stripe-go` and the existing Checkout/webhook adapter, but **decouple the old
  `Order.MarkPaid` payment gate** from the new call-request lifecycle. The old payment gate
  describes a single order; packs need their own purchase and credit ledger.
- Server-side, versioned **pricing catalogue** keyed by market, currency and pack. The UI
  renders the server's price; prices/pack sizes are never hardcoded in the client.
- Stripe Checkout supports cards, Apple Pay/Google Pay and local methods; capture the
  purchase for the authenticated user. No card data touches the Insteadly backend.
- **Webhook security and idempotency:** verify signatures, record the Stripe event/session,
  and grant credits exactly once. Replays must be no-ops.
- **Credit ledger:** append-only entries for grant, reserve, consume, release, refund and
  admin adjustment; derived balance; every call attempt links to its ledger entry. Use
  integer credits (not floating point).
- A call request requires sufficient credits; reserve on scheduling and consume on the
  defined connected-call event. Release on no-answer/system failure according to the rule.
- **Taxes:** use Stripe Tax or an equivalent to calculate VAT/sales tax per customer
  location; decide tax-inclusive display; store tax amounts; provide receipts/invoices.
- **Refunds/chargebacks:** implement the published policy (including unused-credit refunds
  where required), process Stripe refunds, revoke/reverse credits appropriately, and block
  repeated abuse. Stripe fees and chargeback fees reduce margin.
- **Currency/markets:** price and tax are market data. Initial catalogue may be EUR-only,
  but the architecture must allow local currency/tax and Stripe-supported methods. Handle
  FX and cross-border card fees.
- **Reconciliation:** reconcile Stripe balance/payouts, purchases, credits consumed and
  refunds against provider invoices. Finance needs a report, not only a UI.

### 7.3 Reporting for the margin target

Track, per pack and per market:

- gross and net revenue (after VAT, Stripe fees, refunds/chargebacks);
- connected calls sold/consumed, unused credits, average connected duration, landline/mobile
  destination mix, retry/no-answer rate;
- provider costs from actual usage: telephony minutes and fees, media streams, number rental,
  DeepSeek input/output/cache tokens, Giggy TTS characters and STT hours, translation tokens;
- contribution margin per call, per pack and per market, plus cost per successful booking;
- alert thresholds based on §5.3; a pack that falls below the floor is paused or repriced.

---

## 8. Open pricing decisions

- Confirm that 500% means **markup on variable cost** (6× cost / 83.3% gross margin) and
  100% means 2× cost (50% gross margin). If 500% was intended as gross margin, the target
  has to be restated.
- Pack validity boundary semantics, unused-credit refunds and unused-credit accounting.
- Viable telephony provider(s) for the initial markets after a rate/quality comparison.
- Whether prices differ by market and currency; initial local price points.
- Treatment of phone-verification SMS and fixed monthly costs in pricing.
- Whether a no-answer connection should consume a credit in edge cases (IVR/voicemail).
- Refund/chargeback policy and consumer terms; tax registration and seller of record.

---

## 9. Sources

All accessed 2026-12-18. Public rates and fee schedules can change; verify in the provider
console and on the final tax invoice.

- [Twilio Programmable Voice pricing — representative EEA market rates](https://www.twilio.com/en-us/voice/pricing/at)
- [Twilio Programmable Voice pricing — general](https://www.twilio.com/en-us/voice/pricing)
- [Telnyx Voice API pricing](https://telnyx.com/pricing/voice-api) and [Telnyx outbound rate deck API](https://api.telnyx.com/v2/pricing/products/elastic-sip-outbound)
- [DeepSeek Models & Pricing](https://api-docs.deepseek.com/quick_start/pricing/)
- [Giggy pricing](https://giggy.ai/pricing)
- [Stripe pricing — representative EEA market](https://stripe.com/at/pricing)
- [Stripe Tax pricing](https://stripe.com/tax/pricing)
- [ECB euro foreign exchange reference rates](https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml)
- [Google Cloud Identity Platform pricing (phone/SMS and MAU)](https://cloud.google.com/identity-platform/pricing)
