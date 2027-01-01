'use strict';

// Saved profiles: the settings of one TV, input and picture mode, to refer
// back to, correct by hand, print, or start a new calibration from. The pages
// are #profiles, #profile/new, #profile/ID and #profile/ID/edit, so the back
// button works. Uses the helpers in app.js.

let startProfile = null; // the profile Setup was filled in from
let profilePageFor = '';

const setupName = (su) => [su.tv, su.pictureMode, su.format === 'sdr' ? 'SDR' : 'HDR'].filter(Boolean).join(', ');
const day = (t) => new Date(t).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' });

function button(text, cls, onclick) {
  const b = el('button', { type: 'button', class: cls, text });
  b.addEventListener('click', onclick);
  return b;
}

// attempt runs an action with errors shown at the top of the page.
async function attempt(f) {
  showError(null);
  try {
    return await f();
  } catch (e) {
    showError(e);
    window.scrollTo(0, 0);
    return null;
  }
}

function openPage(hash) {
  if (location.hash === hash) { profilePageFor = ''; render(); } else location.hash = hash;
}
window.addEventListener('hashchange', () => { showError(null); window.scrollTo(0, 0); refresh(); });

// renderProfiles shows the page named in the address, and says whether there
// is one. It leaves a page that is already up alone: it may be a form with
// unsaved typing.
function renderProfiles() {
  const [, kind, id, edit] = /^#(profiles?)(?:\/([\w-]+))?(\/edit)?$/.exec(location.hash) || [];
  const box = $('profiles');
  box.hidden = !kind;
  $('profiles-link').hidden = !!kind;
  if (!kind) { profilePageFor = ''; return false; }
  if (profilePageFor === location.hash) return true;
  const page = profilePageFor = location.hash;
  box.replaceChildren();
  attempt(() => api('GET', '/api/profiles')).then((list) => {
    if (!list || profilePageFor !== page) return;
    const p = list.profiles.find((x) => x.id === id);
    if (id === 'new') box.replaceChildren(profileForm(null));
    else if (p) box.replaceChildren(...(edit ? [profileForm(p)] : profileView(p, list.open)));
    else box.replaceChildren(...profileList(list, !!id));
    focusHeading();
  });
  return true;
}

function backLink(text, hash) { return el('p', { class: 'no-print' }, el('a', { href: hash, text: '‹ ' + text })); }

function profileList(list, missing) {
  const out = [backLink(list.open ? 'Back to the session' : 'Back to Setup', '#'), el('h2', { text: 'Saved profiles' })];
  if (missing) out.push(el('p', { text: 'That profile no longer exists.' }));
  if (list.session && !list.profiles.some((p) => p.sessionId === list.sessionId)) out.push(el('div', { class: 'card' }, saveForm(list)));
  if (!list.profiles.length) out.push(el('p', { class: 'hint', text: 'Nothing saved yet. A profile keeps every setting of one picture mode with its results, so you can put them back after a reset or an update.' }));
  for (const p of list.profiles) {
    const after = p.results && p.results.report.after;
    out.push(el('a', { class: 'card profile-link', href: '#profile/' + p.id }, el('b', { text: p.name }),
      el('span', { class: 'hint', text: [setupName(p.setup), day(p.created), after && `average error ${fmt(after.avgDE)}`].filter(Boolean).join(' · ') })));
  }
  out.push(button('Enter one by hand', 'secondary', () => openPage('#profile/new')));
  return out;
}

// saveForm asks for a name and saves the session as a profile.
function saveForm(list) {
  const name = el('input', { value: setupName(list.session), 'aria-label': 'Profile name' });
  const form = el('form', { class: 'adjust-row' }, name, el('button', { class: 'primary', text: 'Save profile' }));
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const b = form.querySelector('button');
    b.disabled = true;
    const p = await attempt(() => api('POST', '/api/profiles', { sessionId: list.sessionId, name: name.value }));
    b.disabled = false;
    if (p) { saveFor = ''; openPage('#profile/' + p.id); }
  });
  return el('div', {}, el('h3', { text: list.open ? 'Save these settings as a profile' : 'Save your last session as a profile' }),
    el('p', { class: 'hint', text: 'It keeps every setting and the results, to refer back to. You can correct it by hand later.' }), form);
}

// renderSaveProfile offers to save once the session is finished.
let saveFor = '';
async function renderSaveProfile(done) {
  const box = $('save-profile');
  const key = done ? state.session.id : '';
  if (!done) box.hidden = true;
  if (saveFor === key) return;
  saveFor = key;
  if (!done) return;
  const list = await attempt(() => api('GET', '/api/profiles'));
  if (!list || !list.session || saveFor !== key) { saveFor = ''; return; }
  const saved = list.profiles.filter((p) => p.sessionId === list.sessionId);
  box.hidden = false;
  box.replaceChildren(saved.length
    ? el('p', {}, 'Saved as ', el('a', { href: '#profile/' + saved[0].id, text: saved[0].name }), '. If you change more settings now, edit the profile to match.')
    : saveForm(list));
}

// ---------- One profile ----------

const SETTING_ORDER = ['backlight', 'brightness', 'contrast', 'color', 'gamma / st.2084', 'gamma', 'local dimming', 'energy saving', 'light sensor'];
function settingNames(settings) {
  const rank = (n) => { const i = SETTING_ORDER.indexOf(n.toLowerCase()); return i < 0 ? 99 : i; };
  return Object.keys(settings || {}).sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

// controlTables sorts the control values into the tables they have on the TV.
// Each is { title, cols, rows: [[label, control names…]] }.
function controlTables(controls) {
  const has = (c) => c in controls;
  const channels = ['Red', 'Green', 'Blue'];
  const levels = [...new Set(Object.keys(controls).map((c) => /^(?:Red|Green|Blue) ([\d.]+)%$/.exec(c)).filter(Boolean).map((m) => m[1]))].sort((a, b) => b - a);
  return [
    { title: 'White balance (2-point)', cols: ['Gain', 'Offset'], rows: channels.map((c) => [c, `${c} Gain`, `${c} Offset`]) },
    { title: 'White balance', cols: ['Value'], rows: channels.map((c) => [c, c]) },
    { title: 'White balance for each gray step', cols: channels, rows: levels.map((l) => [`${l}%`, ...channels.map((c) => `${c} ${l}%`)]) },
    { title: 'Color tuner', cols: COLOR_PARTS, rows: COLORS.map((c) => [c, ...COLOR_PARTS.map((p) => `${c} ${p}`)]) },
  ].filter((t) => t.rows.some((r) => r.slice(1).some(has)));
}
const otherControls = (controls, tables) => {
  const known = tables.flatMap((t) => t.rows.flat());
  return Object.keys(controls).filter((c) => !known.includes(c)).sort();
};

// changedSince lists the values that differ from the measured ones. A value
// that wasn't noted when measuring may well have been the same, so it doesn't
// count.
function changedSince(p) {
  if (!p.results || !p.results.report.after) return [];
  const differ = (now, was) => Object.keys(was || {}).filter((k) => (now || {})[k] !== was[k]);
  return [...differ(p.setup.settings, p.results.settings), ...differ(p.setup.controls, p.results.controls)];
}

function profileView(p, sessionOpen) {
  const su = p.setup, controls = su.controls || {};
  const tables = controlTables(controls);
  const list = el('ul', { class: 'log all' });
  const row = (k, v) => list.append(el('li', {}, el('b', { text: k }), ` ${v}`));
  if (su.preset) row('Color temperature', su.preset);
  for (const k of settingNames(su.settings)) row(k, su.settings[k]);
  if (p.results && su.meterKind === 'spotread') row('Measured as', usedAs(su));
  for (const c of otherControls(controls, tables)) row(c, controls[c]);

  const start = button('Start a calibration from this', 'primary', () => fillSetup(p));
  start.disabled = sessionOpen;
  let sure = false;
  const del = button('Delete', 'secondary', async () => {
    if (!sure) { sure = true; del.textContent = 'Really delete?'; return; }
    if (await attempt(() => api('POST', `/api/profiles/${p.id}/delete`))) { saveFor = ''; openPage('#profiles'); }
  });
  const card = el('div', { class: 'card' }, el('h2', { text: p.name }),
    el('p', { class: 'hint', text: [su.tv, su.pictureMode, su.format.toUpperCase(), su.input, `saved ${day(p.created)}`].filter(Boolean).join(' · ') }));
  if (p.notes) card.append(el('p', { class: 'notes', text: p.notes }));
  if (list.children.length) card.append(el('h3', { text: 'Picture settings' }), list);
  for (const t of tables) {
    card.append(el('h3', { text: t.title }), el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': t.title }, el('table', {},
      el('tr', {}, el('td'), ...t.cols.map((h) => el('th', { text: h }))),
      ...t.rows.map(([label, ...cs]) => el('tr', {}, el('td', { text: label }), ...cs.map((c) => el('td', { text: c in controls ? controls[c] : '–' })))))));
  }
  card.append(el('div', { class: 'adjust-row no-print' }, start,
    button('Edit', 'secondary', () => openPage(`#profile/${p.id}/edit`)), button('Print', 'secondary', () => window.print()), del));
  if (sessionOpen) card.append(el('p', { class: 'hint no-print', text: 'To start from this profile, end the current session first.' }));

  const out = [backLink('Saved profiles', '#profiles'), card];
  if (p.results) {
    const rep = p.results.report, changed = changedSince(p);
    const res = el('div', { class: 'card' }, el('h3', { text: `Results, measured ${day(p.results.date)}` }));
    if (changed.length) res.append(el('p', { class: 'warn', text: `These results were measured with different values for ${changed.join(', ')}.` }));
    if (!rep.after) res.append(el('p', { class: 'hint', text: 'Nothing was measured again at the end, so there are only results from before adjusting.' }));
    res.append(summary(rep, rep.before, rep.after, 'steps'), chart(rep));
    if (rep.colorBefore || rep.colorAfter) res.append(el('h4', { text: 'Colors' }), summary(rep, rep.colorBefore, rep.colorAfter, 'colors'));
    out.push(res);
  }
  return out;
}

// ---------- Editing ----------

function profileForm(p) {
  const su = p ? p.setup : { format: 'hdr10', settings: { Brightness: '', Contrast: '', Color: '', Gamma: '', 'Local dimming': '', 'Light sensor': '' }, controls: {} };
  // The 2-point table is always there to fill in; the others if in use.
  const tables = controlTables({ ...(su.monitor ? {} : { 'Red Gain': 0 }), ...su.controls });
  const others = otherControls(su.controls || {}, tables);
  const field = (label, name, value, attrs = {}) => el('label', {}, label, el('input', { name, value: value || '', ...attrs }));
  const number = (c) => el('input', { type: 'number', step: 'any', 'data-value': c, 'aria-label': c, value: c in (su.controls || {}) ? su.controls[c] : '' });
  const settings = el('textarea', { name: 'settings', rows: '8' });
  settings.value = settingNames(su.settings).map((k) => `${k}: ${su.settings[k]}`).join('\n');
  const notes = el('textarea', { name: 'notes', rows: '3' });
  notes.value = p ? p.notes : '';
  const format = el('select', { name: 'format' }, el('option', { value: 'hdr10', text: 'HDR10' }), el('option', { value: 'sdr', text: 'SDR' }));
  format.value = su.format;
  format.disabled = !!(p && p.results); // it was measured that way

  const form = el('form', { class: 'card', autocomplete: 'off' }, el('h2', { text: p ? 'Edit profile' : 'New profile' }),
    field('Name', 'name', p && p.name, { required: '', placeholder: 'for example Movies in the dark' }),
    field(su.monitor ? 'Monitor model' : 'TV model', 'tv', su.tv), field('Input', 'input', su.input), field('Picture mode', 'pictureMode', su.pictureMode),
    el('label', {}, 'Signal', format), field('Color temperature preset', 'preset', su.preset),
    el('label', {}, 'Picture settings, one per line', settings));
  for (const t of tables) {
    form.append(el('h3', { text: t.title }), el('table', { class: 'inputs' }, el('tr', {}, el('td'), ...t.cols.map((h) => el('th', { text: h }))),
      ...t.rows.map(([label, ...cs]) => el('tr', {}, el('td', { text: label }), ...cs.map((c) => el('td', {}, number(c)))))));
  }
  if (others.length) form.append(el('h3', { text: 'Other values' }), ...others.map((c) => el('label', {}, c, number(c))));
  form.append(el('label', {}, 'Notes', notes), el('div', { class: 'adjust-row' }, el('button', { class: 'primary', text: 'Save' }),
    button('Cancel', 'secondary', () => openPage(p ? '#profile/' + p.id : '#profiles'))));
  form.addEventListener('submit', async (ev) => {
    ev.preventDefault();
    const body = { format: format.value, settings: {}, controls: {} };
    for (const n of ['name', 'tv', 'input', 'pictureMode', 'preset', 'notes']) body[n] = form.elements[n].value.trim();
    for (const line of settings.value.split('\n')) {
      const i = line.indexOf(':');
      if (i > 0) body.settings[line.slice(0, i).trim()] = line.slice(i + 1).trim();
      else if (line.trim()) { showError(`Write “${line.trim()}” as a name and a value, such as “Brightness: 47”.`); window.scrollTo(0, 0); return; }
    }
    for (const inp of form.querySelectorAll('[data-value]')) if (inp.value !== '') body.controls[inp.dataset.value] = Number(inp.value);
    const saved = await attempt(() => (p ? api('POST', '/api/profiles/' + p.id, body) : api('POST', '/api/profiles', { profile: body })));
    if (saved) { saveFor = ''; openPage('#profile/' + saved.id); }
  });
  return el('div', {}, backLink(p ? p.name : 'Saved profiles', p ? '#profile/' + p.id : '#profiles'), form);
}

// ---------- Starting from a profile ----------

// profileControls are the profile's values that Setup has no field for, such
// as 20-point white balance. They go into the new session as they are.
function profileControls() { return startProfile ? startProfile.setup.controls || {} : {}; }

function fillSetup(p) {
  startProfile = p;
  history.pushState(null, '', '#');
  render(); // makes the fields the first time
  fillAnswers(p.setup);
  $('kept-values').hidden = true;
  goToPage('ready');
}

// fillAnswers puts the answers of an earlier calibration into Setup.
function fillAnswers(su) {
  const f = $('setup-form'), controls = su.controls || {}, settings = su.settings || {};
  f.device.value = su.monitor ? 'monitor' : 'tv';
  switchDevice(!!su.monitor);
  f.hdrMode.value = 'off'; // saved profiles are for the step-by-step way
  f.sdrWay.value = 'controls';
  f.monitorStep.value = su.step;
  if (su.rgbMax) f.rgbMax.value = su.rgbMax;
  for (const n of ['tv', 'input', 'pictureMode', 'format', 'preset', 'level', 'passDE', 'sdrGamma', 'step', 'gainLevel', 'offsetLevel']) {
    if (su[n] !== undefined && f[n]) f[n].value = su[n];
  }
  if (su.sdrGamma && !f.sdrGamma.value) { // a look kept in the guided setup
    f.sdrGamma.append(el('option', { value: su.sdrGamma, text: 'Gamma ' + su.sdrGamma }));
    f.sdrGamma.value = su.sdrGamma;
  }
  if (su.hold) f.hold.value = su.hold;
  f.guided.value = 'no';
  f.color.checked = su.color;
  f.brightness.checked = su.brightness;
  f.beforeSweep.checked = su.beforeSweep;
  if (su.meterKind) f.meterKind.value = su.meterKind;
  if (su.meterMode) f.meterMode.value = su.meterMode;
  if (state.local) { f.spotreadPath.value = su.meterPath || ''; }
  // Brightness and Contrast have their own fields; the rest are lines of text.
  const own = [];
  for (const inp of f.querySelectorAll('[data-control]')) {
    const c = inp.dataset.control;
    const key = Object.keys(settings).find((k) => k.toLowerCase() === c.toLowerCase() && settings[k].trim() !== '' && Number.isFinite(Number(settings[k])));
    if (key) own.push(key);
    inp.value = controls[c] ?? (key ? Number(settings[key]) : '');
    if (inp.closest('details') && inp.value !== '') inp.closest('details').open = true;
  }
  f.settings.value = settingNames(settings).filter((k) => !own.includes(k)).map((k) => `${k}: ${settings[k]}`).join('\n');
  fillScreen(su);
  updateSetupVisibility();
  updateTV();
}

function renderSetupProfile() {
  const box = $('setup-profile');
  box.hidden = !startProfile;
  if (!startProfile) return;
  box.className = 'checklist';
  box.replaceChildren(el('p', {}, 'Filled in from ', el('a', { href: '#profile/' + startProfile.id, text: startProfile.name }),
    `. Set the ${device()} to these values, or change any that differ here, then start.`));
}
