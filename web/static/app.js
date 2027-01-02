'use strict';

const $ = (id) => document.getElementById(id);
const CONTROLS = ['Red Gain', 'Green Gain', 'Blue Gain', 'Red Offset', 'Green Offset', 'Blue Offset'];
const PICTURE = ['Brightness', 'Contrast'];
const MONITOR_RGB = ['Red', 'Green', 'Blue']; // a monitor's white balance
const COLORS = ['Red', 'Green', 'Blue', 'Cyan', 'Magenta', 'Yellow'];
const COLOR_PARTS = ['Hue', 'Saturation', 'Brightness'];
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
    if (state && state.hdr && state.hdr.run && state.hdr.run.busy) schedulePoll(3000); // it goes on without the page
  }
}

function render() {
  $('version').textContent = 'Easy Calibrate ' + state.version;
  $('quit').hidden = !state.canQuit;
  const s = state.session;
  setDevice(s ? s.setup.monitor : $('setup-form').device.value === 'monitor');
  let stages = [[], -1];
  const page = [renderProfiles(), renderResults()].some(Boolean);
  const hdr = renderHDR(!s && !page);
  const asking = !s && !page && !hdr && !!state.unfinished;
  renderUnfinished(asking);
  $('setup').hidden = !!s || page || hdr || asking;
  $('guided').hidden = !s || page;
  if (!s) {
    if (hdr) stages = hdrStages();
    const { name, sdr } = !hdr ? {} : state.hdr.run ? { name: state.hdr.run.display.name, sdr: state.hdr.run.sdr } : hdrEnd;
    $('badge').textContent = hdr ? `${name} · ${sdr ? 'SDR' : 'HDR'}` : '';
    renderSetup();
    renderSetupProfile();
    renderSetupPage();
    if (!page && !hdr && !asking) {
      const f = $('setup-form');
      stages = hdrChosen() ? [hdrGuided() ? HDR_GUIDED : HDR_STAGES, 0] : [stagesOf({ color: f.color.checked, brightness: f.brightness.checked }, 'setup').names, 0];
    }
  } else {
    const su = s.setup;
    $('badge').textContent = [su.tv, su.pictureMode, su.format.toUpperCase()].filter(Boolean).join(' · ');
    renderStep();
    renderLog();
    if (!page) stages = stepStages(state.step, su);
  }
  renderStages(...stages);
  renderJob();
  renderStage();
  focusHeading();
  // Another window may be showing the patterns and reading them.
  if (s && s.setup.monitor && !page && state.step.kind !== 'done') schedulePoll(1500);
}

// renderUnfinished asks about a calibration from before, instead of opening in
// the middle of it.
function renderUnfinished(asking) {
  const box = $('unfinished'), u = state.unfinished;
  box.hidden = !asking;
  if (!asking) { box.replaceChildren(); delete box.dataset.for; return; }
  if (box.dataset.for === u.id) return; // keeps the focus where it is
  box.dataset.for = u.id;
  const su = u.setup;
  const answer = (action) => async () => {
    showError(null);
    try { await api('POST', `/api/session/${encodeURIComponent(u.id)}/${action}`); } catch (e) { showError(e); }
    await refresh();
  };
  box.append(el('div', { class: 'card' },
    el('h2', { text: 'Continue your last calibration?' }),
    el('p', {}, el('b', { text: [su.tv, su.pictureMode, su.format.toUpperCase()].filter(Boolean).join(' · ') }), su.meterKind === 'sim' ? ' (demo)' : ''),
    el('p', { text: `It isn't finished. You last used it on ${new Date(u.updated).toLocaleString([], { dateStyle: 'long', timeStyle: 'short' })}.${u.title ? ` The next step is “${u.title}”.` : ''}` }),
    button('Continue it', 'primary wide', answer('resume')),
    button('Start something new', 'secondary wide', answer('end')),
    el('p', { class: 'hint', text: `If you start something new, the readings of this one stay saved, but you can't go on with it. The ${su.monitor ? 'monitor' : 'TV'} keeps the settings it has now.` })));
}

// focusHeading moves the focus to the heading when another screen comes up. The
// button that was pressed is gone by then, so the keyboard would start over at
// the top of the page, and a screen reader would say nothing.
let headingFor = null;
function focusHeading() {
  const h = [...document.querySelectorAll('main h2')].find((e) => e.offsetParent);
  if (!h) return;
  const key = [location.hash, state.session ? stepFor : setupPage, h.textContent].join('|');
  if (headingFor === key) return;
  const first = headingFor === null;
  headingFor = key;
  const on = document.activeElement;
  if (first || (on.matches('input, select, textarea') && on.offsetParent)) return; // never while typing
  h.tabIndex = -1;
  h.focus({ preventScroll: true });
}

// device is the word for what is being calibrated. Parts of the page that are
// only for one or the other have the class tv-only or monitor-only.
const device = () => (document.body.dataset.device === 'monitor' ? 'monitor' : 'TV');
function setDevice(monitor) {
  document.body.dataset.device = monitor ? 'monitor' : 'tv';
  for (const e of document.querySelectorAll('.device')) e.textContent = device();
}

// controlInputs are Setup's fields for menu values, for the device chosen.
const controlInputs = (within = '#setup-form') => [...document.querySelectorAll(within + ' [data-control]')]
  .filter((inp) => !inp.closest(device() === 'TV' ? '.monitor-only' : '.tv-only'));

$('quit').addEventListener('click', async () => {
  try {
    await api('POST', '/api/quit');
    clearTimeout(pollTimer);
    document.querySelector('main').replaceChildren(el('div', { class: 'card' },
      el('h2', { text: 'Easy Calibrate has quit' }),
      el('p', { text: (state.session && state.step.kind !== 'done' ? 'Your session is saved. Open the app again to carry on. ' : '') + 'You can close this page.' })));
    $('quit').hidden = true;
  } catch (e) { showError(e); }
});

// The mouse wheel changes a number box that has the focus, which is easy to do
// by accident while scrolling. Let go of the box, so that the page scrolls.
document.addEventListener('wheel', () => {
  const box = document.activeElement;
  if (box && box.type === 'number') box.blur();
}, { passive: true, capture: true });

// ---------- Setup ----------

let setupInit = false;
function renderSetup() {
  const f = $('setup-form');
  if (!setupInit) {
    setupInit = true;
    const grid = $('controls-grid');
    for (const c of [...PICTURE, ...CONTROLS, ...MONITOR_RGB]) {
      const only = CONTROLS.includes(c) ? 'tv-only' : MONITOR_RGB.includes(c) ? 'monitor-only' : '';
      grid.append(el('label', { class: only }, c, el('input', { type: 'number', step: '1', 'data-control': c })));
    }
    const cgrid = $('color-controls-grid');
    for (const c of COLORS) {
      for (const p of COLOR_PARTS) {
        cgrid.append(el('label', { class: p === 'Brightness' ? 'tv-only' : '' }, `${c} ${p}`, el('input', { type: 'number', step: '1', value: '0', 'data-control': `${c} ${p}` })));
      }
    }
    f.patternDir.value = state.defaults.patternDir || '';
    f.meterMode.value = state.defaults.spotreadMode || 'session';
    if (!state.local) {
      for (const n of ['spotreadPath', 'correction', 'patternDir']) {
        f[n].disabled = true;
        f[n].placeholder = 'set this on the computer running Easy Calibrate';
      }
      $('make-patterns').disabled = true;
      $('meter-setup').hidden = true; // only works on the computer itself
    }
    f.addEventListener('change', updateSetupVisibility);
    f.tv.addEventListener('input', updateTV);
    updateSetupVisibility();
    updateTV();
  }
  $('driver-setup').hidden = !state.tools.driver;
  const sp = state.tools.spotread;
  $('spotread-found').textContent = sp
    ? 'Found ArgyllCMS spotread at ' + sp
    : 'ArgyllCMS, which reads the meter, was not found. The ready-made downloads include it. Otherwise install it from argyllcms.com, or set its path under Meter options.';
}

function updateSetupVisibility() {
  const f = $('setup-form');
  switchDevice(f.device.value === 'monitor');
  renderHDRSetup();
  $('spotread-opts').hidden = f.meterKind.value !== 'spotread';
  const guided = guidedSetup();
  $('own-color').hidden = guided; // asked one by one later
  $('gamma-row').hidden = guided || (f.format.value !== 'sdr' && device() === 'TV');
  $('color-values').hidden = !f.color.checked;
  if (state && !state.session) render();
}

// guidedSetup is whether to be led through the picture settings first. Its
// screens are written for TVs.
const guidedSetup = () => device() === 'TV' && $('setup-form').guided.value === 'yes';

// What Setup starts out with for a TV and for a monitor.
const DEFAULTS = {
  TV: { tv: 'Hisense 55U8H', input: 'Built-in media player (USB)', preset: '', sdrGamma: 'bt1886', gainLevel: '80',
    settings: $('setup-form').settings.value },
  monitor: { tv: '', input: '', preset: '', sdrGamma: '2.2', gainLevel: '100',
    settings: 'Gamma:\nColor space:\nLocal dimming: Off\nDynamic contrast: Off\nLow blue light: Off' },
};

// switchDevice changes the page between TV and monitor, and the fields that
// still have the other one's starting values.
function switchDevice(monitor) {
  const f = $('setup-form'), was = DEFAULTS[device()];
  reviewing = false;
  if (monitor === (device() === 'monitor')) return;
  setDevice(monitor);
  for (const [n, v] of Object.entries(DEFAULTS[device()])) if (f[n] && f[n].value === was[n]) f[n].value = v;
  // A TV's tuner is at 0 by default; a monitor's may not be.
  for (const inp of document.querySelectorAll('#color-controls-grid [data-control]')) if (inp.value === (monitor ? '0' : '')) inp.value = monitor ? '' : '0';
  f.tv.placeholder = monitor ? 'for example AORUS FV43U' : '';
  f.input.placeholder = monitor ? 'for example HDMI 1 or DisplayPort' : '';
  f.pictureMode.placeholder = monitor ? 'for example Standard or Custom 1' : 'for example Filmmaker or Theater Night';
  f.preset.placeholder = monitor ? 'for example User Define' : 'for example Warm1 or Warm2';
  updateTV();
}

// ---------- Menu directions ----------

// menuPath draws "Settings › Picture › …". Names that aren't confirmed for
// this TV are drawn dashed.
function menuPath(path, likely = []) {
  const p = el('span', { class: 'path' });
  for (const [names, cls] of [[path, 'crumb'], [likely, 'crumb likely']]) {
    for (const n of names) {
      if (p.childNodes.length) p.append(el('span', { class: 'sep', text: '›' }));
      p.append(el('span', { class: cls, text: n }));
    }
  }
  return p;
}

// renderWhere shows where in the TV's menus the step's control is. Without
// directions for this TV the step's own message has to do.
function renderWhere(st) {
  for (const box of document.querySelectorAll('[data-where]')) {
    const w = st.where;
    box.hidden = !w;
    if (!w) continue;
    const wanted = (st.changes || []).map((c) => c.control);
    const controls = wanted.length ? wanted : st.kind === 'enter' ? st.controls : [];
    const key = [w.tv, st.phase, controls].join('|');
    if (box.dataset.for === key) continue; // keep "Can't find it?" open across refreshes
    box.dataset.for = key;
    const steps = el('ol', {}, el('li', { text: w.open }), el('li', {}, 'Go to ', menuPath(w.path, w.likely)));
    if (st.kind === 'prep') steps.lastChild.replaceChildren('Go down to the line that is lit above.'); // the picture has the path
    for (const c of controls) if (w.pick && w.pick[c]) steps.append(el('li', { text: w.pick[c] }));
    box.replaceChildren(steps);
    if (w.likely) box.append(el('p', { class: 'hint', text: 'Dashed names come from similar models, so yours may word them differently.' }));
    if (w.note) box.append(el('p', { class: 'hint', text: w.note }));
    const skip = st.kind === 'prep' ? 'say so below' : st.kind !== 'choose' ? 'use the skip button below' : 'continue without fine-tuning';
    box.append(el('details', {}, el('summary', { text: "Can't find it?" }),
      el('ul', { class: 'hint' },
        el('li', { text: 'Names change with region and software version. Look for the closest match in the same menu, or anything called calibration, expert or advanced.' }),
        el('li', { text: 'If it is grayed out, this picture mode may lock it. Another picture mode may allow it, but each mode has its own settings, so start a new session for that mode.' }),
        el('li', { text: `If it isn't there at all, ${skip}. The app carries on with the rest.` }))));
  }
}

let tvAsked = 0;
async function updateTV() {
  const ask = ++tvAsked;
  const name = $('setup-form').tv.value.trim();
  let tv = null;
  try {
    tv = await api('GET', '/api/tv?name=' + encodeURIComponent(name));
  } catch (e) { /* only hints depend on this */ }
  if (ask !== tvAsked) return; // a newer name was typed
  setModelScreen(tv);
  $('tv-known').textContent = tv ? `The app has menu directions for the ${tv.name}.`
    : name ? `No menu directions for this ${device()} yet. Everything still works: the app names each setting and you find it in the menu.` : '';
  if (tv && !!tv.monitor !== (device() === 'monitor')) $('tv-known').textContent += ` It is a ${tv.monitor ? 'computer monitor' : 'TV'}, so choose that above.`;
  if (tv && tv.rgbMax) $('setup-form').rgbMax.value = tv.rgbMax;
  $('tv-setup').hidden = !(tv && tv.setup);
  $('tv-steps').hidden = !(tv && tv.finePoints === 20);
  $('tv-steps').textContent = 'Your TV should have a 20-point white balance. If you may want to fine-tune the grays, choose 5% gray steps, so there is a file for every point.';
  if (!tv || !tv.setup) return;
  $('tv-setup-note').textContent = [tv.open, tv.setupNote].filter(Boolean).join(' ');
  $('tv-setup-list').replaceChildren(...tv.setup.map((s) => {
    const li = el('li', {}, el('b', { text: s.name }), menuPath(s.path));
    if (s.note) li.append(el('span', { class: 'hint', text: s.note }));
    return li;
  }));
}

function meterRequest() {
  const f = $('setup-form');
  return {
    kind: f.meterKind.value,
    path: f.spotreadPath.value.trim(),
    ...screenRequest(),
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
  const monitor = device() === 'monitor';
  for (const inp of controlInputs(f.color.checked ? '#setup-form' : '#controls-grid')) {
    // Without a value the app asks for Brightness, Contrast and a monitor's Hue
    // and Saturation when it needs them, and takes a monitor's Red, Green and Blue to be at their highest.
    if (inp.value === '' && (monitor || PICTURE.includes(inp.dataset.control))) continue;
    controls[inp.dataset.control] = Number(inp.value) || 0;
  }
  return {
    tv: f.tv.value.trim(),
    input: f.input.value.trim(),
    pictureMode: f.pictureMode.value.trim(),
    monitor,
    rgbMax: monitor ? Number(f.rgbMax.value) || 100 : undefined,
    format: monitor ? 'sdr' : f.format.value,
    preset: f.preset.value.trim(),
    settings,
    controls: { ...profileControls(), ...controls },
    level: f.level.value,
    passDE: Number(f.passDE.value) || 3,
    sdrGamma: f.sdrGamma.value,
    step: Number((monitor ? f.monitorStep : f.step).value) || 10,
    gainLevel: Number(f.gainLevel.value) || 80,
    offsetLevel: Number(f.offsetLevel.value) || 20,
    guided: guidedSetup(),
    beforeSweep: f.beforeSweep.checked,
    color: f.color.checked,
    brightness: f.brightness.checked,
    videos: !monitor,
    hold: Number(f.hold.value),
  };
}

// blankSettings lists what Setup would leave out of the record. The app counts
// from these values and can't read them from the TV.
function blankSettings() {
  const f = $('setup-form');
  if (f.meterKind.value === 'sim' || guidedSetup()) return [];
  const blank = [];
  if (!f.pictureMode.value.trim()) blank.push('Picture mode');
  if (!f.preset.value.trim()) blank.push('Color temperature preset');
  for (const line of f.settings.value.split('\n')) {
    const m = /^([^:]+):\s*$/.exec(line.trim());
    if (m) blank.push(m[1].trim());
  }
  for (const inp of controlInputs('#controls-grid')) {
    if (inp.value === '') blank.push(inp.dataset.control);
  }
  return blank;
}

$('setup-form').addEventListener('submit', async (ev) => {
  ev.preventDefault();
  if (setupPage === 'hdr-ready') return; // Enter in a field; it has its own button
  if (setupPage !== 'ready') { nextPage(); return; }
  showError(null);
  const blank = blankSettings();
  const asked = $('blank-settings');
  if (blank.length && asked.dataset.for !== blank.join()) {
    asked.dataset.for = blank.join();
    $('blank-list').textContent = blank.join(', ');
    asked.hidden = false;
    $('start').textContent = 'Start anyway';
    asked.scrollIntoView({ block: 'nearest' });
    return;
  }
  asked.hidden = true;
  delete asked.dataset.for;
  $('start').textContent = 'Start calibrating';
  if ($('start').disabled) return; // pressed already
  await meterReady($('start'));
  try {
    await api('POST', '/api/session', { setup: setupRequest(), meter: meterRequest() });
    startProfile = null;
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

async function meterSetup(button, path, body, working, done) {
  const out = $('setup-result');
  showError(null);
  out.textContent = working;
  button.disabled = true;
  try {
    await api('POST', path, body);
    out.textContent = done;
  } catch (e) {
    out.textContent = '';
    showError(e);
  } finally {
    button.disabled = false;
  }
}

$('install-driver').addEventListener('click', (ev) => meterSetup(ev.target, '/api/meter/driver', {},
  'Windows is asking for permission. Its window may be behind this one.',
  'The driver installer is open. When it finishes, unplug the meter, plug it back in, then press Test meter.'));

$('vendor-data').addEventListener('click', (ev) => {
  const f = $('setup-form');
  meterSetup(ev.target, '/api/meter/vendor-data',
    { file: f.vendorFile.value.trim().replace(/^"(.*)"$/, '$1'), path: f.spotreadPath.value.trim() },
    'Looking for the screen types…', 'Added. The screen types are ready to use.').then(() => { meterTypes = null; });
});

$('make-patterns').addEventListener('click', async () => {
  const f = $('setup-form');
  showError(null);
  try {
    await api('POST', '/api/patterns', {
      outDir: f.patternDir.value.trim(),
      format: f.format.value,
      step: Number(f.step.value),
      color: f.color.checked,
      window: Number(f.window.value),
      minutes: Number(f.minutes.value),
      hold: Number(f.hold.value),
    });
    await refresh();
  } catch (e) { showError(e); }
});

$('cancel-patterns').addEventListener('click', () => api('POST', '/api/patterns/cancel').then(refresh, showError));

function renderJob() {
  const j = state.job;
  const box = $('job');
  $('cancel-patterns').hidden = !(j && j.running);
  if (!j) { box.textContent = state.tools.ffmpeg ? '' : 'ffmpeg, which makes the pattern files, was not found. The ready-made downloads include it. Otherwise install ffmpeg with libx265.'; return; }
  if (j.running) {
    box.textContent = `Making files… ${j.progress.done} of ${j.progress.total || '?'} ${j.progress.file ? '(' + j.progress.file + ')' : ''}`;
    schedulePoll(1500);
  } else if (j.error) {
    box.textContent = 'Pattern files failed: ' + j.error;
  } else if (j.done) {
    box.textContent = `Done: ${j.progress.total} files in ${j.outDir}. Copy that folder to a USB stick formatted as FAT32 or NTFS. Many TVs can't read exFAT and call the stick damaged.`;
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
  renderHeading(st, s);
  $('read-row').hidden = st.kind !== 'read' || !!s.setup.monitor || !!st.video;
  renderVideo(st);
  $('stage-row').hidden = st.kind === 'done' || !s.setup.monitor;
  $('stage-row').classList.toggle('after', st.kind !== 'read'); // the change comes first
  $('read').disabled = busy;
  $('read').textContent = busy ? 'Reading…' : countdown ? `Reading in ${countdown}. Press to wait` : 'Read';

  const last = lastReading(s, st);
  const ev = st.eval || (last && last.eval);
  $('eval').hidden = !ev || st.kind === 'done';
  if ($('eval').dataset.for !== s.id) { // beside the pattern there is room for it
    $('eval').dataset.for = s.id;
    $('eval').open = !!s.setup.monitor;
  }
  if (ev) renderEval(ev, s.setup.passDE);

  const [kind, item] = st.phase.split(':');
  const finding = st.phase.startsWith('map');
  $('find-row').hidden = st.phase !== 'map?';
  $('touch-row').hidden = st.phase !== 'colors?';
  $('touch-yes').textContent = st.title.replace('?', '');
  const whiteBalance = ['gain', 'offset', 'best'].includes(kind);
  const levels = ['brightness', 'contrast', 'gamma'].includes(kind);
  // Gamma: once something was tried, the TV may have no other choice left.
  const lastChoice = st.kind === 'pick' && !st.changes[0].choice && (s.adjustments || []).some((a) => a.phase === 'gamma');
  if (levels || kind === 'prep') $('eval').hidden = true; // the step's text has the light level; color comes later
  $('skip-row').hidden = kind === 'prep' || st.phase === 'map?' || !item && !whiteBalance && !levels;
  $('skip-one').hidden = item === 'White' || whiteBalance || (levels && !lastChoice);
  $('skip-one').textContent = lastChoice ? 'There is no other choice to try' : kind === 'fine' ? `Leave ${item}% as it is` : `Leave ${(item || '').toLowerCase()} as it is`;
  $('skip-one').textContent = finding ? 'Skip this test' : $('skip-one').textContent;
  $('skip-all').hidden = finding;
  $('skip-all').textContent = levels ? `Leave ${kind[0].toUpperCase() + kind.slice(1)} as it is` : whiteBalance ? 'Skip the rest of this white balance' : kind === 'fine' ? 'Stop fine-tuning' : 'Skip all remaining colors';
  $('skip-one').disabled = $('skip-all').disabled = busy;

  renderPrep(st);
  renderRedo();
  $('trouble').hidden = st.kind === 'done' || videoRunning() || ['skip-row', 'leave-row'].every((id) => $(id).hidden);
  $('note').hidden = !state.note || noteSeen();
  $('note-text').textContent = state.note || '';

  $('end-row').hidden = st.kind !== 'done';
  $('end').hidden = st.kind === 'done'; // the same as Calibrate something else
  $('end-quit').hidden = !state.canQuit;
  $('end-other').className = state.canQuit ? 'secondary' : 'primary';

  // The fine-tuning question, asked after the basic grayscale and again with the report.
  $('fine-row').hidden = (st.kind !== 'choose' && st.kind !== 'done') || finding || st.phase === 'colors?' || !!s.setup.monitor;
  $('fine-none').hidden = st.kind !== 'choose';
  $('fine-hint').textContent = (st.kind === 'done' ? 'Want to go further? Adjust each gray step with your TV\'s 10- or 20-point white balance, then measure everything again. ' : '') +
    (s.setup.step > 5 ? 'Your gray files are 10% apart, so 20-point fine-tuning would only cover every other step. To cover all 20, choose 5% gray steps in Setup and make the files again.' : '');

  renderChanges(st);
  renderWhere(st);
  renderGraphs(state.graph);
  renderSaveProfile(st.kind === 'done');

  const stops = Object.entries(state.stopText || {}).map(([k, v]) => {
    const [phase, round] = k.split('/');
    if (phase.startsWith('color:')) return `${phase.slice(6)}${round > 1 ? ', touched up' : ''}: ${v}`;
    if (['brightness', 'contrast', 'gamma'].includes(phase)) return `${phase}: ${v}`;
    if (phase.startsWith('fine:')) return `${phase.slice(5)}% gray: ${v}`;
    if (s.setup.monitor) return `white balance: ${v}`;
    return `${phase} round ${round}: ${v}`;
  });
  $('stops').replaceChildren(...stops.map((t) => el('li', { text: t })));
  $('stops-box').hidden = !stops.length || st.kind === 'done';

  $('report').hidden = st.kind !== 'done';
  if (st.kind === 'done') loadReport();
  $('session-path').textContent = 'Saved after every step to ' + (s ? (s.id + '.json in your sessions folder') : '');
}

// renderChanges shows the suggested changes, and a field for every control of
// this step, so that any other change made on the way is recorded too.
function renderChanges(st) {
  const enter = st.kind === 'enter';
  const pick = st.kind === 'pick'; // a setting picked by name
  $('suggestion').hidden = st.kind !== 'adjust' && !enter && !pick;
  if ($('suggestion').hidden) return;
  const changes = st.changes || [];
  const now = state.session.controls;
  $('step-find').textContent = st.find || '';
  $('step-find').hidden = !st.find || !!st.where;
  $('suggest-why').textContent = [...new Set(changes.map((c) => c.why))].join(' ');
  $('close-menu').hidden = $('adj-fix-row').hidden = enter;
  if (pick) $('adj-fix-row').hidden = true;
  const box = $('adj-fields');
  // Keep what was typed when the page refreshes in the middle of a step.
  const key = JSON.stringify([state.session.id, st.phase, st.cycle, (state.session.readings || []).length, changes, st.controls.map((c) => now[c])]);
  if (box.dataset.for !== key) {
    box.dataset.for = key;
    $('adj-fix').checked = false;
    stopsShort = false;
    if (changes[0]) $('adj-stop-at').value = changes[0].from;
    ownValues = enter || (pick && !changes[0].choice);
    box.replaceChildren(...st.controls.map((c) => {
      const to = changes.find((x) => x.control === c);
      if (pick) return el('label', { class: 'change' }, `${c} now says`, el('input', { type: 'text', 'data-adjust': c, value: to.choice || '', placeholder: 'for example 2.4' }));
      const inp = el('input', { type: 'number', step: '1', 'data-adjust': c, value: to ? to.to : now[c] ?? '' });
      return el('label', { class: to ? 'change' : '' }, c, inp,
        el('span', { class: 'hint', text: now[c] === undefined ? '' : to ? `was ${now[c]}` : `still ${now[c]}?` }));
    }));
  }
  renderFix();
}

// ownValues: the fields are open, because the TV shows something else than the
// app suggested, or because there is nothing to suggest.
let ownValues = false;
let stopsShort = false; // the user says that the menu ends before the value the app asked for
function renderFix() {
  const { kind, changes = [] } = state.step;
  const one = changes.length === 1 ? changes[0] : null;
  $('adj-own').hidden = !ownValues;
  $('adj-other').hidden = ownValues;
  $('adj-end').hidden = stopsShort || !canStop();
  if (canStop()) $('adj-end').textContent = `The ${device()} stops before ${signed(one.to)}`;
  $('adj-stop').hidden = !stopsShort;
  $('adj-single').hidden = kind !== 'adjust' || changes.length > 1 || $('adj-fix').checked;
  // One press for the change and the reading, where the pattern stays the same.
  const both = !!state.step.readsNext && !stopsShort && !$('adj-fix').checked;
  const says = ownValues || !one ? `The ${device()} now shows these values` : `The ${device()} now says ${one.choice || signed(one.to)}`;
  $('adj-read').hidden = !both;
  $('adj-read').textContent = `${says.replace('now ', '')}, read it`;
  $('adj-save').className = both ? 'link' : 'primary';
  $('adj-save').textContent = both ? 'Only note the change' : kind === 'enter' ? `This is what the ${device()} shows`
    : stopsShort ? 'Save this limit' : $('adj-fix').checked ? "Fix the app's numbers"
      : says;
}
// Only for a single change: the steps with several go back to values the
// device had before, or are the finder's test.
const canStop = () => state.step.kind === 'adjust' && (state.step.changes || []).length === 1 && !state.step.atEnd && !state.step.phase.startsWith('map:');
$('adj-end').addEventListener('click', () => {
  [ownValues, stopsShort] = [false, true];
  $('adj-fix').checked = false;
  renderFix();
  $('adj-stop-at').focus();
  $('adj-stop-at').select();
});
$('adj-other').addEventListener('click', () => {
  [ownValues, stopsShort] = [true, false];
  renderFix();
  const first = document.querySelector('#adj-fields .change input');
  if (first) { first.focus(); first.select(); }
});
$('adj-fix').addEventListener('change', () => {
  // Nothing was changed on the TV, so start from the numbers the app has.
  for (const inp of document.querySelectorAll('[data-adjust]')) {
    const c = inp.dataset.adjust;
    const to = (state.step.changes || []).find((x) => x.control === c);
    inp.value = !$('adj-fix').checked && to ? to.to : state.session.controls[c] ?? '';
  }
  renderFix();
});

// The step in a few words: what to do, and where it is in the whole.
function headingOf(st, s) {
  const changes = st.changes || [];
  if (st.kind === 'adjust') {
    const [c] = changes;
    if (st.phase.startsWith('map:')) return st.title;
    if (st.atEnd) return `Now set ${c.control} to ${signed(c.to)}`;
    return changes.length > 1 ? `Change these ${changes.length} settings` : `${c.to > c.from ? 'Raise' : 'Lower'} ${c.control} to ${signed(c.to)}`;
  }
  if (st.kind === 'pick') return changes[0].choice ? `Set ${changes[0].control} to ${changes[0].choice}` : `Change ${changes[0].control}`;
  if (st.video) return 'Play the video on the TV';
  const file = st.patch && /^(\d+) /.exec(st.patch.file);
  if (st.kind !== 'read' || s.setup.monitor || !file || st.phase.startsWith('prep:')) return st.title || '';
  const last = (s.readings || []).at(-1);
  const same = last && last.level === st.patch.level && (last.color || '') === (st.patch.color || '');
  return same ? `Keep file ${Number(file[1])} playing` : `Play file ${Number(file[1])} on the TV`;
}

function stepStages(st, setup) {
  const { names, at } = stagesOf(setup, st.phase);
  const color = /^color:(\w+)$/.exec(st.phase);
  const count = (st.progress || '').replace(/^\D*(?=\d)/, '');
  const shown = st.title === headingOf(st, state.session);
  return [names, at, [color ? color[1].toLowerCase() : shown || st.kind === 'done' ? '' : st.title, count].filter(Boolean).join(', ')];
}

let stepFor = '';
function renderHeading(st, s) {
  const done = st.kind === 'done' && reportFor === reportKey(s) && lastReport;
  const title = headingOf(st, s);
  $('step-title').textContent = done ? resultTitle(done) : title;
  $('step-message').textContent = done ? resultText(done) : st.message || '';
  $('step-file').textContent = st.video ? st.video.file : st.patch && st.kind === 'read' && !s.setup.monitor ? st.patch.file : '';
  const pic = done ? reportRamps(done) : stepPicture(st, s);
  $('picture').hidden = !pic;
  $('picture').replaceChildren(...(pic ? [pic] : []));
  // Each step is a new screen, so it starts at the top.
  const key = [s.id, st.phase, st.kind, title].join('|');
  if (stepFor && stepFor !== key && !stage) window.scrollTo(0, 0);
  if (stepFor !== key) $('trouble').open = false;
  stepFor = key;
}

// resultTitle and resultText say how it went, from the report.
function resultTitle(rep) {
  if (!rep.after) return 'Calibration finished';
  if (rep.after.avgDE >= rep.passDE) return rep.before && rep.after.avgDE < rep.before.avgDE ? 'Closer, but not there yet' : 'Measured again';
  return 'Your grays are on target';
}
function resultText(rep) {
  const went = (name, a, b) => b && (a ? `${name} went from ${fmt(a.avgDE)} to ${fmt(b.avgDE)}.` : `${name} are at ${fmt(b.avgDE)}.`);
  return [went('Grays', rep.before, rep.after), went('Colors', rep.colorBefore, rep.colorAfter), `That is the average error, and under ${fmt(rep.passDE)} is good.`].filter(Boolean).join(' ');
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
  de.className = ev.de < pass ? 'good' : ''; // no alarm colors: it is being worked on
  const bars = $('bars');
  bars.replaceChildren();
  if (ev.targetX) {
    renderColorEval(ev);
    return;
  }
  const span = 10; // ±10% shown
  for (const [name, v, color] of [['Red', ev.balance.R, 'var(--r)'], ['Green', ev.balance.G, 'var(--g)'], ['Blue', ev.balance.B, 'var(--b)']]) {
    const pos = Math.max(0, Math.min(100, 50 + (v - 100) / span * 50));
    const track = el('div', { class: 'track' },
      el('div', { class: 'zone', style: 'left:45%;width:10%' }),
      el('div', { class: 'mid' }),
      el('div', { class: 'dot', style: `left:${pos}%;background:${color}` }));
    bars.append(el('div', { class: 'bar' }, el('span', { text: name }), track, el('span', { text: fmt(v) + '%' })));
  }
  const lum = ev.targetY > 0 ? `, target ${fmt(ev.targetY, 2)} (${ev.lumErrPct >= 0 ? '+' : ''}${fmt(ev.lumErrPct)}%)` : '';
  $('eval-detail').textContent = `${fmt(ev.y, 2)} nits${lum} · ${Math.round(ev.cct)} K · x ${fmt(ev.x, 4)} y ${fmt(ev.yc, 4)}`;
}

// renderColorEval shows how far a color is off in each of the three ways the
// TV's color tuner can change it.
function renderColorEval(ev) {
  const signed = (v, unit) => `${v >= 0 ? '+' : ''}${fmt(v)}${unit}`;
  for (const [name, v, span, unit] of [['Hue', ev.hueDeg || 0, 15, '°'], ['Saturation', ev.satPct || 0, 20, '%'], ['Brightness', ev.lumErrPct || 0, 20, '%']]) {
    const pos = Math.max(0, Math.min(100, 50 + v / span * 50));
    $('bars').append(el('div', { class: 'bar wide' }, el('span', { text: name }),
      el('div', { class: 'track' }, el('div', { class: 'mid' }), el('div', { class: 'dot', style: `left:${pos}%;background:var(--text)` })),
      el('span', { text: signed(v, unit) })));
  }
  $('eval-detail').textContent = `${fmt(ev.y, 2)} nits, target ${fmt(ev.targetY, 2)} · x ${fmt(ev.x, 4)} y ${fmt(ev.yc, 4)}, target x ${fmt(ev.targetX, 4)} y ${fmt(ev.targetYc, 4)}`;
}

async function skip(all) {
  if (busy) return;
  showError(null);
  try {
    await api('POST', '/api/skip', { phase: state.step.phase, all });
  } catch (e) { showError(e); }
  await refresh();
}
$('skip-one').addEventListener('click', () => skip(false));
$('skip-all').addEventListener('click', () => skip(true));

const readingName = (r) => r.color ? `${r.color} ${r.level}%` : `${r.level}% gray`;

// renderRedo offers to redo the newest reading, right below the step, and more
// loudly if it looks wrong.
// Other readings that can be redone have a button in the log.
function renderRedo() {
  const id = (state.redo || [])[0];
  const r = id && state.session.readings.find((x) => x.id === id);
  $('warning').hidden = !r || !r.warning || warningSeen === warningKey(id);
  $('redo-row').hidden = !r || !$('warning').hidden || videoRunning() || (state.step.kind === 'done' && !!state.session.setup.monitor);
  if (!r) return;
  $('warning-text').textContent = r.warning || '';
  $('redo-last').textContent = `Last reading: ${readingName(r)}, ${nits(r.eval.y)} nits.`;
  for (const b of [$('redo'), $('warning-redo')]) {
    b.textContent = `Redo ${readingName(r)}`;
    b.disabled = busy;
    b.dataset.id = id;
  }
}

// A monitor is read without anyone pressing Read, so after a warning the app
// waits for an answer.
let warningSeen = '';
const warningKey = (id) => state.session.id + '/' + id; // each session numbers its readings from 1
$('warning-ok').addEventListener('click', () => {
  warningSeen = warningKey((state.redo || [])[0]);
  render();
});

// How bright white is, is a preference, so once answered it isn't asked about
// again on this computer.
let noteDone = false;
function noteSeen() {
  try { return noteDone || localStorage.getItem('bright-white-ok') === '1'; } catch { return noteDone; }
}
$('note-ok').addEventListener('click', () => {
  noteDone = true;
  try { localStorage.setItem('bright-white-ok', '1'); } catch { /* private window */ }
  $('note').hidden = true;
});

async function redo(ev) {
  // The second click of a double-click would redo the reading before, too.
  if (busy || ev.detail > 1) return;
  showError(null);
  try {
    await api('POST', '/api/redo', { id: Number(ev.currentTarget.dataset.id) });
  } catch (e) { showError(e); }
  await refresh();
  $('guided').scrollIntoView();
}
$('redo').addEventListener('click', redo);
$('warning-redo').addEventListener('click', redo);

async function fine(points) {
  if (busy) return;
  showError(null);
  try {
    await api('POST', '/api/fine', { points });
  } catch (e) { showError(e); }
  await refresh();
  window.scrollTo(0, 0);
}
async function find(run) {
  if (busy) return;
  showError(null);
  try {
    await api('POST', '/api/finder', { run });
  } catch (e) { showError(e); }
  await refresh();
  window.scrollTo(0, 0);
}
async function touchUp(run) {
  if (busy) return;
  showError(null);
  try {
    await api('POST', '/api/touchup', { run });
  } catch (e) { showError(e); }
  await refresh();
  window.scrollTo(0, 0);
}
$('touch-yes').addEventListener('click', () => touchUp(true));
$('touch-no').addEventListener('click', () => touchUp(false));
$('find-yes').addEventListener('click', () => find(true));
$('find-no').addEventListener('click', () => find(false));
$('fine-10').addEventListener('click', () => fine(10));
$('fine-20').addEventListener('click', () => fine(20));
$('fine-none').addEventListener('click', () => fine(0));

// After a change the app reads by itself. The countdown leaves time for the
// TV's menu to go away.
const CLOSE_SECONDS = 3;
let countdown = 0;
let counting = 0; // the timer
function stopCountdown() {
  clearInterval(counting);
  countdown = 0;
}
function readSoon() {
  const key = readKey();
  stopCountdown();
  countdown = CLOSE_SECONDS;
  counting = setInterval(() => {
    if (readKey() !== key) { stopCountdown(); return; } // redone or moved on meanwhile
    countdown--;
    if (countdown > 0) { renderStep(); return; }
    stopCountdown();
    readNow();
  }, 1000);
  renderStep();
}
// readKey stands for the reading that is asked for, or is "" if none is.
function readKey() {
  const { step: st, session: s } = state;
  return s && st && st.kind === 'read' && st.patch ? [s.id, (s.readings || []).length, st.phase, st.patch.file].join('|') : '';
}
$('read').addEventListener('click', () => {
  if (countdown) { stopCountdown(); renderStep(); return; }
  readNow();
});
async function readNow() {
  if (busy) return;
  busy = true;
  showError(null);
  renderStep();
  try {
    await api('POST', '/api/read', state.step.patch ? { level: state.step.patch.level, color: state.step.patch.color } : {});
  } catch (e) { showError(e); }
  busy = false;
  await refresh();
}

let saving = false;
$('adj-save').addEventListener('click', () => saveChange(false));
$('adj-read').addEventListener('click', () => saveChange(true));
async function saveChange(thenRead) {
  if (saving || busy) return;
  showError(null);
  if (stopsShort) {
    if ($('adj-stop-at').value.trim() === '') { showError(new Error('Enter where it stops.')); return; }
    saving = true;
    try {
      await api('POST', '/api/end', { control: state.step.changes[0].control, value: Number($('adj-stop-at').value) });
      await refresh();
    } catch (e) { showError(e); }
    saving = false;
    return;
  }
  const now = state.session.controls;
  const correction = state.step.kind === 'enter' || $('adj-fix').checked;
  const changes = [];
  for (const inp of document.querySelectorAll('[data-adjust]')) {
    const control = inp.dataset.adjust;
    if (state.step.kind === 'pick') {
      if (!inp.value.trim()) { showError(new Error(`Enter what the ${device()}'s ${control} setting says now.`)); return; }
      changes.push({ control, choice: inp.value.trim() });
      continue;
    }
    if (inp.value.trim() === '' || !Number.isFinite(Number(inp.value))) {
      if (now[control] === undefined && state.step.kind !== 'enter') continue;
      showError(new Error(`Enter a number for ${control}.`));
      return;
    }
    if (Number(inp.value) !== now[control]) changes.push({ control, value: Number(inp.value) });
  }
  if (!changes.length) {
    showError(new Error(`These are the values the app already has. Make a change on the ${device()} first, or skip this step.`));
    return;
  }
  saving = true;
  try {
    const last = (state.session.readings || []).at(-1);
    await api('POST', '/api/adjust', { changes, correction });
    await refresh();
    const p = state.step && state.step.kind === 'read' && state.step.patch;
    if (thenRead && p && last && p.level === last.level && (p.color || '') === (last.color || '')) readSoon();
  } catch (e) { showError(e); }
  saving = false;
}

$('free-save').addEventListener('click', async () => {
  const control = $('free-control').value.trim();
  const value = Number($('free-value').value);
  if (!control || $('free-value').value.trim() === '') return;
  try {
    await api('POST', '/api/adjust', { control, value, correction: $('free-fix').checked });
    $('free-fix').checked = false;
    $('free-control').value = '';
    $('free-value').value = '';
    await refresh();
  } catch (e) { showError(e); }
});

// endSession goes back to Setup, filled in with what the TV has now.
async function endSession(page) {
  try {
    // Start the next session from where this one left the TV.
    const { controls, setup } = state.session;
    await api('POST', '/api/session/close');
    await refresh();
    fillAnswers({ ...setup, controls });
    const f = $('setup-form').elements;
    const gamma = /^\s*gamma\s*(\/[^:]*)?:/i;
    const [, now] = Object.entries(setup.settings || {}).find(([k]) => gamma.test(k + ':')) || [];
    if (now) {
      const lines = f.settings.value.split('\n');
      const i = lines.findIndex((l) => gamma.test(l));
      if (i < 0) lines.push(`Gamma: ${now}`);
      else lines[i] = `${lines[i].slice(0, lines[i].indexOf(':'))}: ${now}`;
      f.settings.value = lines.join('\n');
    }
    $('kept-values').hidden = false;
    if (page) reviewing = false;
    goToPage(page || (setupPages().includes('values') ? 'values' : 'ready'));
  } catch (e) { showError(e); }
}
$('end').addEventListener('click', () => endSession());
$('end-other').addEventListener('click', () => endSession('device'));
$('end-quit').addEventListener('click', () => $('quit').click());

function renderLog() {
  const s = state.session;
  const items = [];
  for (const r of s.readings || []) {
    const li = el('li', {}, el('b', { text: readingName(r) }), ` read in ${r.phase.replace(/^color:.*/, 'color').replace(/^fine:.*/, 'fine-tuning').replace(/^prep:.*/, 'guided setup')}: error ${fmt(r.eval.de)}, ${fmt(r.xyz.Y, 2)} nits`);
    if ((state.redo || []).includes(r.id)) {
      const b = el('button', { type: 'button', class: 'secondary small', 'data-id': r.id, 'aria-label': `Redo ${readingName(r)}`, text: 'Redo' });
      b.addEventListener('click', redo);
      li.append(b);
    }
    items.push({ t: r.time, node: li });
  }
  for (const a of s.adjustments || []) {
    items.push({ t: a.time, node: el('li', {}, el('b', { text: a.control }), ` ${a.choiceAfter ? `${a.choiceBefore ? a.choiceBefore + ' → ' : 'set to '}${a.choiceAfter}` : `${a.new ? 'set to ' : `${a.before} → `}${a.after}`}${a.suggested ? ' (as suggested)' : ''}${a.recorded !== undefined ? ` (corrected from ${a.recorded})` : ''}`) });
  }
  items.sort((a, b) => (a.t < b.t ? 1 : -1));
  $('log').replaceChildren(...items.slice(0, 60).map((i) => i.node));
}

// ---------- Report ----------

let reportFor = '';
let lastReport = null;
const reportKey = (s) => s.id + ':' + s.readings.map((r) => r.id).join() + JSON.stringify([s.start, s.end]);
async function loadReport() {
  const s = state.session;
  const key = reportKey(s);
  if (reportFor === key) return;
  reportFor = key;
  lastReport = null;
  try {
    const rep = await api('GET', '/api/report');
    if (reportFor !== key) return;
    lastReport = rep;
    renderReport(rep);
    if (state.session && state.step.kind === 'done') renderHeading(state.step, state.session);
  } catch (e) { showError(e); }
}

const renderReport = (rep) => $('report').replaceChildren(...reportCards(rep, state.session.setup));

// reportCards are the settings and the measurements of one session. past: it is
// looked up later (results.js).
function reportCards(rep, su, past) {
  const card = el('div', { class: 'card' }, el('h3', { text: 'Grayscale, before and after' }));
  card.append(summary(rep, rep.before, rep.after, 'steps'), chart(rep));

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
      el('td', { text: a && a.targetY ? (a.lumErrPct >= 0 ? '+' : '') + fmt(a.lumErrPct) + '%' : '–' })));
  }
  card.append(numbersBox('Gray numbers', table));
  const flagged = rep.rows.filter((r) => r.note);
  if (flagged.length) card.append(el('ul', { class: 'hint' }, ...flagged.map((r) => el('li', {}, el('b', { text: r.name }), ': ' + r.note))));
  for (const n of rep.advice || []) card.append(el('p', { text: n }));
  for (const n of rep.notes || []) card.append(el('p', { class: 'hint', text: n }));

  const changes = el('div', { class: 'card' }, el('h3', { text: past ? 'Settings at the end' : 'Settings to keep' }));
  const end = rep.end ? rep.end.controls : {};
  const start = rep.start.controls || {};
  const list = el('ul', { class: 'log all' });
  // A monitor's controls may not have been at 0, so there it takes a known value.
  const value = (c) => `${end[c]}${(start[c] || 0) !== end[c] && (c in start || !su.monitor) ? ` (was ${start[c] || 0})` : ''}`;
  const colorControls = COLORS.flatMap((c) => COLOR_PARTS.map((p) => `${c} ${p}`));
  const levels = [...new Set(Object.keys(end).map((c) => /^(?:Red|Green|Blue) ([\d.]+)%$/.exec(c)).filter(Boolean).map((m) => m[1]))].sort((a, b) => b - a);
  const fineControls = levels.flatMap((l) => ['Red', 'Green', 'Blue'].map((c) => `${c} ${l}%`));
  const known = [...PICTURE, ...CONTROLS, ...MONITOR_RGB, ...colorControls, ...fineControls];
  const others = Object.keys(end).filter((c) => !known.includes(c)).sort();
  for (const c of [...PICTURE, ...CONTROLS, ...MONITOR_RGB, ...others]) {
    if (c in end) list.append(el('li', {}, el('b', { text: c }), ` ${value(c)}`));
  }
  const was = rep.start.settings || {};
  const guided = su.guided; // then the app knows them all
  const picture = Object.entries((rep.end && rep.end.settings) || {});
  if (guided && rep.end && rep.end.preset) picture.push(['Color temperature', rep.end.preset]);
  for (const [k, v] of picture) {
    if (k === 'Color temperature' || (v && guided && v === was[k])) list.prepend(el('li', {}, el('b', { text: k }), ` ${v}`));
    else if (v !== (was[k] || '')) list.prepend(el('li', {}, el('b', { text: k }), ` ${v}${was[k] ? ` (was ${was[k]})` : ''}`));
  }
  for (const l of levels) {
    list.append(el('li', {}, el('b', { text: `${l}% gray` }), ' ' + ['Red', 'Green', 'Blue'].map((c) => `${c} ${`${c} ${l}%` in end ? value(`${c} ${l}%`) : 0}`).join(' · ')));
  }
  for (const c of COLORS) {
    if (!(`${c} Hue` in end)) continue;
    list.append(el('li', {}, el('b', { text: c }), ' ' + COLOR_PARTS.filter((p) => `${c} ${p}` in end).map((p) => `${p} ${value(`${c} ${p}`)}`).join(' · ')));
  }
  changes.append(list, el('p', { class: 'hint', text: (past ? '' : `Write these down or take a photo of the ${su.monitor ? 'monitor' : 'TV'}'s menu. `) + 'Each input and picture mode keeps its own settings.' }));
  // The settings first: they are what to write down.
  return [...(rep.end ? [changes] : []), card, ...(rep.colorRows ? [colorCard(rep)] : [])];
}

const numbersBox = (label, ...inside) => el('details', {}, el('summary', { text: 'Show the numbers' }), el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': label }, ...inside));

function summary(rep, before, after, noun) {
  const sum = el('div', { class: 'summary' });
  for (const [label, sm] of [['Before', before], ['After', after]]) {
    if (!sm) continue;
    sum.append(el('div', {},
      el('span', { class: 'hint', text: label }),
      el('b', { class: deClass(sm.avgDE, rep.passDE), text: fmt(sm.avgDE) }),
      el('span', { class: 'hint', text: `average error · worst ${fmt(sm.maxDE)} · ${sm.passed} of ${sm.count} ${noun} under ${fmt(rep.passDE)}` })));
  }
  return sum;
}

function colorCard(rep) {
  const card = el('div', { class: 'card' }, el('h3', { text: 'Colors, before and after' }),
    summary(rep, rep.colorBefore, rep.colorAfter, 'colors'));
  const rows = rep.colorRows.filter((r) => r.scored);
  if (rows.some((r) => r.before || r.after)) card.append(colorChart(rows));
  const off = (e) => e ? `${fmt(e.hueDeg || 0)}° / ${fmt(e.satPct || 0)}% / ${fmt(e.lumErrPct || 0)}%` : '–';
  const table = el('table', {}, el('tr', {},
    ...['Color', 'Error before', 'Error after', 'Off before', 'Off after'].map((h) => el('th', { text: h }))));
  for (const r of rows) {
    table.append(el('tr', {},
      el('td', { text: r.name }),
      el('td', { class: r.before ? deClass(r.before.de, rep.passDE) : '', text: r.before ? fmt(r.before.de) : '–' }),
      el('td', { class: r.after ? deClass(r.after.de, rep.passDE) : '', text: r.after ? fmt(r.after.de) : '–' }),
      el('td', { text: off(r.before) }),
      el('td', { text: off(r.after) })));
  }
  card.append(numbersBox('Color numbers', table, el('p', { class: 'hint', text: 'Off: hue / saturation / brightness against the target.' })));
  return card;
}

// colorChart plots each color's CIE 1931 x, y: where it should be, where it
// was, and where it is now.
const colorChart = (rows) => fluid((width) => {
  const ns = 'http://www.w3.org/2000/svg';
  const w = width, h = Math.round(Math.min(400, width * 0.85)), pad = 40, x0 = 0.1, x1 = 0.75, y0 = 0, y1 = 0.75;
  const X = (v) => pad + (v - x0) / (x1 - x0) * (w - pad * 2);
  const Y = (v) => h - pad - (v - y0) / (y1 - y0) * (h - pad * 2);
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', `0 0 ${w} ${h}`);
  svg.setAttribute('width', w);
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', 'Chromaticity of each color before and after, against its target. The table below has the numbers.');
  const mk = (tag, attrs, text, parent = svg) => {
    const e = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
    if (text) e.textContent = text;
    parent.append(e);
    return e;
  };
  for (let v = 0.2; v < 0.75; v += 0.2) {
    mk('line', { x1: X(v), x2: X(v), y1: Y(y0), y2: Y(y1), stroke: 'var(--line)' });
    mk('text', { x: X(v), y: h - pad + 16, 'text-anchor': 'middle' }, v.toFixed(1));
    mk('line', { x1: X(x0), x2: X(x1), y1: Y(v), y2: Y(v), stroke: 'var(--line)' });
    mk('text', { x: pad - 6, y: Y(v) + 4, 'text-anchor': 'end' }, v.toFixed(1));
  }
  mk('text', { x: X(x1), y: h - pad + 16, 'text-anchor': 'end' }, 'CIE x');
  mk('text', { x: pad - 6, y: Y(y1) + 4, 'text-anchor': 'end' }, 'CIE y');
  const target = (r) => { const e = r.after || r.before; return e && [X(e.targetX), Y(e.targetYc)]; };
  const tri = ['Red', 'Green', 'Blue'].map((c) => rows.find((r) => r.color === c)).map((r) => r && target(r));
  if (tri.every(Boolean)) mk('polygon', { points: tri.map((p) => p.join(',')).join(' '), fill: 'none', stroke: 'var(--muted)', 'stroke-width': 1 });
  const cy = Y(0.329);
  for (const r of rows) {
    const t = target(r);
    if (!t) continue;
    const g = mk('g', {});
    const parts = [];
    const pts = [['before', r.before, '#8d8d8d'], ['after', r.after, 'var(--accent)']].filter((p) => p[1]);
    if (pts.length === 2) mk('line', { x1: X(r.before.x), y1: Y(r.before.yc), x2: X(r.after.x), y2: Y(r.after.yc), stroke: 'var(--muted)', 'stroke-width': 1 }, '', g);
    mk('rect', { x: t[0] - 7, y: t[1] - 7, width: 14, height: 14, fill: 'none', stroke: 'var(--text)', 'stroke-width': 1.5 }, '', g);
    for (const [name, e, fill] of pts) {
      mk('circle', { cx: X(e.x), cy: Y(e.yc), r: 4.5, fill, stroke: 'var(--panel)', 'stroke-width': 1.5 }, '', g);
      parts.push(`${name}: error ${fmt(e.de)}, x ${fmt(e.x, 4)} y ${fmt(e.yc, 4)}`);
    }
    mk('text', { x: t[0] + 14, y: t[1] + (t[1] < cy ? -10 : 18) }, r.color, g);
    mk('circle', { cx: t[0], cy: t[1], r: 22, fill: 'transparent' }, '', g);
    mk('title', {}, `${r.name}, target x ${fmt((r.after || r.before).targetX, 4)} y ${fmt((r.after || r.before).targetYc, 4)}\n${parts.join('\n')}`, g);
  }
  // Legend, in a row above the chart.
  [['rect', 'target'], ['#8d8d8d', 'before'], ['var(--accent)', 'after']].forEach(([k, label], i) => {
    const lx = pad + 10 + i * 76, ly = 8;
    if (k === 'rect') mk('rect', { x: lx - 6, y: ly - 6, width: 12, height: 12, fill: 'none', stroke: 'var(--text)', 'stroke-width': 1.5 });
    else mk('circle', { cx: lx, cy: ly, r: 4.5, fill: k });
    mk('text', { x: lx + 14, y: ly + 4 }, label);
  });
  return svg;
});

// fluid draws a chart at the real width of its box, so that the text in it is
// as large on a phone as on a laptop.
function fluid(draw) {
  const box = el('div', { class: 'plot chart' });
  box.draw = () => {
    if (!box.clientWidth) return;
    box.drawnAt = box.clientWidth;
    box.replaceChildren(draw(box.clientWidth));
  };
  plotSizes.observe(box); // also draws it once it is on the page
  return box;
}

const chart = (rep) => fluid((width) => {
  const ns = 'http://www.w3.org/2000/svg';
  const w = width, h = 180, pad = 28;
  const rows = rep.rows;
  const maxDE = Math.max(rep.passDE * 1.5, ...rows.flatMap((r) => [r.before ? r.before.de : 0, r.after ? r.after.de : 0]));
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', `0 0 ${w} ${h + 24}`);
  svg.setAttribute('width', w);
  svg.setAttribute('role', 'img');
  svg.setAttribute('aria-label', 'Error of each gray step before and after. The numbers are in the table below.');
  const mk = (tag, attrs) => { const e = document.createElementNS(ns, tag); for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v); svg.append(e); return e; };
  const y = (v) => h - (v / maxDE) * (h - pad) ;
  const bw = (w - pad * 2) / rows.length;
  mk('line', { x1: pad, x2: w - pad, y1: y(rep.passDE), y2: y(rep.passDE), stroke: 'var(--muted)', 'stroke-dasharray': '4 4' });
  rows.forEach((r, i) => {
    const x = pad + i * bw;
    if (r.before) mk('rect', { x: x + bw * 0.12, width: bw * 0.36, y: y(r.before.de), height: h - y(r.before.de), fill: 'var(--chart-before)' });
    if (r.after) mk('rect', { x: x + bw * 0.52, width: bw * 0.36, y: y(r.after.de), height: h - y(r.after.de), fill: 'var(--accent)' });
    const t = mk('text', { x: x + bw / 2, y: h + 16, 'text-anchor': 'middle' });
    if (bw > 34 || r.level % 20 === 0) t.textContent = r.level + '%';
  });
  const key = (x, fill, text) => { mk('rect', { x, y: 3, width: 10, height: 10, fill }); mk('text', { x: x + 15, y: 12 }).textContent = text; };
  key(pad, 'var(--chart-before)', 'before');
  key(pad + 70, 'var(--accent)', 'after');
  mk('line', { x1: pad + 128, x2: pad + 146, y1: 8, y2: 8, stroke: 'var(--muted)', 'stroke-dasharray': '4 4' });
  mk('text', { x: pad + 152, y: 12 }).textContent = `target ${fmt(rep.passDE)}`;
  return svg;
});

bindStage();
bindSetup();
bindVideo();
refresh();
