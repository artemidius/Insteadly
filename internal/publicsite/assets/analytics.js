/* Insteadly public analytics facade. No network request is made by this file until a
 * configured GA4 adapter is explicitly enabled after consent. The allowlist is versioned
 * data; unknown events and properties are dropped. */
(function (global) {
  'use strict';

  var ALLOWLIST_VERSION = '2026-12-18.2';
  var ALLOWED = {
    page_view: ['page_id', 'path', 'locale'],
    language_changed: ['from', 'to'],
    pricing_viewed: ['locale', 'catalogue_version'],
    cta_clicked: ['cta_id', 'locale'],
    signup_completed: ['locale', 'method'],
    phone_verified: ['locale']
  };
  // Values that would turn a narrow event into free text or an identifier are rejected.
  var ENUMS = {
    signup_completed: {
      method: ['password', 'google', 'apple', 'phone']
    }
  };

  function filterEvent(name, props) {
    if (typeof name !== 'string' || !Object.prototype.hasOwnProperty.call(ALLOWED, name)) {
      return null;
    }
    var allowed = ALLOWED[name];
    var clean = {};
    if (props && typeof props === 'object') {
      for (var i = 0; i < allowed.length; i += 1) {
        var key = allowed[i];
        if (Object.prototype.hasOwnProperty.call(props, key)) {
          var value = props[key];
          if (typeof value === 'string' || typeof value === 'number') {
            if (ENUMS[name] && ENUMS[name][key] && ENUMS[name][key].indexOf(value) === -1) {
              if (key === 'method') { return null; }
              continue;
            }
            clean[key] = value;
          }
        }
      }
    }
    return { name: name, params: clean };
  }

  function noopAdapter() {
    return { track: function () {} };
  }

  function ga4Adapter(measurementId) {
    if (typeof measurementId !== 'string' || measurementId === '') {
      return noopAdapter();
    }
    var loaded = false;
    function load() {
      if (loaded) { return; }
      loaded = true;
      global.dataLayer = global.dataLayer || [];
      global.gtag = function () { global.dataLayer.push(arguments); };
      global.gtag('js', new Date());
      global.gtag('config', measurementId, { send_page_view: false });
      var script = global.document.createElement('script');
      script.async = true;
      script.src = 'https://www.googletagmanager.com/gtag/js?id=' + encodeURIComponent(measurementId);
      global.document.head.appendChild(script);
    }
    return {
      track: function (event) {
        if (!event) { return; }
        load();
        global.gtag('event', event.name, event.params);
      },
      disable: function () {
        global['ga-disable-' + measurementId] = true;
      }
    };
  }

  function createAnalytics(config) {
    var provider = config && config.provider;
    var adapter = provider === 'ga4' ? ga4Adapter(config.measurementId) : noopAdapter();
    var enabled = false;
    return {
      setConsent: function (accepted) {
        enabled = accepted === true;
        if (!enabled && typeof adapter.disable === 'function') {
          adapter.disable();
        }
      },
      track: function (name, props) {
        if (!enabled) { return null; }
        var event = filterEvent(name, props);
        if (!event) { return null; }
        adapter.track(event);
        return event;
      },
      filterEvent: filterEvent
    };
  }

  global.InsteadlyAnalytics = {
    allowlistVersion: ALLOWLIST_VERSION,
    allowedEvents: Object.keys(ALLOWED),
    filterEvent: filterEvent,
    create: createAnalytics
  };
})(typeof window !== 'undefined' ? window : this);
