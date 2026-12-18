'use strict';

const $ = (id) => document.getElementById(id);
const CONTROLS = ['Red Gain', 'Green Gain', 'Blue Gain', 'Red Offset', 'Green Offset', 'Blue Offset'];
let state = null;
let busy = false;
let pollTimer = null;

function el(tag, attrs = {}, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (k === 'class') e.className = v;
    else if (k === 'text') e.textContent = v;
    else e.setAttribute(k, v);
  }
  for (const k of kids) e.append(k instanceof Node ? k : document.createTextNode(String(k)));
  return e;
}

async function api(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || res.statusText);
  return data;
}

function showError(err) {
  const box = $('error');
  if (!err) { box.hidden = true; box.textContent = ''; return; }
  box.hidden = false;
  box.textContent = err.message || String(err);
}

function fmt(v, d = 1) { return (v === undefined || v === null || Number.isNaN(v)) ? '–' : Number(v).toFixed(d); }
function deClass(de, pass) { return de < pass ? 'good' : de < pass * 1.7 ? 'warn' : 'bad'; }

async function refresh() {
  try {
    state = await api('GET', '/api/state');
    render();
  } catch (e) {
    showError(e);
  }
}

function render() {
  $('version').textContent = 'Easy Calibrate ' + state.version;
  const s = state.session;
  $('setup').hidden = !!s;
  $('guided').hidden = !s;
  if (!s) {
    $('badge').textContent = '';
    renderSetup();
  } else {
    const su = s.setup;
    $('badge').textContent = [su.tv, su.pictureMode, su.format.toUpperCase()].filter(Boolean).join(' · ');
    renderStep();
    renderLog();
  }
  renderJob();
}

// ---------- Setup ----------

let setupInit = false;
function renderSetup() {
  const f = $('setup-form');
  if (!setupInit) {
    setupInit = true;
    const grid = $('controls-grid');
    for (const c of CONTROLS) {
      grid.append(el('label', {}, c, el('input', { type: 'number', step: '1', value: '0', 'data-control': c })));
    }
    f.patternDir.value = state.defaults.patternDir || '';
    f.meterMode.value = state.defaults.spotreadMode || 'session';
    if (!state.local) {
      for (const n of ['spotreadPath', 'correction', 'patternDir']) {
        f[n].disabled = true;
        f[n].placeholder = 'set this on the computer running Easy Calibrate';
      }
      $('make-patterns').disabled = true;
    }
    f.addEventListener('change', updateSetupVisibility);
    updateSetupVisibility();
  }
  const sp = state.tools.spotread;
  $('spotread-found').textContent = sp
    ? 'Found ArgyllCMS spotread at ' + sp
    : 'ArgyllCMS spotread was not found. Install ArgyllCMS from argyllcms.com, or set its path under Meter options.';
}

function updateSetupVisibility() {
  const f = $('setup-form');
  $('spotread-opts').hidden = f.meterKind.value !== 'spotread';
  $('gamma-row').hidden = f.format.value !== 'sdr';
}

function meterRequest() {
  const f = $('setup-form');
  return {
    kind: f.meterKind.value,
    path: f.spotreadPath.value.trim(),
    displayType: f.displayType.value.trim(),
    correction: f.correction.value.trim(),
    mode: f.meterMode.value,
  };
}

function setupRequest() {
  const f = $('setup-form');
  const settings = {};
  for (const line of f.settings.value.split('\n')) {
    const i = line.indexOf(':');
    if (i > 0) settings[line.slice(0, i).trim()] = line.slice(i + 1).trim();
  }
  const controls = {};
  for (const inp of document.querySelectorAll('[data-control]')) controls[inp.dataset.control] = Number(inp.value) || 0;
  return {
    tv: f.tv.value.trim(),
    input: f.input.value.trim(),
    pictureMode: f.pictureMode.value.trim(),
    format: f.format.value,
    preset: f.preset.value.trim(),
    settings,
    controls,
    level: f.level.value,
    passDE: Number(f.passDE.value) || 3,
    sdrGamma: f.sdrGamma.value,
    step: Number(f.step.value) || 10,
    gainLevel: Number(f.gainLevel.value) || 80,
    offsetLevel: Number(f.offsetLevel.value) || 20,
    beforeSweep: f.beforeSweep.checked,
  };
}

$('setup-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  showError(null);
  try {
    await api('POST', '/api/session', { setup: setupRequest(), meter: meterRequest() });
    await refresh();
    window.scrollTo(0, 0);
  } catch (e) { showError(e); }
});

$('test-meter').addEventListener('click', async () => {
  const out = $('test-result');
  out.textContent = 'Reading… put the meter on a bright part of the screen.';
  $('test-meter').disabled = true;
  try {
    const r = await api('POST', '/api/meter/test', meterRequest());
    const xyz = r.reading.xyz;
    const sum = xyz.X + xyz.Y + xyz.Z;
    out.textContent = `OK: ${fmt(xyz.Y, 2)} nits, x ${fmt(xyz.X / sum, 4)}, y ${fmt(xyz.Y / sum, 4)}`;
  } catch (e) {
    out.textContent = '';
    showError(e);
  } finally {
    $('test-meter').disabled = false;
  }
});

$('make-patterns').addEventListener('click', async () => {
  const f = $('setup-form');
  showError(null);
  try {
    await api('POST', '/api/patterns', {
      outDir: f.patternDir.value.trim(),
      format: f.format.value,
      step: Number(f.step.value),
      window: Number(f.window.value),
      minutes: Number(f.minutes.value),
    });
    await refresh();
  } catch (e) { showError(e); }
});

$('cancel-patterns').addEventListener('click', () => api('POST', '/api/patterns/cancel').then(refresh, showError));

function renderJob() {
  const j = state.job;
  const box = $('job');
  $('cancel-patterns').hidden = !(j && j.running);
  if (!j) { box.textContent = state.tools.ffmpeg ? '' : 'ffmpeg (with libx265) is needed to make pattern files and was not found.'; return; }
  if (j.running) {
    box.textContent = `Making files… ${j.progress.done} of ${j.progress.total || '?'} ${j.progress.file ? '(' + j.progress.file + ')' : ''}`;
    schedulePoll(1500);
  } else if (j.error) {
    box.textContent = 'Pattern files failed: ' + j.error;
  } else if (j.done) {
    box.textContent = `Done: ${j.progress.total} files in ${j.outDir}. Copy that folder to a USB stick.`;
  }
}

function schedulePoll(ms) {
  clearTimeout(pollTimer);
  pollTimer = setTimeout(refresh, ms);
}

// ---------- Guided steps ----------

function renderStep() {
  const st = state.step;
  const s = state.session;
  $('step-title').textContent = st.title || '';
  $('step-progress').textContent = st.progress || '';
  $('step-progress').hidden = !st.progress;
  $('step-file').textContent = st.patch && st.kind !== 'done' ? '▶ ' + st.patch.file : '';
  $('step-message').textContent = st.message || '';
  $('read-row').hidden = st.kind !== 'read';
  $('read').disabled = busy;
  $('read').textContent = busy ? 'Reading…' : 'Read';

  const last = lastReading(s, st);
  const ev = st.eval || (last && last.eval);
  $('eval').hidden = !ev || st.kind === 'done';
  if (ev) renderEval(ev, s.setup.passDE);

  const sg = st.suggestion;
  $('suggestion').hidden = st.kind !== 'adjust' || !sg;
  if (st.kind === 'adjust' && sg) {
    $('suggest-text').textContent = sg.text;
    $('suggest-why').textContent = sg.why;
    const sel = $('adj-control');
    if (sel.dataset.for !== sg.control + sg.to) {
      sel.replaceChildren(...CONTROLS.map((c) => el('option', { value: c, text: c })));
      sel.value = sg.control;
      $('adj-value').value = sg.to;
      sel.dataset.for = sg.control + sg.to;
    }
  }

  const stops = Object.entries(state.stopText || {}).map(([k, v]) => `${k.replace('/', ' round ')}: ${v}`);
  $('stops').textContent = stops.join('  ');

  $('report').hidden = st.kind !== 'done';
  if (st.kind === 'done') loadReport();
  $('session-path').textContent = 'Saved after every step to ' + (s ? (s.id + '.json in your sessions folder') : '');
}

function lastReading(s, st) {
  if (!s || !s.readings) return null;
  for (let i = s.readings.length - 1; i >= 0; i--) {
    const r = s.readings[i];
    if (r.phase === st.phase && r.cycle === st.cycle) return r;
  }
  return null;
}

function renderEval(ev, pass) {
  const de = $('eval-de');
  de.textContent = fmt(ev.de);
  de.className = deClass(ev.de, pass);
  const bars = $('bars');
  bars.replaceChildren();
  const span = 10; // ±10 % shown
  for (const [name, v, color] of [['Red', ev.balance.R, 'var(--r)'], ['Green', ev.balance.G, 'var(--g)'], ['Blue', ev.balance.B, 'var(--b)']]) {
    const pos = Math.max(0, Math.min(100, 50 + (v - 100) / span * 50));
    const track = el('div', { class: 'track' },
      el('div', { class: 'zone', style: 'left:45%;width:10%' }),
      el('div', { class: 'mid' }),
      el('div', { class: 'dot', style: `left:${pos}%;background:${color}` }));
    bars.append(el('div', { class: 'bar' }, el('span', { text: name }), track, el('span', { text: fmt(v) + ' %' })));
  }
  const lum = ev.targetY > 0 ? `, target ${fmt(ev.targetY, 2)} (${ev.lumErrPct >= 0 ? '+' : ''}${fmt(ev.lumErrPct)} %)` : '';
  $('eval-detail').textContent = `${fmt(ev.y, 2)} nits${lum} · ${Math.round(ev.cct)} K · x ${fmt(ev.x, 4)} y ${fmt(ev.yc, 4)}`;
}

$('read').addEventListener('click', async () => {
  if (busy) return;
  busy = true;
  showError(null);
  renderStep();
  try {
    await api('POST', '/api/read', { level: state.step.patch ? state.step.patch.level : undefined });
  } catch (e) { showError(e); }
  busy = false;
  await refresh();
});

$('adj-save').addEventListener('click', async () => {
  const st = state.step;
  const control = $('adj-control').value;
  const value = Number($('adj-value').value);
  const suggested = st.suggestion && control === st.suggestion.control && value === st.suggestion.to;
  try {
    await api('POST', '/api/adjust', { control, value, suggested });
    await refresh();
  } catch (e) { showError(e); }
});

$('free-save').addEventListener('click', async () => {
  const control = $('free-control').value.trim();
  const value = Number($('free-value').value);
  if (!control) return;
  try {
    await api('POST', '/api/adjust', { control, value, suggested: false });
    $('free-control').value = '';
    $('free-value').value = '';
    await refresh();
  } catch (e) { showError(e); }
});

$('end').addEventListener('click', async () => {
  try {
    await api('POST', '/api/session/close');
    setupInit = false;
    await refresh();
  } catch (e) { showError(e); }
});

function renderLog() {
  const s = state.session;
  const items = [];
  for (const r of s.readings || []) {
    items.push({ t: r.time, node: el('li', {}, el('b', { text: `${r.level}% gray` }), ` read in ${r.phase}: error ${fmt(r.eval.de)}, ${fmt(r.xyz.Y, 2)} nits`) });
  }
  for (const a of s.adjustments || []) {
    items.push({ t: a.time, node: el('li', {}, el('b', { text: a.control }), ` ${a.before} → ${a.after}${a.suggested ? ' (as suggested)' : ''}`) });
  }
  items.sort((a, b) => (a.t < b.t ? 1 : -1));
  $('log').replaceChildren(...items.slice(0, 60).map((i) => i.node));
}

// ---------- Report ----------

let reportFor = '';
async function loadReport() {
  const s = state.session;
  const key = s.id + ':' + s.readings.length;
  if (reportFor === key) return;
  reportFor = key;
  try {
    renderReport(await api('GET', '/api/report'));
  } catch (e) { showError(e); }
}

function renderReport(rep) {
  const box = $('report');
  box.replaceChildren();
  const card = el('div', { class: 'card' }, el('h3', { text: 'Before and after' }));
  const sum = el('div', { class: 'summary' });
  for (const [label, sm] of [['Before', rep.before], ['After', rep.after]]) {
    if (!sm) continue;
    sum.append(el('div', {},
      el('span', { class: 'hint', text: label }),
      el('b', { class: deClass(sm.avgDE, rep.passDE), text: fmt(sm.avgDE) }),
      el('span', { class: 'hint', text: `average error · worst ${fmt(sm.maxDE)} · ${sm.passed} of ${sm.count} steps under ${fmt(rep.passDE)}` })));
  }
  card.append(sum, chart(rep));

  const table = el('table', {}, el('tr', {},
    ...['Step', 'Error before', 'Error after', 'Color temp', 'Nits', 'Target', 'Luminance'].map((h) => el('th', { text: h }))));
  for (const r of rep.rows) {
    const a = r.after || r.before;
    table.append(el('tr', {},
      el('td', { text: r.name + (r.scored ? '' : ' (not scored)') }),
      el('td', { class: r.scored && r.before ? deClass(r.before.de, rep.passDE) : '', text: r.scored && r.before ? fmt(r.before.de) : '–' }),
      el('td', { class: r.scored && r.after ? deClass(r.after.de, rep.passDE) : '', text: r.scored && r.after ? fmt(r.after.de) : '–' }),
      el('td', { text: a ? Math.round(a.cct) + ' K' : '–' }),
      el('td', { text: a ? fmt(a.y, 2) : '–' }),
      el('td', { text: a && a.targetY ? fmt(a.targetY, 2) : '–' }),
      el('td', { text: a && a.targetY ? (a.lumErrPct >= 0 ? '+' : '') + fmt(a.lumErrPct) + ' %' : '–' })));
  }
  card.append(el('div', { style: 'overflow-x:auto' }, table));
  for (const n of rep.notes || []) card.append(el('p', { class: 'hint', text: n }));

  const changes = el('div', { class: 'card' }, el('h3', { text: 'Settings to keep' }));
  const end = rep.end ? rep.end.controls : {};
  const start = rep.start.controls || {};
  const list = el('ul', { class: 'log' });
  for (const c of Object.keys(end).sort()) {
    const changed = start[c] !== end[c];
    list.append(el('li', {}, el('b', { text: c }), ` ${end[c]}${changed ? ` (was ${start[c]})` : ''}`));
  }
  changes.append(list, el('p', { class: 'hint', text: 'Write these down or take a photo of the TV menu. Each input and picture mode keeps its own settings.' }));
  box.append(card, changes);
}

function chart(rep) {
  const ns = 'http://www.w3.org/2000/svg';
  const w = 640, h = 180, pad = 28;
  const rows = rep.rows;
  const maxDE = Math.max(rep.passDE * 1.5, ...rows.flatMap((r) => [r.before ? r.before.de : 0, r.after ? r.after.de : 0]));
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', `0 0 ${w} ${h + 24}`);
  svg.setAttribute('width', '100%');
  const mk = (tag, attrs) => { const e = document.createElementNS(ns, tag); for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v); svg.append(e); return e; };
  const y = (v) => h - (v / maxDE) * (h - pad) ;
  const bw = (w - pad * 2) / rows.length;
  mk('line', { x1: pad, x2: w - pad, y1: y(rep.passDE), y2: y(rep.passDE), stroke: '#4cc38a', 'stroke-dasharray': '4 4' });
  rows.forEach((r, i) => {
    const x = pad + i * bw;
    if (r.before) mk('rect', { x: x + bw * 0.12, width: bw * 0.36, y: y(r.before.de), height: h - y(r.before.de), fill: '#5b616b' });
    if (r.after) mk('rect', { x: x + bw * 0.52, width: bw * 0.36, y: y(r.after.de), height: h - y(r.after.de), fill: '#6aa8ff' });
    const t = mk('text', { x: x + bw / 2, y: h + 16, 'text-anchor': 'middle' });
    t.textContent = r.level + '%';
  });
  const lg = mk('text', { x: pad, y: 12 });
  lg.textContent = `grey: before · blue: after · dashed: target ${fmt(rep.passDE)}`;
  return svg;
}

refresh();
