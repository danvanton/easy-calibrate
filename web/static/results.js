'use strict';

// Past results: every calibration that was saved on this computer, and the
// results of each, as they were shown when it ended. The pages are #results and
// #result/ID, so the back button works. Uses the helpers in app.js, and the
// charts and tiles of hdr.js.

let resultPageFor = '';

const dayTime = (t) => new Date(t).toLocaleString(undefined, { year: 'numeric', month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
const resultName = (r) => (r.run
  ? `${r.run.display.name}, ${r.run.sdr ? 'SDR' : 'HDR'}`
  : setupName({ ...r.session.setup, tv: r.session.setup.tv || (r.session.setup.monitor ? 'Monitor' : 'TV') }));

// resultKind says what kind of calibration it was, or how it ended if that
// matters more.
function resultKind({ run, session, inUse }) {
  if (session) return [session.setup.meterKind === 'sim' && 'demo', session.done ? 'step by step' : 'not finished'].filter(Boolean).join(', ');
  if (inUse) return 'color profile';
  return { review: 'measured only', reverted: 'made it worse, so it was taken off' }[run.phase] || 'color profile, no longer in use';
}

// renderResults shows the page named in the address, and says whether there is
// one.
function renderResults() {
  const [, kind, id] = /^#(results?)(?:\/([\w-]+))?$/.exec(location.hash) || [];
  const box = $('results');
  box.hidden = !kind;
  $('results-link').hidden = !!kind;
  if (!kind) { resultPageFor = ''; return false; }
  if (resultPageFor === location.hash) return true;
  const page = resultPageFor = location.hash;
  box.replaceChildren();
  attempt(() => api('GET', '/api/results' + (id ? '/' + id : ''))).then((got) => {
    if (resultPageFor !== page) return;
    if (!got) box.replaceChildren(id ? backLink('Past results', '#results') : backLink('Back', '#'));
    else box.replaceChildren(...(id ? resultView(got) : resultList(got)));
    focusHeading();
  });
  return true;
}

// resultsOf goes from a correction that is in use to its results, or to the
// list if they aren't there.
const resultsOf = (installed) => button('See its results', 'link', async () => {
  const list = await attempt(() => api('GET', '/api/results'));
  const r = (list || []).find((x) => x.run && x.run.profile === installed.profile);
  if (list) openPage(r ? '#result/' + r.id : '#results');
});

function resultList(list) {
  const out = [backLink('Back', '#'), el('h2', { text: 'Past results' })];
  if (!list.length) return [...out, el('p', { text: 'Nothing here yet. Every calibration you do on this computer is kept here with its results.' })];
  out.push(el('p', { class: 'hint', text: 'Every calibration done on this computer, newest first, before → after. Errors are delta E 2000: lower is better, and under 3 is good.' }));
  for (const r of list) {
    const rep = r.session && r.session.report, run = r.run;
    const score = (name, a, b, d, unit = '') => el('span', {}, el('small', { text: name }), el('b', { text: [a, b].filter((v) => v !== undefined).map((v) => fmt(v, d)).join(' → ') + unit }));
    const pair = (name, a, b) => (a || b) && score(name, a ? a.avgDE : undefined, b ? b.avgDE : undefined, 1);
    const after = run && run.afterScore;
    out.push(el('a', { class: 'card profile-link', href: '#result/' + r.id },
      el('span', { class: 'name' }, el('b', { text: resultName(r) }), ...(r.inUse ? [' ', el('span', { class: 'tag', text: 'In use now' })] : [])),
      el('span', { class: 'hint', text: `${dayTime(r.time)} · ${resultKind(r)}` }),
      el('span', { class: 'scores' }, ...(run ? [
        score('Gray error', run.beforeScore.grayAvg, after ? after.grayAvg : undefined, 1),
        score('Color error', run.beforeScore.colorAvg, after ? after.colorAvg : undefined, 1),
        score('Brightest white', run.beforeScore.peak, after ? after.peak : undefined, 0, ' nits'),
      ] : [pair('Gray error', rep.before, rep.after), pair('Color error', rep.colorBefore, rep.colorAfter)].filter(Boolean)))));
  }
  return out;
}

const resultView = (r) => [backLink('Past results', '#results'), ...(r.run ? runResult(r) : sessionResult(r))];

// runResult is for a monitor that was corrected with a color profile. Only the
// newest profile is kept in Windows, so an older one can't be switched on.
function runResult(r) {
  const run = r.run, when = run.sdr ? 'while HDR is off' : 'in HDR';
  const state = r.inUse ? `This correction is in use now. Windows uses it ${when}.`
    : run.phase === 'review' ? 'This only measured the monitor. No correction came out of it.'
      : run.phase === 'reverted' ? 'This correction made the picture worse, so the app took it off.'
        : "This correction is no longer in use, and the app can't switch it back on. Its results are only here to compare.";
  const games = run.sdr || run.phase !== 'done' ? []
    : r.inUse ? [el('p', {}, 'If a game asks for a peak brightness, enter ', el('b', { text: `${fmt(run.newPeak, 0)} nits` }), '.')]
      : [el('p', { text: `The peak brightness to enter in games was ${fmt(run.newPeak, 0)} nits. That number only went with this correction.` })];
  const trim = (run.options.trim || []).map((v, i) => v && `${['red', 'green', 'blue'][i]} ${v > 0 ? '+' : ''}${signed(v)}%`).filter(Boolean);
  const left = run.phase === 'review' ? [] : [!run.options.colors && 'colors', !run.options.curve && 'how bright each gray is'].filter(Boolean);
  const [, type] = / screen type: (.+)$/.exec(run.meter) || [];
  return [pictured(hdrRamps(run, true), resultName(r),
    el('p', { class: 'hint', text: dayTime(r.time) }),
    el('p', { text: state }), ...games, hdrTiles(run),
    ...(r.inUse ? [row(...compareButton(compareOf(run)))] : []),
    ...(left.length ? [el('p', { text: `Left as it was: ${left.join(', and ')}.` })] : []),
    ...(trim.length ? [el('p', { text: `White was changed by eye afterwards (${trim.join(', ')}). The numbers are from before that.` })] : []),
    ...(kept(run).length ? [el('h3', { text: "The monitor's settings" }), ...keptList(run)] : []),
    ...notesOf(run),
    el('p', { class: 'hint', text: (type ? `The meter was set to this screen type: ${type}.` : 'No screen type was chosen for the meter.') + " Results measured with different screen types can't be compared exactly." })), hdrDetails(run)];
}

function sessionResult(r) {
  const { setup, report, done } = r.session;
  return [el('h2', { text: resultName(r) }),
    el('p', { class: 'hint', text: [dayTime(r.time), setup.input, setup.meterKind === 'sim' && 'demo'].filter(Boolean).join(' · ') }),
    ...(done ? [] : [el('p', { text: "This calibration wasn't finished, so some results are missing." })]),
    ...reportCards(report, setup, true)];
}
