/* Brain-Agent: runs inside opencode's interface when the app window shows it in its frame
   (chat_proxy.go adds it to every page). It tells the window which session is open and opens
   the one the window's list asks for, without loading the page anew. */
(function () {
  'use strict';
  var PARENT = '{{PARENT}}';
  if (window.parent === window) return;
  var key = btoa(location.origin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

  function post(msg) { try { window.parent.postMessage(msg, PARENT); } catch (e) { /* window gone */ } }
  function current() {
    var m = location.pathname.match(/\/session\/([^/]+)\/?$/);
    return m ? decodeURIComponent(m[1]) : '';
  }
  var last = null;
  function report() {
    var now = location.pathname;
    if (now === last) return;
    last = now;
    post({ brain: 'route', session: current(), path: now });
  }
  ['pushState', 'replaceState'].forEach(function (name) {
    var original = history[name];
    history[name] = function () {
      var result = original.apply(this, arguments);
      setTimeout(report, 0);
      return result;
    };
  });
  window.addEventListener('popstate', function () { setTimeout(report, 0); });

  function focusComposer(tries) {
    var box = document.querySelector('[data-component="composer"] [contenteditable="true"], [data-component="composer"] textarea, [contenteditable="true"]');
    if (box) { box.focus(); return; }
    if ((tries || 0) < 20) setTimeout(function () { focusComposer((tries || 0) + 1); }, 100);
  }

  window.addEventListener('message', function (ev) {
    if (ev.origin !== PARENT || !ev.data || typeof ev.data.brain !== 'string') return;
    // Light or dark as chosen in the app: opencode follows a change of its stored scheme.
    if (ev.data.brain === 'scheme' && /^(system|light|dark)$/.test(ev.data.scheme)) {
      try {
        if (localStorage.getItem('opencode-color-scheme') !== ev.data.scheme) {
          localStorage.setItem('opencode-color-scheme', ev.data.scheme);
          window.dispatchEvent(new StorageEvent('storage', { key: 'opencode-color-scheme', newValue: ev.data.scheme, storageArea: localStorage }));
        }
      } catch (e) { /* no storage */ }
      return;
    }
    if (ev.data.brain === 'open' && ev.data.session) {
      var path = '/server/' + key + '/session/' + encodeURIComponent(ev.data.session);
      if (location.pathname !== path) {
        history.pushState(null, '', path);
        window.dispatchEvent(new PopStateEvent('popstate'));
      }
      if (ev.data.focus) focusComposer();
    }
  });

  function ready() { report(); post({ brain: 'ready' }); }
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', ready);
  else ready();
})();
