'use strict';

// Setting up a monitor in HDR before correcting it: compare its HDR modes, say
// what can be changed, and get those settings right one by one. What to change
// comes from the server (internal/hdr/guided.go and adjust.go). Uses the
// helpers in hdr.js and app.js.

async function guideStep(step, body) {
  await hdrStep(step, body);
  window.scrollTo(0, 0);
}

// atGuide: still at the monitor's own settings.
const atGuide = (run) => ['modes', 'open', 'tune', 'try'].includes(run.phase) || (run.phase === 'place' && !run.guide.done);

const kept = (run) => (run.guide && run.guide.kept) || [];
function keptList(run) {
  const list = kept(run);
  return list.length ? [el('dl', { class: 'results' }, ...list.map((k) => el('div', {}, el('dt', {}, k.name, ...(k.was ? [el('small', { text: 'was ' + k.was })] : [])), el('dd', { text: k.value }))))] : [];
}

const closeMenu = "Close the monitor's menu before you measure.";
const guideBack = () => button('Back', 'secondary', () => guideStep('back'));
const wayOut = () => row(guideBack(), guideLeave());
const guideLeave = () => closeHDR('Leave');

function guidePlace(run) {
  const where = el('p', { text: 'Lay it flat against the screen, in the middle of the square. If the square covers this text, move this window.' });
  const click = el('p', { class: 'hint', text: 'While it reads, the monitor is black except for the patterns. Click the patterns to stop.' });
  if (!run.guide.done) {
    return [hdrCard('Put the meter on the gray square', where,
      row(button("It's on the square", 'primary', () => guideStep('guide')), guideLeave()), click,
      el('p', { class: 'hint', text: 'If your color profile already corrects colors, it is switched off until the monitor is measured or you leave. The screen may go dark for a few seconds.' }),
      button('Skip the settings, measure it as it is', 'link', () => guideStep('measure')))];
  }
  return [hdrCard('Now measure the whole monitor', ...keptList(run),
    el('p', { text: 'Leave its settings as they are from here on, and the meter in the middle of the square.' }),
    row(button('Start measuring', 'primary', () => guideStep('measure')), guideBack(), guideLeave()),
    el('p', { class: 'hint', text: 'This takes about 6 to 10 minutes. The line at the bottom shows how far it is. Click the patterns to stop.' }))];
}

// triesTable lists what was measured. what names the first column.
function triesTable(what, tries, colors, controls = []) {
  const value = (t) => t.name || controls.map((c) => t.values[c]).join(' / ');
  return el('div', { class: 'scroll', tabindex: 0, role: 'region', 'aria-label': 'Measured so far' }, el('table', { class: 'tries' },
    el('tr', {}, ...[what, 'Gray error', ...(colors ? ['Color error'] : []), 'Brightest, nits'].map((t) => el('th', { text: t }))),
    ...tries.map((t) => el('tr', { class: t.best ? 'best' : '' }, el('td', { text: value(t) + (t.best && tries.length > 1 ? ' (best)' : '') }),
      el('td', { text: fmt(t.gray) }), ...(colors ? [el('td', { text: fmt(t.color) })] : []), el('td', { text: fmt(t.peak, 0) })))));
}

// namesFor looks up what is known about this monitor's HDR modes, once.
const modesKnown = {};
function withKnownModes(run, use) {
  const name = run.display.name;
  modesKnown[name] = modesKnown[name] || api('GET', '/api/tv?name=' + encodeURIComponent(name)).then((p) => (p && p.hdrModes) || []).catch(() => []);
  modesKnown[name].then(use);
}

// nameField asks for a name in the menu, with a button to measure it.
function nameField(label, options, cls, text, go) {
  const list = el('datalist', { id: 'guide-names' });
  const input = el('input', { type: 'text', maxlength: 60, list: 'guide-names', autocomplete: 'off' });
  options(list);
  const form = el('form', {}, el('label', {}, label, input), list, el('button', { type: 'submit', class: cls + ' wide', text }));
  form.addEventListener('submit', (ev) => { ev.preventDefault(); go(input.value); });
  return form;
}
const addNames = (list, names) => list.replaceChildren(...names.map((n) => el('option', { value: n })));

// choose is for picking between names in a menu, by measuring them.
function choose(run, o) {
  const tries = o.tries || [];
  const best = tries.find((t) => t.best);
  const others = tries.filter((t) => t !== best && !t.bad);
  const more = tries.length > 1 && best;
  const field = nameField(o.label, o.options, more ? 'secondary' : 'primary', tries.length ? 'Measure this one too' : 'Measure it', o.measure);
  const title = !tries.length ? o.ask : best ? `${best.name} is the closest${tries.length > 1 ? '' : ' so far'}` : 'The app can’t correct ' + (tries.length > 1 ? 'any of these' : 'this one');
  return [hdrCard(title,
    ...(tries.length ? [triesTable(o.what, tries, o.colors), ...tries.filter((t) => t.bad).map((t) => el('p', { class: 'warn', text: `${t.name}: ${t.bad}` }))] : []),
    ...(o.notes || []),
    ...(more ? [el('div', { class: 'go' }, button(`Use ${best.name}`, 'primary', () => o.use(best.name)))] : []),
    ...(more ? [el('h3', { class: 'or', text: 'Or compare another' })] : []),
    el('p', { text: o.how + ' ' + closeMenu }), field,
    ...(best && !more ? [button(`Use ${best.name} without comparing`, 'link', () => o.use(best.name))] : []),
    ...others.map((t) => button(`Use ${t.name} instead`, 'link', () => o.use(t.name))),
    ...(tries.length ? [] : [button(o.skip, 'link', o.skipped)]), ...(o.demo ? [el('p', { class: 'hint', text: o.demo })] : []), o.back ? wayOut() : row(guideLeave()))];
}

function guideModes(run) {
  const g = run.guide, modes = g.modes || [];
  const best = modes.find((t) => t.best);
  const notes = [];
  if (g.brighter) notes.push(el('p', { text: `${g.brighter} is a lot brighter. If bright highlights matter more to you, use that one: the correction also fixes most of what is off in it.` }));
  const swing = best && Math.abs(best.swing || 0);
  if (swing > 6) notes.push(el('p', { class: 'hint', text: `In ${best.name}, the same gray changes by ${fmt(swing, 0)}% after something brighter. Local dimming can do that, and no correction can remove it.` }));
  return choose(run, {
    ask: 'Which HDR mode is closest?', what: 'Mode', label: 'Name of the mode', tries: modes, colors: true, notes, demo: g.demo && 'The demo monitor has HDR 1000, HDR_Game and HDR_Movie.',
    how: modes.length ? "Pick the next mode in the monitor's menu, and wait until the picture is back." : "Pick one HDR mode in the monitor's menu. Two or three are worth comparing, for about a minute or two each.",
    options: (list) => withKnownModes(run, (known) => addNames(list, known.map((m) => m.name))),
    measure: (name) => guideStep('mode', { name }), use: (name) => guideStep('use-mode', { name }),
    skip: 'Skip this, keep the mode it is in', skipped: () => guideStep('use-mode', { name: '' }),
  });
}

const GUIDE_SETTINGS = [
  ['brightness', 'Brightness', ''],
  ['contrast', 'Contrast', ''],
  ['rgb', 'Red, Green and Blue', 'Often under a color temperature called User or Custom.'],
  ['temp', 'Color temperature', 'A list such as Cool, Normal and Warm.'],
  ['dimming', 'Local dimming', ''],
  ['extras', 'Anything that changes the picture by itself', 'Such as Dark, Light or Color Enhance, or dynamic contrast.'],
];

function guideOpen(run) {
  const g = run.guide, modes = g.modes || [];
  const boxes = GUIDE_SETTINGS.map(([id, name, hint]) => {
    const input = el('input', { type: 'checkbox', value: id });
    input.checked = (g.open || []).includes(id);
    return el('label', { class: 'inline' }, input, el('span', {}, name, ...(hint ? [el('small', { class: 'hint block', text: hint })] : [])));
  });
  if (!g.open && !g.demo) { // start with what is known about this monitor
    withKnownModes(run, (known) => {
      const mode = known.find((m) => m.name.toLowerCase() === g.mode.toLowerCase());
      for (const b of boxes) if (mode && mode.open.includes(b.firstChild.value)) b.firstChild.checked = true;
    });
  }
  const last = modes.length && modes[modes.length - 1].name;
  return [hdrCard(g.mode && last && last !== g.mode ? `Set the monitor to ${g.mode}` : 'What can you change now?',
    el('p', { text: (g.mode && last && last !== g.mode ? 'Then look' : 'Look') + " in the monitor's menu, and tick what isn't grayed out or locked. If everything is locked, tick nothing." }),
    el('fieldset', { class: 'plain' }, el('legend', { class: 'hint', text: 'I can change:' }), ...boxes),
    el('div', { class: 'go' }, button('Continue', 'primary', () => guideStep('open', { open: boxes.map((b) => b.firstChild).filter((i) => i.checked).map((i) => i.value) }))),
    ...(g.demo ? [el('p', { class: 'hint', text: 'On the demo monitor, everything can be changed.' })] : []),
    wayOut())];
}

// listed joins "Red 95", "Green 90" the way people say it.
const listed = (xs) => (xs.length < 2 ? xs.join('') : xs.slice(0, -1).join(', ') + ' and ' + xs[xs.length - 1]);

function guideTune(run) {
  const g = run.guide, t = g.tasks[g.at], at = g.at, tries = t.tries || [];
  const next = (name) => guideStep('next', { at, name });
  const done = (names, title, text) => [pictured(menuPicture(g.mode || 'Picture settings', names.map((name) => ({ name, on: true }))), title, el('p', { text }), el('div', { class: 'go' }, button('Done', 'primary', () => next())), wayOut())];
  if (t.kind === 'extras') return done(['Dark, Light or Color Enhance', 'Dynamic contrast'], 'Turn off what changes the picture by itself', 'Such as Dark, Light or Color Enhance, or dynamic contrast. Set them to 0 or off. They would change the picture on top of what the app corrects.');
  if (t.kind === 'dimming') return done(['Local dimming'], 'Set local dimming the way you want to use it', 'On gives deeper blacks. Off gives steadier light, which the app can correct more exactly. Keep it that way afterwards, because the correction is made for it.');
  if (t.kind === 'temp') {
    return choose(run, {
      ask: 'Which color temperature is closest?', what: 'Choice', label: 'Name of the choice', tries, back: true, demo: g.demo && 'The demo monitor has Cool, Normal and Warm.',
      how: tries.length ? 'Pick the next one in the menu.' : "Pick one in the monitor's menu. Start with Normal, Warm or 6500K, whichever it has.",
      options: (list) => addNames(list, g.demo ? ['Cool', 'Normal', 'Warm'] : []),
      measure: (name) => guideStep('tune', { at, name }), use: next, skip: 'Skip this one', skipped: () => next(),
    });
  }

  const last = tries.length && tries[tries.length - 1].values;
  const changes = last ? t.controls.filter((c) => t.next[c] !== last[c]) : [];
  const fields = el('form', {},
    el('div', { class: t.controls.length > 1 ? 'grid3' : '' }, ...t.controls.map((c) => el('label', {}, c, el('input', { type: 'number', step: 'any', min: 0, required: '', 'data-tune': c, value: last ? t.next[c] : '' })))),
    el('label', {}, 'Highest value it goes to', el('input', { type: 'number', min: 5, step: 'any', required: '', class: 'short', 'data-top': '', value: t.top || 100 })),
    el('button', { type: 'submit', class: (last ? 'secondary' : 'primary') + ' wide', text: last ? 'Measure these' : 'Measure it' }));
  const measure = () => guideStep('tune', { at, top: Number(fields.querySelector('[data-top]').value),
    values: Object.fromEntries([...fields.querySelectorAll('[data-tune]')].map((i) => [i.dataset.tune, Number(i.value)])) });
  fields.addEventListener('submit', (ev) => { ev.preventDefault(); measure(); });
  const demo = g.demo && !last ? [el('p', { class: 'hint', text: 'The demo monitor shows ' + listed(t.controls.map((c) => `${c} ${g.demo[c]}`)) + '.' })] : [];
  if (!last) {
    return [hdrCard(t.controls.length > 1 ? 'What do Red, Green and Blue say now?' : `What does ${t.controls[0]} say now?`,
      el('p', { text: "Enter what the monitor's menu shows. " + closeMenu }), fields, ...demo,
      button('Skip this one', 'link', () => next()), wayOut())];
  }

  const picture = menuPicture(g.mode || 'Picture settings', t.controls.map((c) => (changes.includes(c) ? { name: c, from: last[c], to: t.next[c], on: true } : { name: c, from: last[c], on: !changes.length })));
  const set = listed(changes.map((c) => `${c} to ${t.next[c]}`));
  const title = changes.length ? `Set ${set}` : `Keep ${listed(t.controls.map((c) => `${c} at ${last[c]}`))}`;
  const main = t.settled
    ? button(changes.length ? "It's set, continue" : 'Continue', 'primary', () => next())
    : button("It's set, measure again", 'primary', () => guideStep('tune', { at, values: t.next, top: t.top }));
  return [pictured(picture, title, el('p', { text: t.why + (t.settled || !changes.length ? '' : ' ' + closeMenu) }),
    el('div', { class: 'go' }, main, ...(t.settled ? [] : [button('Good enough, use the best so far', 'secondary', () => guideStep('settle', { at }))])),
    el('details', {}, el('summary', { text: t.settled ? 'Try other values' : 'I set something else' }), fields),
    el('details', {}, el('summary', { text: `Measured so far (${tries.length})` }), triesTable(t.controls.length > 1 ? 'R / G / B' : t.controls[0], tries, false, t.controls)),
    wayOut())];
}
