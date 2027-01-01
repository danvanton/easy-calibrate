'use strict';

// Setup, one question per screen. The form holds every answer at once; this
// file only decides which question is up, and lists the answers at the end.
// Uses the helpers in app.js.

// The questions in order, each with when it applies.
const onTV = () => device() === 'TV';
const PAGES = [
  ['device', () => true],
  ['hdr', () => !onTV()],
  ['hdr-guided', () => !onTV() && hdrOn() && !laptopOnly],
  ['way', () => !onTV() && !hdrOn() && !laptopOnly],
  ['model', () => !hdrChosen()],
  ['signal', onTV],
  ['guided', onTV],
  ['settings', () => !hdrChosen() && !guidedSetup()],
  ['values', () => !hdrChosen() && !guidedSetup()],
  ['goal', () => !hdrChosen()],
  ['meter', () => true],
  ['screen', () => realMeter()],
  ['patterns', onTV],
  ['ready', () => !hdrChosen()],
  ['hdr-ready', () => hdrChosen()],
];
let setupPage = 'device';
let reviewing = false; // the answers have been listed, so Continue goes back to them

const setupPages = () => PAGES.filter(([, applies]) => applies()).map(([id]) => id);
const lastPage = (id) => id === 'ready' || id === 'hdr-ready';

// renderSetupPage shows the current question.
function renderSetupPage() {
  const pages = setupPages();
  if (!pages.includes(setupPage)) setupPage = pages[0];
  for (const p of document.querySelectorAll('#setup-form .page')) p.hidden = p.dataset.page !== setupPage;
  const first = setupPage === pages[0];
  $('next').hidden = lastPage(setupPage);
  $('start').hidden = setupPage !== 'ready';
  $('setup-back').hidden = first;
  $('hdr-installed').classList.toggle('elsewhere', !first);
  if (setupPage === 'ready') renderAnswers();
}

function goToPage(id) {
  showError(null);
  setupPage = id;
  if (lastPage(id)) reviewing = true;
  if (id === 'screen') openScreenType();
  else if (lastPage(id) && realMeter() && !meterTypes) loadMeterTypes();
  render();
  window.scrollTo(0, 0);
}

async function nextPage() {
  if (['device', 'hdr'].includes(setupPage) && !onTV()) await lookForMonitors();
  const pages = setupPages();
  // A changed answer can bring up questions that weren't asked, so only the
  // ones that depend on nothing else go straight back to the list.
  const alone = ['model', 'goal', 'screen', 'patterns', 'values'].includes(setupPage);
  goToPage(reviewing && alone ? pages[pages.length - 1] : pages[pages.indexOf(setupPage) + 1]);
}

const picked = (name) => {
  const r = document.querySelector(`#setup-form [name=${name}]:checked`);
  return r ? r.closest('.tile').querySelector('b').textContent : '';
};

function renderAnswers() {
  const f = $('setup-form');
  const rows = [
    ['device', onTV() ? 'TV' : 'Monitor', f.tv.value.trim() || picked('device'), 'model'],
    onTV() && ['signal', 'Picture', picked('format'), 'signal'],
    onTV() && ['guided', 'Settings', guidedSetup() ? 'Guide me' : f.pictureMode.value.trim() || 'Entered by hand', guidedSetup() ? 'guided' : 'settings'],
    !onTV() && ['settings', 'Settings', f.pictureMode.value.trim() || 'Entered by hand', 'settings'],
    ['goal', 'How far', `${picked('level')}, ${f.color.checked ? 'grays and colors' : 'grays only'}`, 'goal'],
    ['meter', 'Meter', f.meterKind.value === 'sim' ? 'Demo' : 'Connected meter', 'meter'],
    realMeter() && ['screen', 'Screen', usedAs(screenRequest()), 'screen'],
  ].filter(Boolean);
  $('answers').replaceChildren(...rows.map(([, name, value, page]) => {
    const b = button('Change', 'link', () => goToPage(page));
    b.setAttribute('aria-label', `Change ${name.toLowerCase()}`);
    return el('div', {}, el('dt', { text: name }), el('dd', {}, el('span', { text: value }), b));
  }));
}

// bindSetup is called by app.js, which loads after this file.
function bindSetup() {
  $('setup-back').addEventListener('click', () => {
    const pages = setupPages();
    goToPage(pages[Math.max(0, pages.indexOf(setupPage) - 1)]);
  });
  $('fill-blank').addEventListener('click', () => goToPage('settings'));
  drawTiles();
  bindScreenType();
}
