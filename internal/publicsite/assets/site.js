/* Progressive enhancement only: the public site is fully readable without JavaScript.
 * Consent is stored locally as a versioned preference, never sent to a server. */
(function (global) {
  'use strict';

  var CONSENT_KEY = 'insteadly.consent.v1';
  var CONSENT_VERSION = 1;

  function readConfig() {
    var node = global.document.getElementById('insteadly-site-config');
    if (!node) { return { analytics: { provider: 'off' } }; }
    try { return JSON.parse(node.textContent || '{}'); } catch (e) { return { analytics: { provider: 'off' } }; }
  }

  function readConsent() {
    try {
      var raw = global.localStorage.getItem(CONSENT_KEY);
      if (!raw) { return null; }
      var parsed = JSON.parse(raw);
      if (!parsed || parsed.version !== CONSENT_VERSION) { return null; }
      return parsed.analytics === 'accepted' ? 'accepted' : 'rejected';
    } catch (e) { return null; }
  }

  function writeConsent(value) {
    try {
      global.localStorage.setItem(CONSENT_KEY, JSON.stringify({ version: CONSENT_VERSION, analytics: value }));
    } catch (e) { /* storage may be unavailable; fail closed (no analytics) */ }
  }

  var config = readConfig();
  var provider = config.analytics && config.analytics.provider === 'ga4' ? 'ga4' : 'off';
  var analytics = global.InsteadlyAnalytics
    ? global.InsteadlyAnalytics.create({ provider: provider, measurementId: config.analytics && config.analytics.measurementId })
    : { setConsent: function () {}, track: function () { return null; } };

  var consent = readConsent();
  if (consent === 'accepted' && provider === 'ga4') {
    analytics.setConsent(true);
  }

  function trackPageView() {
    analytics.track('page_view', {
      page_id: config.pageId || '',
      path: config.pagePath || global.location.pathname,
      locale: config.locale || ''
    });
    if (config.pageId === 'pricing') {
      analytics.track('pricing_viewed', {
        locale: config.locale || '',
        catalogue_version: config.catalogueVersion || ''
      });
    }
  }

  function openDialog(opener) {
    var dialog = global.document.getElementById('consent-dialog');
    if (!dialog) { return; }
    dialog.dataset.openerId = opener && opener.id ? opener.id : '';
    if (typeof dialog.showModal === 'function') {
      dialog.showModal();
    } else {
      dialog.setAttribute('open', '');
    }
    var first = dialog.querySelector('button');
    if (first) { first.focus(); }
  }

  function closeDialog() {
    var dialog = global.document.getElementById('consent-dialog');
    if (!dialog) { return; }
    if (typeof dialog.close === 'function') { dialog.close(); } else { dialog.removeAttribute('open'); }
    var opener = dialog.dataset.openerId ? global.document.getElementById(dialog.dataset.openerId) : null;
    if (opener) { opener.focus(); }
  }

  function applyChoice(choice) {
    consent = choice;
    writeConsent(choice);
    var accepted = choice === 'accepted';
    analytics.setConsent(accepted);
    var status = global.document.getElementById('consent-status');
    var message = global.document.getElementById('consent-message');
    if (status && message) {
      status.textContent = accepted ? message.dataset.accepted : message.dataset.rejected;
    }
    if (accepted) { trackPageView(); }
    closeDialog();
  }

  function init() {
    var settingsButtons = global.document.querySelectorAll('[data-consent-open]');
    for (var i = 0; i < settingsButtons.length; i += 1) {
      settingsButtons[i].addEventListener('click', function (event) {
        event.preventDefault();
        openDialog(event.currentTarget);
      });
    }
    var accept = global.document.getElementById('consent-accept');
    var reject = global.document.getElementById('consent-reject');
    var close = global.document.getElementById('consent-close');
    if (accept) { accept.addEventListener('click', function () { applyChoice('accepted'); }); }
    if (reject) { reject.addEventListener('click', function () { applyChoice('rejected'); }); }
    if (close) { close.addEventListener('click', closeDialog); }

    if (config.analytics && config.analytics.provider === 'ga4' && consent === null) {
      openDialog(null);
    }
    if (consent === 'accepted') {
      trackPageView();
    }

    var ctaLinks = global.document.querySelectorAll('[data-cta-id]');
    for (var j = 0; j < ctaLinks.length; j += 1) {
      ctaLinks[j].addEventListener('click', function (event) {
        analytics.track('cta_clicked', { cta_id: event.currentTarget.getAttribute('data-cta-id'), locale: config.locale || '' });
      });
    }
  }

  if (global.document.readyState === 'loading') {
    global.document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
})(window);
