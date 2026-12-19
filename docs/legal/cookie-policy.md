# Insteadly Cookie Policy

**Status:** production draft v1.0 for counsel review — not yet published. The final
cookie inventory must match the deployed production site and the GA4 decision. Last
updated: 19 December 2026.

This Cookie Policy explains how **Insteadly S.r.l.**, Via Campania 38A, 80017 Melito di
Napoli (NA), Italy (“Insteadly”, “we”) uses cookies and similar browser storage on
https://insteadly.org. It should be read with our [Privacy Policy](privacy-policy.md).

## 1. What are cookies and local storage?

Cookies are small text files stored by your browser. Similar technologies include local
storage, session storage and IndexedDB. They can be strictly necessary for a site to work,
remember your preferences or measure how the site is used.

## 2. Your choice and cookie settings

You can accept or reject optional analytics using **Cookie settings** in the footer. The
choice is stored in your browser in local storage:
`insteadly.consent.v1` contains the consent version and your analytics choice. That choice
is not sent to our server as a separate identifier. It is used locally to decide whether to
load optional analytics.

Strictly necessary storage is used to provide the Service you request (for example, keeping
you signed in). It does not require consent.

You can change or withdraw your choice at any time using Cookie settings, by clearing site
data in your browser or by using your browser's cookie controls. Clearing the choice may
cause the cookie dialog to appear again. Withdrawing consent affects future processing and
does not affect processing already carried out.

## 3. Storage and cookies used by the current Service

| Name / storage | Type | Purpose | Duration |
|---|---|---|---|
| `insteadly_session` | Cookie, strictly necessary | Authenticates your account session after sign-in; security and account access. Set with `HttpOnly`, `Secure` on HTTPS and `SameSite=Lax`. | Current default session is 24 hours or until sign-out; may be shorter in production configuration |
| `insteadly.consent.v1` | Local storage, necessary preference | Stores your cookie/analytics choice and consent version | Until you clear it or the consent version changes |
| `insteadly.locale.v1` | Local storage, necessary preference | Remembers your selected site language | Until you clear it |
| Firebase Authentication browser storage (for example `firebase:authUser:*` in local storage/IndexedDB as used by the Firebase SDK) | Browser storage, strictly necessary | Keeps you signed in and supports Firebase email/password, Google, Apple and phone authentication | According to Firebase SDK/session settings; removed on sign-out or cleared by you |
| `_ga`, `_ga_<container-id>` | Optional analytics cookies, only if GA4 is enabled and you accept | Google Analytics 4 measures aggregate site usage (pages, referrers, device/browser basics) | GA4 cookie lifetimes as configured; we will publish the final configured duration and property ID before enabling analytics |
| Google Analytics 4 storage | Optional analytics | Collects aggregate usage data without health information | As configured; only after analytics acceptance |

The public marketing pages do not set an application cookie by default. The application
session cookie is set when you sign in. Our current deployed configuration has optional
analytics **off**; when it is enabled, it must load only after you accept and the cookie
policy must identify the final GA4 property and cookie durations.

We do **not** use advertising, social-media or cross-site advertising cookies. We do not
put health information, transcript text, phone numbers or account identifiers in analytics
URLs or event properties.

## 4. Analytics

Optional analytics is used to understand aggregate public-site and app usage, such as page
views and conversion events, and to improve the Service. Where analytics is enabled it
will be Google Analytics 4, subject to your consent and the final privacy review. We do not
sell data and do not use analytics for health-related advertising or profiling. We will
not use optional analytics before you accept.

The public site's cookie settings and the app's consent choice must be consistent. If you
reject optional analytics, the analytics script should not load. If you later withdraw your
choice, we stop future optional analytics and remove or stop using the relevant analytics
storage as required.

## 5. Managing cookies

- Use **Cookie settings** in the footer to change your choice.
- Clear or block cookies/local storage in your browser settings. Blocking strictly
  necessary storage can prevent you from signing in or using the app.
- Use a private browsing window to limit persistence.
- If you use a browser that sends a Global Privacy Control signal, we will honour it where
  required by applicable law; confirm the production implementation before launch.

## 6. Providers

The current providers are listed on the [Subprocessors](subprocessors.md) page. Google
Firebase may process authentication data; Google Analytics (if enabled and accepted) may
process device/browser and usage data; Stripe may process payment-related browser data on
Stripe's hosted checkout pages. Hosting is provided by Hetzner Online GmbH. Transfers and
safeguards are described in the Privacy Policy.

## 7. Changes and contact

We may update this policy when our cookies or providers change. The current version is
always published on this page. Questions or requests: **contact@insteadly.org**.

**Insteadly S.r.l.**
Via Campania 38A, 80017 Melito di Napoli (NA), Italy
