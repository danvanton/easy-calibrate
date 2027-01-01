'use strict';

// "What kind of screen is it?" in Setup: what the meter should be set to, as
// its own setting for that kind of screen or as a correction file. Without an
// answer it stays at its usual setting. Uses the helpers in app.js.

const realMeter = () => $('setup-form').meterKind.value === 'spotread';
const screenAnswer = () => $('setup-form').screenType.value;
const tileOf = (v) => document.querySelector(`[name=screenType][value="${v}"]`);
const screenLabel = (v) => (v ? tileOf(v).closest('.tile').querySelector('b').textContent : '');

let meterTypes = null; // what the meter can be set to, once it has answered
let typesError = '';
let typesAsked = 0;
let typesPending = null; // the newest question to the meter, while it hasn't answered
let typeByHand = false; // picked from the meter's own list
let screenByHand = false; // answered, so a suggestion no longer changes it
let fileName = ''; // what the correction file says it is for
let modelScreen = null; // what is known about the model typed in Setup
let pcScreen = null; // and about the monitor on this computer
let lastUsed = null; // what the calibration Setup was filled in from was measured with

const advice = () => (hdrChosen() ? pcScreen : modelScreen);

// ---------- The answer ----------

// suggestScreen fills in what is known about the model, until it is answered.
function suggestScreen() {
  const a = advice();
  for (const t of document.querySelectorAll('[name=screenType]')) {
    t.closest('.tile').querySelector('.tag').hidden = !(a && a.type === t.value);
  }
  if (!screenByHand) tileOf(a ? a.type : '').checked = true;
  matchType();
  renderScreenType();
}

// matchType sets the meter to its own setting for that kind of screen, if it
// has one.
function matchType() {
  if (!typeByHand) $('setup-form').displayType.value = (meterTypes && meterTypes.match[screenAnswer()]) || '';
}

// setModelScreen is called with what the app knows about the model.
function setModelScreen(tv) {
  const was = modelScreen && modelScreen.name;
  modelScreen = tv && tv.screen ? { ...tv.screen, name: tv.name } : null;
  if (was && was !== (modelScreen && modelScreen.name)) forgetScreen();
  suggestScreen();
}

// forgetScreen is for when another screen is calibrated.
function forgetScreen() {
  screenByHand = typeByHand = false;
  lastUsed = null;
  setFile('', '');
}

function setFile(path, name) {
  $('setup-form').correction.value = path;
  fileName = name;
}

// screenRequest is the part of the meter's settings that this page decides.
function screenRequest() {
  const f = $('setup-form');
  if (!realMeter()) return { screen: '', displayType: '', typeName: '', correction: '' };
  const correction = f.correction.value.trim();
  const displayType = correction && !typeByHand ? '' : f.displayType.value; // the file replaces it
  return { screen: screenAnswer(), displayType, typeName: displayType ? f.displayType.selectedOptions[0].textContent : '', correction };
}

const baseName = (path) => path.split(/[\\/]/).pop();
// usedAs puts that in words, for the list of answers and for a saved profile.
function usedAs(su) {
  const how = su.correction ? `correction file ${baseName(su.correction)}` : su.typeName || (su.displayType ? `setting ${su.displayType}` : "the meter's usual setting");
  return [su.screen && screenLabel(su.screen), how].filter(Boolean).join(', ');
}

// fillScreen takes over what an earlier calibration was measured with. The
// model is looked up after it.
function fillScreen(su) {
  forgetScreen();
  modelScreen = null;
  if (su.meterKind === 'spotread') {
    screenByHand = true;
    tileOf(su.screen || '').checked = true;
    if (state.local && su.correction) setFile(su.correction, baseName(su.correction));
    if (su.displayType) {
      const sel = $('setup-form').displayType;
      sel.append(el('option', { value: su.displayType, text: su.typeName || su.displayType }));
      sel.value = su.displayType;
      typeByHand = true;
    }
    lastUsed = su;
  }
  meterTypes = null;
}

// ---------- The meter's own list ----------

function loadMeterTypes() {
  const mine = askMeterTypes().finally(() => { if (typesPending === mine) typesPending = null; });
  typesPending = mine;
  return mine;
}

// meterReady waits until the app knows what the meter can be set to. Without
// that, a calibration started quickly would be read with the usual setting.
async function meterReady(button) {
  if (!realMeter() || (!typesPending && meterTypes && meterTypes.meter)) return;
  const text = button.textContent;
  button.disabled = true;
  button.textContent = 'Asking the meter…';
  try {
    if (!typesPending) loadMeterTypes();
    while (typesPending) await typesPending;
  } finally {
    button.disabled = false;
    button.textContent = text;
  }
}

async function askMeterTypes() {
  const ask = ++typesAsked, f = $('setup-form');
  let found = null, err = '';
  if (!meterTypes) { typesError = ''; renderScreenType(); }
  try {
    found = await api('POST', '/api/meter/types', { path: f.spotreadPath.value.trim() });
  } catch (e) { err = e.message; }
  if (ask !== typesAsked) return;
  meterTypes = found || { meter: '', types: [], match: {}, files: false };
  typesError = err;
  const sel = f.displayType, was = sel.value, name = sel.selectedOptions[0].textContent;
  sel.replaceChildren(el('option', { value: '', text: "The meter's usual setting" }), ...meterTypes.types.map((t) => el('option', { value: t.sel, text: t.name })));
  if (typeByHand && was) {
    // The letters can change when settings are added, the names don't.
    const same = meterTypes.types.find((t) => t.name === name) || (name === was && meterTypes.types.find((t) => t.sel === was));
    if (same) sel.value = same.sel;
    else if (!meterTypes.meter) { sel.append(el('option', { value: was, text: name })); sel.value = was; } else typeByHand = false;
  }
  matchType();
  renderScreenType();
  render(); // the list of answers has it too
}

// loadPCScreen looks up the monitor on this computer, for the ways that don't
// ask for the model.
async function loadPCScreen() {
  const ds = state.local && state.hdr && state.hdr.supported
    ? await api('GET', '/api/hdr/displays?' + (hdrOn() ? '' : 'sdr=1')).catch(() => []) : [];
  const known = (await Promise.all(ds.map((d) => api('GET', '/api/tv?name=' + encodeURIComponent(d.name)).catch(() => null)))).filter((t) => t && t.screen);
  pcScreen = known.length === 1 ? { ...known[0].screen, name: known[0].name } : null;
  suggestScreen();
}

function openScreenType() {
  loadMeterTypes();
  if (hdrChosen()) loadPCScreen(); else suggestScreen();
}

// Settings the maker's own software would add.
const VENDOR = { Spyder4: ['led', 'ccfl'], Spyder5: ['led', 'ccfl'], i1D3: ['led', 'wide', 'ccfl'] };
const METERS = { i1D3: 'Display Pro' }; // ArgyllCMS's short name isn't on the box

// ---------- What it says ----------

function renderScreenType() {
  const f = $('setup-form'), a = advice(), t = meterTypes, answer = screenAnswer();
  $('screen-advice').hidden = !a;
  if (a) $('screen-advice').textContent = `Suggested for the ${a.name}: ${screenLabel(a.type)}. ${a.why}`;

  const file = f.correction.value.trim(), box = $('screen-meter');
  const name = t && t.meter ? 'Your ' + (METERS[t.meter] || t.meter) : 'The meter';
  const says = [];
  const say = (...kids) => says.push(el('p', {}, ...kids));
  let needsFile = false;
  if (!t) say('Asking the meter what it can be set to…');
  else if (typesError) say(typesError, ' ', button('Look again', 'link', loadMeterTypes));
  else if (!t.meter) say('No meter found. Plug it in to see what it can be set to. ', button('Look again', 'link', loadMeterTypes));
  else if (t.other) say(el('b', { text: 'More than one meter is plugged in.' }), ` The app reads the ${METERS[t.meter] || t.meter}. Unplug the others to be sure. `, button('Look again', 'link', loadMeterTypes));
  if (file) {
    say(`${name} will use the correction file for “${fileName || baseName(file)}”. `, button('Remove it', 'link', () => { setFile('', ''); renderScreenType(); }));
    if (t && t.meter && !t.files) say(el('b', { text: "This meter can't use such a file." }), ' Remove it, or readings will fail.');
  } else if (f.displayType.value) {
    say(typeByHand ? `${name} will use “${f.displayType.selectedOptions[0].textContent}”.` : `${name} has a setting for this, and will use it: “${f.displayType.selectedOptions[0].textContent}”.`);
  } else if (answer && t && t.meter) {
    const add = (VENDOR[t.meter] || []).includes(answer);
    needsFile = t.files;
    say(`${name} has no setting for this yet, so it uses its usual one. That works, but colors can be a little off.`);
    if (add) say("The maker's software has one. ", button('Add it on the Meter screen', 'link', () => { $('meter-setup').open = true; goToPage('meter'); }));
    else if (t.files) say('A correction file for your model makes it more accurate.');
  } else if (t || !answer) say(`${name} will use its usual setting.`);
  if (lastUsed && usedAs(lastUsed) !== usedAs(screenRequest())) {
    say(el('b', { text: `Last time it was ${usedAs(lastUsed)}.` }), " Readings taken with different screen types can't be compared.");
  }
  const text = says.map((p) => p.textContent).join('\n');
  if (box.dataset.for !== text) { // it is read out when it changes
    box.dataset.for = text;
    box.replaceChildren(...says);
  }

  $('correction-file').hidden = !state || !state.local || !!(t && t.meter && !t.files);
  if (needsFile && !$('correction-file').dataset.opened) { $('correction-file').open = true; $('correction-file').dataset.opened = 'yes'; }
  $('correction-where').replaceChildren(...(a && a.type === answer && a.files
    ? [a.files + ' ', el('a', { href: a.filesUrl, target: '_blank', rel: 'noopener noreferrer', text: 'Open the database' })]
    : ['Owners share them in ', el('a', { href: 'https://colorimetercorrections.displaycal.net/', target: '_blank', rel: 'noopener noreferrer', text: "DisplayCAL's database" }), '. Look for your exact model, with the type CCSS.']));
}

// bindScreenType is called by bindSetup.
function bindScreenType() {
  const f = $('setup-form');
  for (const t of document.querySelectorAll('[name=screenType]')) {
    t.closest('.tile').querySelector('b').after(el('span', { class: 'tag', text: 'Suggested', hidden: '' }));
    t.addEventListener('change', () => {
      screenByHand = true;
      typeByHand = false;
      setFile('', ''); // it was for the other kind
      matchType();
      renderScreenType();
    });
  }
  f.displayType.addEventListener('change', () => { typeByHand = true; renderScreenType(); });
  f.correction.addEventListener('change', () => { fileName = ''; renderScreenType(); });
  $('correction-pick').addEventListener('change', async (ev) => {
    const [file] = ev.target.files;
    if (!file) return;
    showError(null);
    try {
      const res = await fetch('/api/meter/correction?name=' + encodeURIComponent(file.name), { method: 'POST', body: file });
      const c = await res.json();
      if (!res.ok) throw new Error(c.error);
      setFile(c.path, c.name);
    } catch (e) { showError(e); window.scrollTo(0, 0); }
    ev.target.value = ''; // so that the same file can be picked again
    renderScreenType();
  });
}
