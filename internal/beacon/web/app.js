// Samples /api/version and draws one square per answer, so a visitor can watch traffic move
// between releases. It stops while the tab is hidden, so an idle tab costs the server nothing.
(() => {
  'use strict';
  const INTERVAL_MS = 250;
  const KEEP = 120; // squares shown: the last 30 seconds
  const strip = document.getElementById('strip');
  const tbody = document.querySelector('#counts tbody');
  const state = document.getElementById('state');
  const counts = new Map(); // version -> { hex, ok, errors }
  const accent = document.body.dataset.hex;
  if (accent) document.documentElement.style.setProperty('--accent', accent);

  function square(hex, failed, title) {
    const el = document.createElement('span');
    el.className = failed ? 'sq failed' : 'sq';
    el.style.backgroundColor = failed ? '' : hex;
    el.title = title;
    strip.append(el);
    while (strip.childElementCount > KEEP) strip.firstElementChild.remove();
  }

  function render() {
    const rows = [...counts.entries()].sort((a, b) => b[1].ok + b[1].errors - (a[1].ok + a[1].errors));
    tbody.replaceChildren(...rows.map(([version, c]) => {
      const tr = document.createElement('tr');
      const name = document.createElement('td');
      const dot = document.createElement('span');
      dot.className = 'dot';
      dot.style.backgroundColor = c.hex || '#9ca3af';
      name.append(dot, version);
      const ok = document.createElement('td');
      ok.textContent = String(c.ok);
      const errors = document.createElement('td');
      errors.textContent = String(c.errors);
      tr.append(name, ok, errors);
      return tr;
    }));
  }

  function count(version, hex, failed) {
    const c = counts.get(version) || { hex, ok: 0, errors: 0 };
    if (hex) c.hex = hex;
    if (failed) c.errors += 1; else c.ok += 1;
    counts.set(version, c);
  }

  async function sample() {
    if (document.hidden) { state.textContent = 'Paused while this tab is hidden.'; return; }
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), 2000);
    try {
      const res = await fetch('/api/version', { cache: 'no-store', signal: ctrl.signal });
      const version = res.headers.get('X-Beacon-Version') || 'unknown';
      if (res.ok) {
        const body = await res.json();
        count(body.version, body.hex, false);
        square(body.hex, false, `${body.version} from ${body.pod}`);
      } else {
        count(version, null, true);
        square(null, true, `${version}: HTTP ${res.status}`);
      }
      state.textContent = 'Sampling.';
    } catch {
      count('no answer', null, true);
      square(null, true, 'no answer');
      state.textContent = 'A request got no answer.';
    } finally {
      clearTimeout(timer);
      render();
    }
  }

  setInterval(sample, INTERVAL_MS);
})();
