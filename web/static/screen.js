'use strict';

// Patterns on the screen being calibrated, for computer monitors. The page
// goes full screen with the pattern in the middle, waits for the monitor to
// settle, reads it, and carries on to the next one. When there is something
// for the user to do, the step card comes up beside the pattern.
//
// It runs in the app's own window or in a second one (#patterns) that is moved
// to the monitor. Only the page showing the patterns takes readings, because
// only it knows what is on the screen. Uses the helpers in app.js.

const SETTLE = 1500; // ms after the picture changed; slow panels need a while in the dark
const SETTLE_SAME = 400; // ms when the same pattern is read again
const MENU_SECONDS = 5; // to close the monitor's menu after a change

// null, or phase: move (window not on the monitor yet), ready (checks before
// the first reading), run, paused. touched: the card was up, so the menu may
// be as well.
let stage = null;
let driving = false;
let wakeLock = null; // keeps the screen from going to sleep
let shownPatch = '';
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));
const secondWindow = () => location.hash === '#patterns';

// Two pages reading at once would read each other's patterns.
const stages = 'BroadcastChannel' in window ? new BroadcastChannel('easy-calibrate-patterns') : null;
if (stages) stages.onmessage = () => pause('The patterns were opened in another window.');

function openStage(phase) {
  stage = { phase, touched: true, count: 0, message: '' };
  document.body.classList.add('stage');
  $('stage').hidden = false;
}

// isFull is also true for the browser's own full screen (F11).
const isFull = () => !!document.fullscreenElement || media('(display-mode: fullscreen)');

async function fullScreen(phase) {
  try {
    if (!isFull()) await document.documentElement.requestFullscreen();
  } catch (e) { console.warn(e); }
  if (!isFull()) { showError('The browser did not allow full screen. Press F11, then the button again.'); return; }
  showError(null);
  openStage(phase);
  if (phase === 'run') takeOver();
  render();
  await stayAwake();
}

// takeOver has any other page that is showing patterns pause.
function takeOver() { if (stages) stages.postMessage('mine'); }

async function stayAwake() {
  if (!navigator.wakeLock || (wakeLock && !wakeLock.released)) return;
  try { wakeLock = await navigator.wakeLock.request('screen'); } catch { return; /* the screen may go to sleep */ }
  if (!stage) letSleep(); // closed in the meantime
}
function letSleep() {
  if (wakeLock) wakeLock.release();
  wakeLock = null;
}

function closeStage() {
  if (!stage) return;
  stage = null;
  letSleep();
  document.body.classList.remove('stage', 'reading');
  $('stage').hidden = $('stage-card').hidden = true;
  if (document.fullscreenElement) document.exitFullscreen();
  if (secondWindow()) { window.close(); location.hash = ''; }
  render();
  window.scrollTo(0, 0);
}

function pause(message) {
  if (!stage || (stage.phase !== 'run' && stage.phase !== 'paused')) return;
  stage.phase = 'paused';
  stage.message = message;
  stage.touched = true;
  renderStage();
}

function fullScreenChanged() {
  if (isFull() || !stage) return;
  if (stage.phase === 'run') pause('The patterns are no longer full screen, so the app stopped reading.');
  else if (stage.phase === 'ready' && secondWindow()) { stage.phase = 'move'; renderStage(); } else if (stage.phase === 'ready') closeStage();
}
document.addEventListener('fullscreenchange', fullScreenChanged);
document.addEventListener('visibilitychange', () => {
  if (document.hidden && stage && stage.phase === 'run') pause('The patterns were hidden, so the app stopped reading.');
});

// ---------- What would spoil the readings ----------

const media = (q) => window.matchMedia(q).matches;

// patchTrue says whether the page really has the color it was given.
function patchTrue() {
  const want = $('patch').dataset.rgb;
  return !want || getComputedStyle($('patch')).backgroundColor === want;
}

// problems are what the browser can see. It can't see everything, so the
// list in checks() asks for the rest.
function problems() {
  const out = [];
  if (media('(dynamic-range: high)')) out.push('This screen seems to be in HDR mode. Turn HDR off: in HDR mode, normal colors are shown in another way than they are without it.');
  if (media('(color-gamut: p3)')) out.push('The browser seems to be adapting colors to this screen, probably because of a color profile. Set the profile to sRGB, as below.');
  if (media('(forced-colors: active)') || media('(inverted-colors: inverted)') || !patchTrue()) out.push('Something is changing the colors of web pages, such as a contrast theme or a browser extension. Turn it off for this page.');
  return out;
}

function checks() {
  const ua = navigator.userAgent;
  const own = /Windows/.test(ua) ? [
    'Night light and HDR are off: Settings › System › Display.',
    'The color profile is sRGB, and “Automatically manage color for apps” is off: Settings › System › Display › Color profile.',
  ] : /Mac/.test(ua) ? [
    'Night Shift, True Tone and automatic brightness are off: System Settings › Displays.',
    'The color profile is “sRGB IEC61966-2.1”: System Settings › Displays.',
  ] : ['Night light and HDR are off, and the screen has no color profile, or sRGB.'];
  return [...own,
    'Apps that change the screen color, such as f.lux, are closed.',
    "The monitor's own local dimming, dynamic contrast and low blue light are off.",
    'Windows that stay on top, such as OSD Sidekick, are away from the square.'];
}
window.matchMedia('(display-mode: fullscreen)').addEventListener('change', fullScreenChanged);
for (const q of ['(dynamic-range: high)', '(color-gamut: p3)', '(forced-colors: active)']) {
  window.matchMedia(q).addEventListener('change', () => { if (stage && stage.phase === 'ready') renderStage(); });
}

// ---------- Showing and reading ----------

function showPatch() {
  const p = state.step.patch;
  const box = $('patch');
  let rgb = 'rgb(128, 128, 128)'; // while the meter is put in place
  if (stage.phase === 'run' || stage.phase === 'paused') {
    if (!p || !p.rgb) return; // keep the last one up
    rgb = `rgb(${p.rgb.join(', ')})`;
  }
  box.dataset.rgb = rgb;
  box.style.backgroundColor = rgb;
}

const newestWarning = () => {
  const id = (state.redo || [])[0];
  const r = id && state.session.readings.find((x) => x.id === id);
  return !!(r && r.warning && warningSeen !== warningKey(id));
};
const showing = () => !!(stage && stage.phase === 'run' && isFull() && !document.hidden);
const canRead = () => showing() && state.session && state.step.kind === 'read' && !newestWarning();

async function drive() {
  if (driving || !canRead()) return;
  driving = true;
  try {
    while (canRead()) {
      const { patch } = state.step;
      const key = patch.rgb.join();
      showPatch();
      for (stage.count = stage.touched ? MENU_SECONDS : 0; stage && stage.count > 0; stage.count--) {
        renderStage();
        await sleep(1000);
        if (!canRead()) break;
      }
      if (!canRead()) break;
      const same = !stage.touched && shownPatch === key;
      stage.touched = false;
      renderStage();
      await new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)));
      await sleep(same ? SETTLE_SAME : SETTLE);
      if (!canRead()) break;
      // Something was redone or changed in the other window meanwhile.
      if (state.step.patch.rgb.join() !== key) continue;
      if (!patchTrue()) { pause('Something is changing the colors of web pages, such as a browser extension. Turn it off for this page.'); break; }
      const r = await api('POST', '/api/read', { level: patch.level, color: patch.color });
      shownPatch = key;
      // Full screen ended or the window was covered while the meter was reading.
      if (!showing()) await api('POST', '/api/redo', { id: r.id });
      await refresh();
    }
  } catch (e) {
    showError(e);
    pause('The last reading failed.');
  } finally {
    driving = false;
    if (stage) stage.count = 0;
    renderStage();
  }
}

// ---------- The card beside the pattern ----------

// renderStage is called after every render. It shows the pattern and the card
// for what comes next, and starts reading when nothing is in the way.
function renderStage() {
  if (secondWindow() && !stage && state.session && state.session.setup.monitor) openStage('move');
  if (!stage) return;
  if (!state.session || !state.session.setup.monitor) { closeStage(); return; }
  showPatch();
  const { phase, count } = stage;
  const done = state.step.kind === 'done';
  const reading = phase === 'run' && !count && canRead();
  if (!reading && !count && phase === 'run') stage.touched = true;
  document.body.classList.toggle('reading', reading);
  $('patch-text').hidden = phase === 'run' || phase === 'paused';
  const card = $('stage-card');
  const own = phase !== 'run' || done || count > 0;
  card.hidden = !own;
  document.querySelector('#guided .card.step').classList.toggle('off-stage', own || newestWarning());
  $('warning').classList.toggle('off-stage', own);
  if (own) renderStageCard(card, done, count);
  if (reading || count) drive();
}

function renderStageCard(card, done, count) {
  const found = stage.phase === 'ready' ? problems() : [];
  const key = JSON.stringify([stage.phase, stage.message, done, count, found]);
  if (card.dataset.for === key && card.children.length) return;
  card.dataset.for = key;
  const say = (title, ...rest) => card.replaceChildren(el('h2', { text: title }), ...rest);
  const buttons = (...bs) => el('div', { class: 'adjust-row' }, ...bs);
  const leave = button('Leave', 'secondary', closeStage);
  if (stage.phase === 'move') {
    say('Move this window to the monitor', el('p', { text: 'Drag it onto the monitor you are calibrating, then press the button. You can make the changes from either window.' }),
      buttons(button('Full screen', 'primary', () => fullScreen('ready')), leave));
  } else if (done) {
    say('All measured', el('p', { text: 'You can take the meter off. The report shows the grays and colors before and after.' }),
      buttons(button('See the report', 'primary', closeStage)));
  } else if (stage.phase === 'ready') {
    say('Put the meter on the square',
      el('p', { text: 'Lay it flat against the screen, in the middle of the square. From then on, the app changes the pattern and reads it by itself.' }),
      ...found.map((t) => el('p', { class: 'warn', role: 'alert', text: t })),
      el('p', {}, el('b', { text: 'Check these first, or the readings will be off:' })),
      el('ul', { class: 'hint' }, ...checks().map((t) => el('li', { text: t }))),
      buttons(button(found.length ? 'Start anyway' : 'Start reading', 'primary', () => { stage.phase = 'run'; takeOver(); render(); }), leave),
      el('p', { class: 'hint', text: 'Press Esc at any time to stop.' }));
  } else if (stage.phase === 'paused') {
    say('Paused', el('p', { text: stage.message + ' Nothing is lost.' }),
      buttons(button('Carry on', 'primary', () => fullScreen('run')), leave));
  } else {
    say(`Reading in ${count}`, el('p', { text: "Close the monitor's menu, and keep the mouse still." }));
  }
}

// bindStage is called by app.js, which loads after this file.
function bindStage() {
  $('stage-here').addEventListener('click', () => fullScreen('ready'));
  $('stage-window').addEventListener('click', () => {
    window.open(location.pathname + '#patterns', 'easy-calibrate-patterns', 'popup,width=900,height=640');
  });
}
