'use strict';

// Before and after on the screen itself: the color profile that Easy Calibrate
// made is switched off and on again in Windows (internal/hdr/compare.go), with
// something to look at meanwhile. Closing this, in whatever way, always leaves
// the correction on. Uses the helpers in app.js.

// compareButton is for a correction that is in use. Only the computer itself
// can switch it. what is { display, name, sdr, demo }.
const compareButton = (what, cls = 'secondary') => (state.local ? [button('See before and after', cls, () => openCompare(what))] : []);

function compareScene() {
  const gray = (v) => `rgb(${v},${v},${v})`;
  const strip = (cls, colors) => el('div', { class: cls }, ...colors.map((c) => el('div', { style: 'background:' + c })));
  const svg = (name, attrs, ...kids) => {
    const e = document.createElementNS('http://www.w3.org/2000/svg', name);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
    e.append(...kids);
    return e;
  };
  // Shaded balls: soft changes from light to dark, where a tint shows most.
  const balls = [[200, 200, 200], [224, 172, 138], [122, 78, 56], [196, 52, 48], [66, 138, 72], [48, 84, 176]];
  const tone = (c, k) => `rgb(${c.map((v) => Math.round(v * k)).join(',')})`;
  const defs = svg('defs', {}, ...balls.map((c, i) => svg('radialGradient', { id: 'ball' + i, cx: 0.36, cy: 0.3, r: 0.75 },
    svg('stop', { offset: 0, 'stop-color': `rgb(${c.map((v) => Math.round(v + (255 - v) * 0.55)).join(',')})` }),
    svg('stop', { offset: 0.35, 'stop-color': tone(c, 1) }), svg('stop', { offset: 1, 'stop-color': tone(c, 0.12) }))),
  svg('linearGradient', { id: 'ball-wall', x1: 0, y1: 0, x2: 0, y2: 1 }, svg('stop', { offset: 0, 'stop-color': gray(150) }), svg('stop', { offset: 1, 'stop-color': gray(70) })));
  const picture = svg('svg', { viewBox: '0 0 1200 300', preserveAspectRatio: 'xMidYMid slice' }, defs,
    svg('rect', { width: 1200, height: 300, fill: 'url(#ball-wall)' }),
    ...balls.map((_, i) => svg('circle', { cx: 120 + 192 * i, cy: 150, r: 82, fill: `url(#ball${i})` })));
  return el('div', { class: 'compare-scene', role: 'img', 'aria-label': 'Grays from black to white, a smooth gray blend, and colored balls' },
    strip('steps', [0, 26, 51, 77, 102, 128, 153, 179, 204, 230, 255].map(gray)),
    el('div', { class: 'blend' }), picture,
    strip('steps', ['#735244', '#c29682', '#627a9d', '#576c43', '#8580b1', '#67bdaa', '#d67e2c', '#e7c71f', '#af363c', '#469449', '#383d96']));
}

function openCompare({ display, name, sdr, demo }) {
  let on = true; // what is on the screen now
  let want = true, working = null, url = '', closed = false, limit = 0;
  const body = (before) => ({ display, sdr: !!sdr, demo: !!demo, before });
  const says = el('p', { class: 'compare-says', role: 'status' }), error = el('p', { class: 'error', role: 'alert' });
  error.hidden = true;
  const before = button('Before', 'secondary', () => go(false)), after = button('After', 'secondary', () => go(true));
  const show = () => {
    for (const [b, v] of [[before, false], [after, true]]) b.setAttribute('aria-pressed', String(want === v));
    says.textContent = on !== want ? (want ? 'Switching the correction on…' : 'Switching the correction off…')
      : on ? 'After: the correction is on.' : 'Before: no correction.';
  };
  // One switch at a time, and the last one asked for wins.
  const work = async () => {
    while (on !== want) {
      const to = want;
      try {
        await api('POST', '/api/hdr/compare', body(!to));
        on = to;
        clearTimeout(limit); // the server does the same by itself
        if (!on) limit = setTimeout(() => go(true), 5 * 60 * 1000);
      } catch (e) {
        error.hidden = false;
        error.textContent = e.message;
        if (to) { on = true; break; } // it said what to do; don't try forever
        want = true; // the server puts it back, and this makes sure
        on = false;
      }
      show();
    }
    show();
  };
  const go = (to) => {
    if (closed) return working;
    want = to;
    error.hidden = true;
    show();
    working = working || work().finally(() => { working = null; });
    return working;
  };

  const scene = el('div', { class: 'compare-view' }, compareScene());
  const file = el('input', { type: 'file', accept: 'image/*', id: 'compare-file' });
  file.addEventListener('change', () => {
    if (!file.files[0]) return;
    if (url) URL.revokeObjectURL(url);
    url = URL.createObjectURL(file.files[0]);
    const img = el('img', { src: url, alt: 'Your picture' });
    img.addEventListener('error', () => { error.hidden = false; error.textContent = "The browser can't show that file. Try a JPEG or PNG."; scene.replaceChildren(compareScene()); });
    scene.replaceChildren(img);
  });
  const done = button('Done', 'primary', () => dialog.close());
  const heading = el('h2', { id: 'compare-title', text: `Before and after: ${name}` });
  const dialog = el('dialog', { id: 'compare', 'aria-labelledby': 'compare-title' }, scene,
    el('div', { class: 'compare-bar' }, heading, error,
      el('div', { class: 'adjust-row' }, el('div', { class: 'compare-switch', role: 'group', 'aria-label': 'What to show' }, before, after), says, done),
      el('p', { class: 'hint', text: (demo ? "This is the demo, so your screen doesn't really change. " : 'This changes the whole screen, so you can look at other windows too. It may go dark for a few seconds each time. ')
        + 'The left and right arrow keys switch as well. The correction comes back when you close this, or by itself after 5 minutes.' }),
      el('label', { class: 'compare-own' }, 'Use a picture of your own ', file)));

  dialog.addEventListener('keydown', (ev) => {
    if (ev.target === file || (ev.key !== 'ArrowLeft' && ev.key !== 'ArrowRight')) return;
    ev.preventDefault();
    go(ev.key === 'ArrowRight');
  });
  // The page is going away: this request still gets out.
  const leave = () => { if (!on || !want || working) navigator.sendBeacon('/api/hdr/compare', JSON.stringify(body(false))); };
  const back = () => dialog.close(); // the browser's Back button
  window.addEventListener('pagehide', leave);
  window.addEventListener('hashchange', back);
  dialog.addEventListener('close', async () => {
    const wasOn = on && !working;
    closed = true;
    clearTimeout(limit);
    want = true;
    window.removeEventListener('hashchange', back);
    dialog.remove();
    if (url) URL.revokeObjectURL(url);
    if (!wasOn) {
      // Not after the other request: the server cuts that one short.
      try { await api('POST', '/api/hdr/compare', body(false)); } catch (e) { showError(e); window.scrollTo(0, 0); }
    }
    window.removeEventListener('pagehide', leave);
  });
  document.body.append(dialog);
  show();
  dialog.showModal();
  before.focus();
}
