'use strict';

// Calibrating a monitor in HDR. The patterns are in a window of the app's own,
// not in the browser, and the server takes the readings; this page only says
// what comes next. The correction is a Windows color profile (internal/hdr).
// Uses the helpers in app.js and the charts in graphs.js.

const hdrChosen = () => device() === 'monitor' && $('setup-form').hdrMode.value === 'on';
const hdrDemo = () => $('setup-form').meterKind.value === 'sim';

async function hdrStep(step, body = {}) {
  showError(null);
  try {
    await api('POST', '/api/hdr/' + step, { demo: !!(state.hdr && state.hdr.demo), ...body });
  } catch (e) { showError(e); }
  await refresh();
}

// ---------- Setup ----------

let hdrAsked = 0;
function renderHDRSetup() {
  const on = hdrChosen();
  document.body.classList.toggle('hdr-setup', on);
  const box = $('hdr-setup');
  box.hidden = !on;
  const key = on ? `${hdrDemo()}` : '';
  if (!on || box.dataset.for === key) return;
  box.dataset.for = key;
  loadHDRDisplays();
}

async function loadHDRDisplays() {
  const box = $('hdr-setup'), ask = ++hdrAsked, demo = hdrDemo();
  const show = (...kids) => box.replaceChildren(el('fieldset', {}, el('legend', { text: '3. Get ready' }), ...kids));
  if (!state.local) { show(el('p', { text: 'Open Easy Calibrate on the computer the monitor is connected to.' })); return; }
  if (!state.hdr.supported && !demo) {
    show(el('p', { text: 'This needs Windows 11, because the correction is a Windows color profile. On this computer you can try it with the demo, under Meter above.' }));
    return;
  }
  let displays;
  try {
    displays = await api('GET', '/api/hdr/displays' + (demo ? '?demo=1' : ''));
  } catch (e) { if (ask === hdrAsked) show(el('p', { class: 'warn', text: e.message }), again()); return; }
  const ready = displays.filter((d) => d.hdr);
  const notes = ready.length ? await api('GET', '/api/tv?name=' + encodeURIComponent(ready[0].name)).catch(() => null) : null;
  if (ask !== hdrAsked) return;
  if (!ready.length) {
    show(el('p', {}, el('b', { text: 'HDR is off on ' + (displays.length > 1 ? 'every screen.' : 'this screen.') }), ' Press Windows key + Alt + B to turn it on.'), again());
    return;
  }
  const pick = el('select', { id: 'hdr-display' }, ...ready.map((d) => el('option', { value: d.key, text: d.name })));
  show(
    ready.length > 1 ? el('label', {}, 'Which one?', pick) : el('p', {}, el('b', { text: ready[0].name })),
    el('p', { text: 'Set these first, then leave them alone. The correction is only right for the settings it was made with.' }),
    el('ul', {}, ...((notes && notes.hdr) || [
      "In the monitor's menu: turn off anything that changes dark, bright or color by itself, often called Dark, Light or Color Enhance.",
      'Local dimming: the way you normally use it.',
    ]).concat([
      'In Windows: Night light off. In the graphics card\'s own app: color settings at their defaults.',
      'Let the monitor warm up for 30 minutes, and make the room dark.',
    ]).map((t) => el('li', { text: t }))),
    button('Show me where to put the meter', 'primary', () => hdrStep('begin', { demo, display: pick.value, meter: meterRequest() })));
}
const again = () => button('Look again', 'secondary', loadHDRDisplays);

// A correction that is in use can be taken off from Setup at any time.
function renderHDRInstalled() {
  const list = (state.hdr && state.hdr.installed) || [];
  $('hdr-installed').hidden = !list.length;
  $('hdr-installed').replaceChildren(...list.map((i) => el('div', { class: 'card' },
    el('p', {}, el('b', { text: i.name }), ' uses an HDR color profile made by Easy Calibrate.'),
    button('Take it off', 'secondary', () => hdrStep('undo', { demo: false, display: i.key })),
    el('p', { class: 'hint', text: (i.original ? `This puts “${i.original}” back.` : 'There was no profile before.') + ' To calibrate again, leave it on: the app switches it off while measuring.' }))));
}

// ---------- The steps ----------

// renderHDR shows the calibration going on, and says whether there is one.
function renderHDR(allowed) {
  const run = allowed && state.hdr && state.hdr.run;
  if (allowed) renderHDRInstalled();
  document.body.classList.toggle('hdr-place', !!run && run.phase === 'place');
  $('hdr').hidden = !run;
  if (!run) { delete $('hdr').dataset.for; return false; }
  if (['measure', 'load', 'check'].includes(run.phase)) schedulePoll(700);
  // Drawn again only when something changed, to keep what was typed.
  const key = JSON.stringify(run);
  if ($('hdr').dataset.for === key) return true;
  $('hdr').dataset.for = key;
  const kids = { place: hdrPlace, measure: hdrReading, load: hdrLoading, check: hdrReading, review: hdrReview, done: hdrDone, reverted: hdrReverted }[run.phase](run);
  const error = run.error ? [el('p', { class: 'error', role: 'alert', text: run.error })] : [];
  $('hdr').replaceChildren(...error, ...kids);
  return true;
}

const hdrCard = (title, ...kids) => el('div', { class: 'card step' }, el('h2', { text: title }), ...kids);
const row = (...kids) => el('div', { class: 'adjust-row' }, ...kids);
const closeHDR = (text) => button(text, 'secondary', () => hdrStep('close'));
const notesOf = (run) => (run.notes || []).map((t) => el('p', { class: 'warn', text: t }));

function hdrPlace() {
  return [hdrCard('Put the meter on the gray square',
    el('p', { text: 'Lay it flat against the screen, in the middle of the square. If the square covers this text, move this window.' }),
    row(button('Start measuring', 'primary', () => hdrStep('measure')), closeHDR('Leave')),
    el('p', { class: 'hint', text: 'The monitor goes black except for the patterns, for about 5 to 10 minutes. The line at the bottom shows how far it is. Click the patterns to stop.' }),
    el('p', { class: 'hint', text: 'This only measures. If your color profile already corrects colors, it is switched off meanwhile, and the screen may go dark for a few seconds.' }))];
}

function hdrReading(run) {
  return [hdrCard(run.phase === 'check' ? 'Checking the correction' : 'Measuring your monitor',
    el('p', { text: run.total ? `Reading ${Math.min(run.progress + 1, run.total)} of ${run.total}: ${run.patch || ''}` : 'Getting ready…' }),
    row(button('Stop', 'secondary', () => hdrStep('stop'))))];
}

const hdrLoading = () => [hdrCard('Switching to the new color profile', el('p', { text: 'The screen may go dark for a few seconds.' }))];

function hdrTiles(run) {
  const a = run.beforeScore, b = run.afterScore;
  const tile = (name, unit, get, d) => el('div', {}, el('span', { text: name }), el('b', { text: b ? `${fmt(get(a), d)} → ${fmt(get(b), d)}` : fmt(get(a), d) }), el('span', { class: 'hint', text: unit }));
  return el('div', { class: 'summary' },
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
    plots.append(el('div', {}, el('h4', { text: name }), plot));
    drawLines(plot, {
      label: `Red, green and blue in each gray, ${name.toLowerCase()}`, ref: 100, y: balanceAxis(every, 5),
      xs: grays.map((r, i) => (i % 2 ? null : [`${r.level}%`])), series: balanceSeries(balances),
      tip: (i) => [grays[i].name, ...balanceText(balances[i]), `${nits(grays[i].got)} nits, should be ${nits(grays[i].want)}`],
    });
  }
  const last = sets[sets.length - 1][1];
  const table = el('table', {}, el('tr', {}, ...['Pattern', 'Should be', ...sets.flatMap(([n]) => [n, 'Error'])].map((t) => el('th', { text: t }))),
    ...last.map((_, i) => el('tr', {}, el('td', { text: last[i].name }), el('td', { text: nits(last[i].want) }),
      ...sets.flatMap(([, s]) => [el('td', { text: nits(s[i].got) }), el('td', { text: s[i].unsure ? '–' : fmt(s[i].de) })]))));
  return el('div', { class: 'card' }, el('h3', { text: 'Red, green and blue in the grays' }),
    el('p', { class: 'hint', text: 'All three at 100 % is a gray without a tint.' }), plots,
    el('details', {}, el('summary', { text: 'Show the numbers' }), el('div', { class: 'scroll' }, table),
      el('p', { class: 'hint', text: 'Brightness in nits, error in delta E 2000. Grays under 2 nits have no error number, because meters like the Spyder5 can’t see color that dark.' })));
}

function hdrOptions(run) {
  const box = (name, on, text, hint) => {
    const input = el('input', { type: 'checkbox', id: 'hdr-' + name });
    input.checked = on;
    return [el('label', { class: 'inline' }, input, el('span', { text })), el('p', { class: 'hint', text: hint })];
  };
  return [
    ...box('colors', run.options.colors, 'Correct colors too', 'Red, green, blue and everything between them.'),
    ...box('curve', run.options.curve, 'Correct how bright each gray is', 'Follows the HDR10 standard. Turn this off if you like how light or dark the picture is now, or if local dimming makes shadows too bright afterwards.'),
  ];
}
const applyHDR = () => hdrStep('apply', { options: { colors: $('hdr-colors').checked, curve: $('hdr-curve').checked, trim: [0, 0, 0] } });

function hdrReview(run) {
  return [hdrCard('Measured. Nothing has changed yet', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'Keep the meter where it is. The app now makes a color profile with the correction, has Windows use it, and measures again. If that comes out worse, it puts your earlier profile back by itself.' }),
    ...hdrOptions(run),
    row(button('Correct it and check', 'primary', applyHDR), closeHDR('Leave without changing anything'))), hdrDetails(run)];
}

function hdrDone(run) {
  const trims = el('div', { class: 'grid3' }, ...['Red', 'Green', 'Blue'].map((c, i) => el('label', {}, c + ' %',
    el('input', { type: 'number', min: '-15', max: '15', step: '1', value: String(run.options.trim[i]), 'data-trim': '' }))));
  const old = run.display.profile;
  return [hdrCard('The correction is on', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'You can take the meter off. Windows uses the correction for everything in HDR, and after a restart too.' }),
    el('p', { class: 'hint', text: `Keep the monitor's settings as they are now. Games that ask for a peak brightness: enter ${fmt(run.newPeak, 0)} nits.` }),
    row(button('Keep it', 'primary', () => hdrStep('close')), button('Take it off', 'secondary', () => hdrStep('undo', { display: run.display.key }))),
    el('p', { class: 'hint', text: 'You can also take it off later, from Setup' + (old && !old.startsWith('Easy Calibrate') ? `, or in Settings › System › Display › Color profile by choosing “${old}”.` : '.') }),
    el('details', {}, el('summary', { text: 'White looks tinted? Change it by eye' }),
      el('p', { class: 'hint', text: 'Meters can be a little off on some panels. Compare a white page with a screen you trust, and change one color by 1 or 2 at a time. The numbers above are from before this change. The screen may go dark for a few seconds.' }),
      trims, button('Use these', 'secondary', () => hdrStep('trim', { options: { trim: [...document.querySelectorAll('[data-trim]')].map((i) => Number(i.value) || 0) } }))),
    el('details', {}, el('summary', { text: 'Correct it differently' }), el('p', { class: 'hint', text: 'With the meter back on the middle of the screen.' }), ...hdrOptions(run), button('Correct it and check', 'secondary', applyHDR))),
  hdrDetails(run)];
}

function hdrReverted(run) {
  return [hdrCard('That made it worse, so it was taken off', hdrTiles(run), ...notesOf(run),
    el('p', { text: 'Your earlier profile is back. The likely reasons: the meter moved, a monitor setting changed, or this graphics card applies corrections in another way.' }),
    ...hdrOptions(run),
    row(button('Try again', 'primary', applyHDR), closeHDR('Leave'))), hdrDetails(run)];
}
