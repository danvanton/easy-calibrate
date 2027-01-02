'use strict';

// Correcting a monitor with a Windows color profile, in HDR or with HDR off
// (SDR). The patterns are in a window of the app's own,
// not in the browser, and the server takes the readings; this page only says
// what comes next. The correction is a Windows color profile (internal/hdr).
// Uses the helpers in app.js and the charts in graphs.js.

const hdrOn = () => $('setup-form').hdrMode.value === 'on';
const hdrChosen = () => device() === 'monitor' && (hdrOn() || laptopOnly || $('setup-form').sdrWay.value === 'profile');
const hdrGuided = () => hdrOn() && !laptopOnly && $('setup-form').hdrGuided.value === 'yes';

// ---------- The screens, and whether they are in SDR or HDR ----------

// laptopOnly: the only screen here is a laptop's own. It has no controls, so
// Setup doesn't ask about them.
let laptopOnly = false;
let screensAsked = 0;
// lookForMonitors reads the screens from Windows. If they are all in the same
// mode, that is the answer, and Setup only says so.
async function lookForMonitors() {
  const ask = ++screensAsked;
  const can = state && state.local && state.hdr && state.hdr.supported;
  const ds = can ? await api('GET', '/api/hdr/displays').catch(() => null) : [];
  if (ask !== screensAsked || !ds) return; // they can't be read while HDR is being switched
  laptopOnly = ds.length > 0 && ds.every((d) => d.builtIn);
  const seen = ds.length > 0 && ds.every((d) => d.hdr === ds[0].hdr);
  $('mode-shared').hidden = laptopOnly;
  $('mode-seen').hidden = !seen;
  $('mode-ask').hidden = seen;
  $('mode-screens').hidden = !ds.length;
  $('mode-screens').textContent = ds.map((d) => `${d.name} is in ${d.hdr ? 'HDR' : 'SDR'}.`).join(' ');
  if (!seen) { $('mode-seen').dataset.for = ''; return; }
  const hdr = ds[0].hdr, many = ds.length > 1;
  $('setup-form').hdrMode.value = hdr ? 'on' : 'off';
  const key = `${hdr} ${many}`;
  if ($('mode-seen').dataset.for === key) return; // it is read out when it changes
  $('mode-seen').dataset.for = key;
  const [now, other] = hdr ? ['HDR', 'SDR'] : ['SDR', 'HDR'];
  $('mode-seen').replaceChildren(
    el('h2', { text: many ? `Your screens are in ${now}` : `Your screen is in ${now}` }),
    el('p', { class: 'lead', text: `So this calibration is for ${now}. ${hdr ? 'The app makes a Windows color profile, which also works in HDR games.' : 'HDR has its own. If you want to do both, start with this one.'}` }),
    el('p', {}, `To calibrate ${other} instead, press `, el('b', { text: 'Windows key + Alt + B' }), '. This page follows by itself.'));
}
// While that page is up, it follows the switch in Windows.
setInterval(() => {
  if (setupPage === 'hdr' && !onTV() && !document.hidden && $('mode-ask').parentElement.offsetParent) lookForMonitors();
}, 1500);

const runSDR = () => !!(state.hdr && state.hdr.run && state.hdr.run.sdr);
const hdrDemo = () => $('setup-form').meterKind.value === 'sim';

async function hdrStep(step, body = {}) {
  showError(null);
  try {
    await api('POST', '/api/hdr/' + step, { demo: !!(state.hdr && state.hdr.demo), sdr: runSDR(), ...body });
  } catch (e) {
    showError(e);
    await refresh();
    return false;
  }
  await refresh();
  return true;
}

// The parts of it, for the bar at the top.
const HDR_STAGES = ['Setup', 'Measure', 'Correct', 'Check'];
const HDR_GUIDED = ['Setup', 'Settings', 'Measure', 'Correct', 'Check'];
function hdrStages() {
  if (!state.hdr.run) return [[], -1]; // it has ended
  const { phase, total, progress, guide } = state.hdr.run;
  let at = { modes: 1, open: 1, tune: 1, try: 1, place: 1, measure: 1, review: 2, load: 2, check: 3, done: 3, reverted: 3 }[phase];
  if (guide && !atGuide(state.hdr.run)) at++; // it has one more
  return [guide ? HDR_GUIDED : HDR_STAGES, at, ['measure', 'check', 'try'].includes(phase) && total ? `${Math.min(progress + 1, total)} of ${total}` : ''];
}

// ---------- Setup ----------

let hdrAsked = 0;
function renderHDRSetup() {
  const on = hdrChosen();
  const box = $('hdr-setup');
  box.hidden = !on;
  const key = on ? `${hdrDemo()} ${hdrOn()} ${hdrGuided()}` : '';
  if (!on || box.dataset.for === key) return;
  box.dataset.for = key;
  loadHDRDisplays();
}

async function loadHDRDisplays() {
  const box = $('hdr-setup'), ask = ++hdrAsked, demo = hdrDemo(), sdr = !hdrOn();
  const show = (...kids) => box.replaceChildren(el('h2', { text: 'Get ready' }), ...kids);
  if (!state.local) { show(el('p', { text: 'Open Easy Calibrate on the computer the monitor is connected to.' })); return; }
  if (!state.hdr.supported && !demo) {
    show(el('p', { text: 'This needs Windows 11, because the correction is a Windows color profile. On this computer you can try it with the demo, on the Meter screen before this one.' }));
    return;
  }
  let displays;
  try {
    displays = await api('GET', '/api/hdr/displays?' + (demo ? 'demo=1&' : '') + (sdr ? 'sdr=1' : ''));
  } catch (e) { if (ask === hdrAsked) show(el('p', { class: 'warn', text: e.message }), again()); return; }
  const ready = displays.filter((d) => d.hdr !== sdr && !(sdr && d.auto));
  if (ask !== hdrAsked) return;
  if (!ready.length && sdr) {
    const auto = displays.find((d) => d.auto);
    show(auto
      ? el('p', {}, el('b', { text: `Windows manages the colors of ${auto.name} by itself.` }), ' In Settings › System › Display › Color profile, turn off “Automatically manage color for apps”.')
      : el('p', {}, el('b', { text: 'HDR is on.' }), ' Press Windows key + Alt + B to turn it off.'), again());
    return;
  }
  if (!ready.length) {
    show(el('p', {}, el('b', { text: 'HDR is off on ' + (displays.length > 1 ? 'every screen.' : 'this screen.') }), ' Press Windows key + Alt + B to turn it on.'), again());
    return;
  }
  const pick = el('select', { id: 'hdr-display' }, ...ready.map((d) => el('option', { value: d.key, text: d.name })));
  const gamma = el('select', { id: 'hdr-gamma' }, ...[['2.2', 'Gamma 2.2'], ['2.4', 'Gamma 2.4'], ['srgb', 'sRGB']].map(([value, text]) => el('option', { value, text })));
  const todo = el('ul'), lead = el('p');
  const guides = (d) => hdrGuided() && !d.builtIn; // a laptop has no menu to guide through
  const advise = async () => { // for the monitor that is picked
    const d = ready.find((x) => x.key === pick.value);
    const notes = await api('GET', '/api/tv?name=' + encodeURIComponent(d.name)).catch(() => null);
    if (ask !== hdrAsked || d.key !== pick.value) return;
    lead.textContent = guides(d) ? 'Before you start:' : 'Set these first, then leave them alone. The correction is only right for the settings it was made with.';
    todo.replaceChildren(...((d.builtIn && [
      'Plug in the charger. On battery, many laptops change the brightness by themselves.',
      sdr ? 'Set the brightness you normally use. The correction is made at that brightness.'
        : 'Set the brightness you normally use, then leave it and “HDR content brightness” in Windows alone. Windows dims HDR with them, and the correction allows for that.',
      'In Windows, Settings › System › Display › Brightness: turn off anything that changes the brightness by itself.',
      "In the laptop maker's own app, such as MyASUS: the normal color mode, and no eye care or vivid mode. Leave it that way, as these can use color profiles too.",
    ]) || (hdrGuided() && ["The monitor's own settings come after this, one at a time."]) || (notes && notes[sdr ? 'sdr' : 'hdr']) || (sdr ? [
      "In the monitor's menu: pick the picture mode you want to use, and set its brightness the way you like it.",
      'Turn off local dimming, dynamic contrast, low blue light and anything else that changes the picture by itself.',
    ] : [
      "In the monitor's menu: turn off anything that changes dark, bright or color by itself, often called Dark, Light or Color Enhance.",
      'Local dimming: the way you normally use it.',
    ])).concat([
      'In Windows: Night light off. In the graphics card\'s own app: color settings at their defaults.',
      `Let the ${d.builtIn ? 'screen' : 'monitor'} warm up for 30 minutes, and make the room dark.`,
    ]).map((t) => el('li', { text: t })));
  };
  const begin = button('Show me where to put the meter', 'primary wide', async () => {
    await meterReady(begin);
    await hdrStep('begin', { demo, sdr, display: pick.value, guide: guides(ready.find((x) => x.key === pick.value)), meter: meterRequest(), options: { gamma: gamma.value } });
  });
  pick.addEventListener('change', advise);
  await advise();
  if (ask !== hdrAsked) return;
  show(
    ready.length > 1 ? el('label', {}, 'Which one?', pick) : el('p', {}, el('b', { text: ready[0].name })),
    lead,
    todo,
    ...(sdr ? [el('label', {}, 'Brightness curve', gamma), el('p', { class: 'hint', text: 'Gamma 2.2 is what most monitors, games and websites expect. 2.4 is darker, for films in a dark room.' })] : []),
    begin);
}
const again = () => button('Look again', 'secondary', loadHDRDisplays);

// A correction that is in use can be taken off from Setup at any time.
function renderHDRInstalled() {
  const list = (state.hdr && state.hdr.installed) || [];
  $('hdr-installed').hidden = !list.length;
  $('hdr-installed').replaceChildren(...list.map((i) => el('div', { class: 'card' },
    el('p', {}, el('b', { text: i.name }), ` has a color profile made by Easy Calibrate for ${i.sdr ? 'when HDR is off' : 'HDR'}.`),
    row(button('Take it off', 'secondary', () => endHDR('off', 'undo', { demo: false, sdr: i.sdr, display: i.key })), ...compareButton({ display: i.key, name: i.name, sdr: i.sdr }), resultsOf(i)),
    el('p', { class: 'hint', text: (i.original ? `This puts “${i.original}” back, unless you have picked another one since.` : 'There was no profile before.') + ' To measure again the same way, leave it on: the app switches it off meanwhile.' + (i.sdr ? " Before you change the monitor's own controls step by step, take it off." : '') }))));
}

// ---------- The end ----------

// How the calibration that was just left ended, until something else starts:
// { how, name, sdr, demo, run, old }. how is kept, off or left, and old is the
// profile from before. Only this page knows it, so a reload goes to Setup.
let hdrEnd = null;

// endHDR takes the last step, and shows how it ended.
async function endHDR(how, step, body) {
  const run = state.hdr.run, demo = state.hdr.demo;
  const key = body ? body.display : run.display.key;
  const made = state.hdr.installed.find((i) => i.key === key && i.sdr === (body && body.sdr !== undefined ? body.sdr : runSDR()));
  const end = { how, run, demo: !!run && demo, name: run ? run.display.name : made.name, sdr: run ? !!run.sdr : made.sdr, old: made ? made.original : run.display.profile };
  hdrEnd = end; // so that Setup doesn't come up in between
  if (!await hdrStep(step, body)) hdrEnd = null;
  render();
  window.scrollTo(0, 0);
}

function startOver() {
  hdrEnd = null;
  reviewing = false;
  goToPage('device');
}

function hdrEnding({ how, run, demo, sdr, old }) {
  const when = sdr ? 'while HDR is off' : 'in HDR';
  const again = row(...(state.canQuit ? [button('Quit', 'primary', () => $('quit').click())] : []),
    button('Calibrate something else', state.canQuit ? 'secondary' : 'primary', startOver));
  const sim = demo ? [el('p', { class: 'hint', text: 'This was the demo, so nothing on this computer was changed.' })] : [];
  if (how === 'kept') {
    return pictured(hdrRamps(run), "You're done",
      el('p', { text: `The correction is on, and stays on after a restart. Windows uses it for everything ${when}. You can take the meter off.` }),
      ...(sdr ? [] : [el('p', {}, 'If a game asks for a peak brightness, enter ', el('b', { text: `${fmt(run.newPeak, 0)} nits` }), '.')]),
      hdrTiles(run), row(...compareButton(compareOf(run, demo))),
      el('p', { text: "Leave the monitor's settings as they are. The correction is only right for these" + (kept(run).length ? ':' : '.') }),
      ...keptList(run),
      el('p', { class: 'hint', text: 'To take the correction off later, open Easy Calibrate again. The button is on the first page.' }),
      ...(demo ? sim : [el('p', { class: 'hint' }, 'You can see these results again at any time under ', el('a', { href: '#results', text: 'Past results' }), ', also after you quit.')]), again);
  }
  const before = old && old.startsWith('Easy Calibrate') ? 'Your earlier color profile is in use again.' : old ? `Windows is using “${old}” again${run ? '' : ', or the profile you picked since'}.` : 'There was no color profile before, so Windows uses none now.';
  if (how === 'off') return hdrCard('The correction is off', el('p', { text: before }), ...sim, again);
  return hdrCard('Nothing was changed in Windows',
    el('p', { text: 'Your color profile is the same as before. You can take the meter off.' }),
    ...(run.guide ? [el('p', { text: "What you changed in the monitor's own menu stays as it is now" + (kept(run).length ? ':' : '.') }), ...keptList(run)] : []), ...sim, again);
}

// ---------- The steps ----------

// renderHDR shows the calibration going on, and says whether there is one.
function renderHDR(allowed) {
  const run = allowed && state.hdr && state.hdr.run;
  if (allowed) renderHDRInstalled();
  const square = !!run && ['place', 'modes', 'open', 'tune'].includes(run.phase);
  document.body.classList.toggle('hdr-place', square);
  keepBeside(square && !state.hdr.demo); // the demo has no square
  if (run && !run.busy && hdrEnd && hdrEnd.run && run.id !== hdrEnd.run.id) hdrEnd = null; // another one was started
  const end = allowed && !run && hdrEnd;
  $('hdr').hidden = !run && !end;
  if (!run && !end) { delete $('hdr').dataset.for; return false; }
  if (end) {
    if ($('hdr').dataset.for !== 'end') $('hdr').replaceChildren(hdrEnding(end));
    $('hdr').dataset.for = 'end';
    return true;
  }
  if (run.busy) schedulePoll(700);
  // Drawn again only when something changed, to keep what was typed.
  const key = JSON.stringify(run);
  if ($('hdr').dataset.for === key) return true;
  $('hdr').dataset.for = key;
  const kids = { place: hdrPlace, modes: guideModes, open: guideOpen, tune: guideTune, try: hdrReading, measure: hdrReading, load: hdrLoading, check: hdrReading, review: hdrReview, done: hdrDone, reverted: hdrReverted }[run.phase](run);
  const error = run.error ? [el('p', { class: 'error', role: 'alert', text: run.error })] : [];
  // What had the focus is drawn again, such as the Stop button after each reading.
  const was = $('hdr').contains(document.activeElement) && document.activeElement.matches('button, h2') && document.activeElement.textContent;
  $('hdr').replaceChildren(...error, ...kids);
  const again = was && [...$('hdr').querySelectorAll('button, h2')].find((b) => b.textContent === was);
  if (again && again.tagName === 'H2') again.tabIndex = -1;
  if (again) again.focus({ preventScroll: true });
  return true;
}

const hdrCard = (title, ...kids) => el('div', { class: 'card' }, el('h2', { text: title }), ...kids);
// pictured is a card with a drawing at the top.
const pictured = (pic, title, ...kids) => el('div', { class: 'card step' }, el('div', { class: 'pic' }, pic), el('div', { class: 'step-body' }, el('h2', { text: title }), ...kids));
// past: the calibration is looked up later (results.js).
function hdrRamps(run, past) {
  const grays = (res) => res.filter((r) => r.balance && !r.unsure).map((r) => ({ level: r.level, rgb: r.balance }));
  const sets = [];
  if (run.beforeResult) sets.push({ label: `Before: average error ${fmt(run.beforeScore.grayAvg)}`, grays: grays(run.beforeResult) });
  if (run.afterResult) sets.push({ label: `${past ? 'After' : 'Now'}: average error ${fmt(run.afterScore.grayAvg)}`, grays: grays(run.afterResult) });
  return rampPicture(sets);
}
const compareOf = (run, demo) => ({ display: run.display.key, name: run.display.name, sdr: run.sdr, demo });
const row = (...kids) => el('div', { class: 'adjust-row' }, ...kids);
// closeHDR leaves without a correction. Before anything was done, that is only
// a step back to Setup.
const closeHDR = (text) => button(text, 'secondary', () => {
  const { phase, guide } = state.hdr.run;
  return phase === 'place' && !(guide && guide.done) ? hdrStep('close') : endHDR('left', 'close');
});
const notesOf = (run) => (run.notes || []).map((t) => el('p', { class: 'warn', text: t }));

function hdrPlace(run) {
  if (run.guide) return guidePlace(run);
  return [hdrCard('Put the meter on the gray square',
    el('p', { text: 'Lay it flat against the screen, in the middle of the square. If the square covers this text, move this window.' }),
    row(button('Start measuring', 'primary', () => hdrStep('measure')), closeHDR('Leave')),
    el('p', { class: 'hint', text: `The monitor goes black except for the patterns, for about ${runSDR() ? '5 to 8' : '6 to 10'} minutes. The line at the bottom shows how far it is. Click the patterns to stop.` }),
    el('p', { class: 'hint', text: 'This only measures. If your color profile already corrects colors, it is switched off meanwhile, and the screen may go dark for a few seconds.' }))];
}

function hdrReading(run) {
  return [hdrCard(run.phase === 'check' ? 'Checking the correction' : run.phase === 'try' ? (run.guide.now ? 'Measuring ' + run.guide.now : 'Getting ready') : 'Measuring your monitor',
    el('p', { text: run.total ? `Reading ${Math.min(run.progress + 1, run.total)} of ${run.total}: ${run.patch || ''}` : 'Getting ready…' }),
    el('progress', { max: run.total || 1, value: run.progress || 0, 'aria-label': 'Readings done' }),
    row(button('Stop', 'secondary', () => hdrStep('stop'))))];
}

const hdrLoading = () => [hdrCard('Switching to the new color profile', el('p', { text: 'The screen may go dark for a few seconds.' }))];

function hdrTiles(run) {
  const a = run.beforeScore, b = run.afterScore;
  const tile = (name, unit, get, d) => el('div', {}, el('dt', {}, name, el('small', { text: unit })), el('dd', { text: b ? `${fmt(get(a), d)} → ${fmt(get(b), d)}` : fmt(get(a), d) }));
  return el('dl', { class: 'results' },
    tile('Gray error', 'average delta E 2000', (s) => s.grayAvg, 1),
    tile('Color error', 'average delta E 2000', (s) => s.colorAvg, 1),
    tile('Brightness of grays', '% off on average', (s) => s.lightAvg, 0),
    tile('Brightest white', 'nits', (s) => s.peak, 0));
}

function hdrDetails(run) {
  const sets = [['Before', run.beforeResult], ['After', run.afterResult]].filter(([, r]) => r);
  const plots = el('div', { class: 'plots' });
  for (const [name, res] of sets) {
    const grays = res.filter((r) => r.balance && !r.unsure);
    const balances = grays.map((r) => ({ R: r.balance[0], G: r.balance[1], B: r.balance[2] }));
    const every = sets.flatMap(([, s]) => s.filter((r) => r.balance && !r.unsure).flatMap((r) => r.balance));
    const plot = el('div', { class: 'plot' });
    plots.append(el('div', {}, el('h3', { text: name }), plot));
    drawLines(plot, {
      label: `Red, green and blue in each gray, ${name.toLowerCase()}`, ref: 100, y: balanceAxis(every, 5),
      xs: grays.map((r) => (r.level % 20 ? null : [`${r.level}%`])), at: grays.map((r) => r.level), series: balanceSeries(balances),
      tip: (i) => [grays[i].name, ...balanceText(balances[i]), `${nits(grays[i].got)} nits, should be ${nits(grays[i].want)}`],
    });
  }
  const last = sets[sets.length - 1][1];
  const table = el('table', {}, el('tr', {}, ...['Pattern', 'Should be', ...sets.flatMap(([n]) => [n, 'Error'])].map((t) => el('th', { text: t }))),
    ...last.map((_, i) => el('tr', {}, el('td', { text: last[i].name }), el('td', { text: nits(last[i].want) }),
      ...sets.flatMap(([, s]) => [el('td', { text: nits(s[i].got) }), el('td', { text: s[i].unsure ? '–' : fmt(s[i].de) })]))));
  return el('div', { class: 'card' }, el('h3', { text: 'Red, green and blue in the grays' }),
    el('p', { class: 'hint', text: 'All three at 100% is a gray without a tint.' }), plots,
    el('details', {}, el('summary', { text: 'Show the numbers' }), el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': 'Numbers' }, table),
      el('p', { class: 'hint', text: 'Brightness in nits, error in delta E 2000. Grays under 2 nits have no error number, because meters like the Spyder5 can’t see color that dark.' })));
}

function hdrOptions(run) {
  const box = (name, on, text, hint) => {
    const input = el('input', { type: 'checkbox', id: 'hdr-' + name });
    input.checked = on;
    return [el('label', { class: 'inline' }, input, el('span', { text })), el('p', { class: 'hint', text: hint })];
  };
  return [
    ...box('colors', run.options.colors, 'Correct colors too', run.sdr
      ? 'Limits the colors to sRGB, which is what games and websites are made for. Turn this off to keep the stronger colors of a wide gamut monitor.'
      : 'Red, green, blue and everything between them.'),
    ...box('curve', run.options.curve, 'Correct how bright each gray is', (run.sdr ? `Follows ${run.options.gamma === 'srgb' ? 'the sRGB curve' : 'gamma ' + run.options.gamma}.` : 'Follows the HDR10 standard.') + ' Turn this off if you like how light or dark the picture is now' + (run.sdr ? '.' : ', or if local dimming makes shadows too bright afterwards.')),
  ];
}
const applyHDR = () => hdrStep('apply', { options: { colors: $('hdr-colors').checked, curve: $('hdr-curve').checked, trim: [0, 0, 0] } });

function hdrReview(run) {
  return [pictured(hdrRamps(run), 'Measured. Nothing has changed yet', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'Keep the meter where it is. The app now makes a color profile with the correction, has Windows use it, and measures again. If that comes out worse, it puts your earlier profile back by itself.' }),
    ...hdrOptions(run),
    row(button('Correct it and check', 'primary', applyHDR), closeHDR('Leave without changing anything'))), hdrDetails(run)];
}

function hdrDone(run) {
  const trims = el('div', { class: 'grid3' }, ...['Red', 'Green', 'Blue'].map((c, i) => el('label', {}, c + ', %',
    el('input', { type: 'number', min: '-15', max: '15', step: '1', value: String(run.options.trim[i]), 'data-trim': '' }))));
  const old = run.display.profile;
  return [pictured(hdrRamps(run), run.afterScore.grayAvg < 3 ? 'Your grays are on target' : 'The correction is on', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'The correction is on, and you can take the meter off. Windows uses it for everything ' + (run.sdr ? 'while HDR is off' : 'in HDR') + ', and after a restart too.' }),
    el('p', { class: 'hint', text: "Keep the monitor's settings as they are now" + (kept(run).length ? ', listed below.' : '.') + (run.sdr ? '' : ` Games that ask for a peak brightness: enter ${fmt(run.newPeak, 0)} nits.`) }),
    row(button('Keep it', 'primary', () => endHDR('kept', 'close')), button('Take it off', 'secondary', () => endHDR('off', 'undo', { display: run.display.key })), ...compareButton(compareOf(run, state.hdr.demo))),
    ...keptList(run),
    el('p', { class: 'hint', text: 'You can also take it off later, from Setup' + (old && !old.startsWith('Easy Calibrate') ? `, or in Settings › System › Display › Color profile by choosing “${old}”.` : '.') }),
    el('details', {}, el('summary', { text: 'White looks tinted? Change it by eye' }),
      el('p', { class: 'hint', text: 'Meters can be a little off on some panels. Compare a white page with a screen you trust, and change one color by 1 or 2 at a time. The numbers above are from before this change. The screen may go dark for a few seconds.' }),
      trims, button('Use these', 'secondary', () => hdrStep('trim', { options: { trim: [...document.querySelectorAll('[data-trim]')].map((i) => Number(i.value) || 0) } }))),
    el('details', {}, el('summary', { text: 'Correct it differently' }), el('p', { class: 'hint', text: 'With the meter back on the middle of the screen.' }), ...hdrOptions(run), button('Correct it and check', 'secondary', applyHDR))),
  hdrDetails(run)];
}

function hdrReverted(run) {
  return [pictured(hdrRamps(run), 'That made it worse, so it was taken off', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'Your earlier profile is back. The likely reasons: the meter moved, a monitor setting changed, or this graphics card applies corrections in another way.' }),
    ...hdrOptions(run),
    row(button('Try again', 'primary', applyHDR), closeHDR('Leave'))), hdrDetails(run)];
}
