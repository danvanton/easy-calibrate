'use strict';

// The drawings at the top of each step: the TV with the meter on it, the menu
// with the line to change lit up, and the grays before and after. They are
// drawn here, so that they always show the step's own values. Uses el() and
// svgEl() from app.js and graphs.js.

const PATTERN_COLORS = { Red: '#b00000', Green: '#0d8a2c', Blue: '#2242c8', Cyan: '#0f8f98', Magenta: '#a0249a', Yellow: '#a89a14' };

// patternColor is roughly what a pattern looks like. It is for recognizing it,
// never for measuring.
function patternColor(p) {
  if (PATTERN_COLORS[p.color]) return PATTERN_COLORS[p.color];
  const v = Math.round(p.level * 2.55);
  return `rgb(${v}, ${v}, ${v})`;
}

function svgBox(w, h, label) {
  const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  svg.setAttribute('viewBox', `0 0 ${w} ${h}`);
  if (label) { svg.setAttribute('role', 'img'); svg.setAttribute('aria-label', label); } else svg.setAttribute('aria-hidden', 'true');
  return svg;
}

// screenPicture draws a TV or monitor showing a pattern, with the meter on it.
function screenPicture(fill, monitor, label) {
  const svg = svgBox(300, 212, label);
  svg.classList.add('screen-pic');
  const frame = { fill: '#000', stroke: 'var(--pic-line)', 'stroke-width': 4 };
  const leg = { stroke: 'var(--pic-line)', 'stroke-width': 5, 'stroke-linecap': 'round', fill: 'none' };
  svgEl(svg, 'rect', { x: 4, y: 14, width: 292, height: 168, rx: 6, ...frame });
  svgEl(svg, 'path', { d: monitor ? 'M150 184V204M112 206H188' : 'M84 186L70 206M216 186L230 206', ...leg });
  svgEl(svg, 'rect', { x: 104, y: 52, width: 92, height: 92, fill, ...(fill === 'rgb(0, 0, 0)' ? { stroke: 'var(--pic-line)', 'stroke-dasharray': '4 4' } : {}) });
  svgEl(svg, 'path', { d: 'M150 2V78', stroke: '#8d8d8d', 'stroke-width': 3 });
  svgEl(svg, 'circle', { cx: 150, cy: 98, r: 21, fill: '#2e2e2e', stroke: '#f4f4f4', 'stroke-width': 3 });
  svgEl(svg, 'circle', { cx: 150, cy: 98, r: 7, fill: '#d6d6d6' });
  return svg;
}

// videoPicture is the same with several patterns one after another.
function videoPicture() {
  const svg = screenPicture('rgb(128, 128, 128)', false, 'The TV playing a video of patterns, with the meter flat on it');
  ['#1c1c1c', '#5c5c5c', '#a8a8a8', '#0d8a2c', '#2242c8', '#b00000'].forEach((fill, i) => svgEl(svg, 'rect', { x: 78 + i * 25, y: 156, width: 19, height: 12, fill, stroke: 'var(--pic-line)' }));
  return svg;
}

// menuPicture draws a menu. Each row is { name, from, to, on }: the lit row
// shows the old and the new value. It is a sketch: real menus look different,
// but have the same names in them.
function menuPicture(title, rows) {
  const value = (r) => (r.to === undefined ? [r.from ?? ''] : r.from === undefined ? [r.to] : [r.from, ' → ', r.to]);
  return el('div', { class: 'menu-pic' }, el('div', { class: 'menu-title', text: title }),
    ...rows.map((r) => el('div', { class: r.on ? 'on' : '' }, el('span', { text: r.name }), el('span', {}, ...value(r).map(signed)))));
}

// pathPicture draws the way through the menus, one line per level, with the
// setting itself lit.
function pathPicture(path, likely, value) {
  const names = [...path, ...likely];
  return el('div', { class: 'menu-pic path-pic' }, ...names.map((n, i) => {
    const on = i === names.length - 1;
    return el('div', { class: (on ? 'on' : '') + (i >= path.length ? ' likely' : ''), style: `padding-left:${16 + i * 14}px` }, el('span', { text: n }), el('span', { text: on ? value || '' : '' }));
  }));
}

// rampPicture draws rows of grays with the tint that was measured. sets is
// [{ label, grays: [{ level, rgb: [r, g, b] in percent }] }].
function rampPicture(sets) {
  const encode = (v) => Math.round(255 * (v <= 0.0031308 ? 12.92 * v : 1.055 * v ** (1 / 2.4) - 0.055));
  return el('div', { class: 'ramps' }, ...sets.flatMap((s, i) => [
    el('div', { class: i === sets.length - 1 ? 'ramp-label now' : 'ramp-label', text: s.label }),
    el('div', { class: 'ramp', 'aria-hidden': 'true' }, ...s.grays.map((g) => {
      const light = (g.level / 100 * 0.9) ** 2.2;
      return el('div', { style: `background:rgb(${g.rgb.map((c) => encode(Math.min(1, Math.max(0, light * c / 100)))).join(',')})` });
    })),
  ]));
}

// signed writes negative numbers with a real minus sign.
const signed = (v) => String(v).replace(/^-(?=\d)/, '−');

// stepPicture is the drawing for a step of the guided session, or null.
function stepPicture(st, s) {
  const w = st.where;
  const now = s.controls;
  if (st.kind === 'adjust' || st.kind === 'enter' || st.kind === 'pick') {
    const changes = st.changes || [];
    const short = (c) => { // "Red Hue" is only "Hue" once the menu is set to Red
      const color = /^color:(\w+)$/.exec(st.phase);
      if (st.phase.startsWith('map:')) return c; // several levels at once
      return color ? c.replace(color[1] + ' ', '') : c.replace(/ [\d.]+%$/, '');
    };
    const rows = st.controls.map((c) => {
      const to = changes.find((x) => x.control === c);
      if (st.kind === 'pick') return { name: c, to: (to && to.choice) || 'another choice', on: true };
      if (st.kind === 'enter') return { name: short(c), from: '?', on: true };
      return to ? { name: short(c), from: to.from, to: to.to, on: true } : { name: short(c), from: now[c] };
    });
    const color = /^color:(\w+)$/.exec(st.phase), level = st.phase.startsWith('fine:') && / ([\d.]+)%$/.exec(st.controls[0]);
    if (color) rows.unshift({ name: 'Color', from: color[1] });
    if (level) rows.unshift({ name: 'Level', from: level[1] + '%' });
    const names = w ? [...w.path, ...(w.likely || [])] : [];
    // A setting that is a menu line of its own has the menu it is in as title.
    const title = names.filter((n) => n.toLowerCase() !== st.controls[0].toLowerCase()).pop();
    return menuPicture(title || (color ? 'Color settings' : st.controls.includes('Red') ? 'Color temperature' : /^(gain|offset|fine|map)/.test(st.phase) ? 'White balance' : 'Picture settings'), rows);
  }
  if (st.kind === 'prep' && w) return pathPicture(w.path, w.likely || [], st.prep.value);
  if (st.kind === 'choose' && w) return pathPicture(w.path, w.likely || []);
  if (st.video) return videoPicture();
  if (st.patch && st.kind !== 'done') return screenPicture(patternColor(st.patch), s.setup.monitor, `The ${device()} showing the pattern, with the meter flat on it`);
  return null;
}

// balanceOf takes the grays that have a color to show out of a report.
function reportRamps(rep) {
  const grays = (k) => rep.rows.filter((r) => r.scored && r[k]).map((r) => ({ level: r.level, rgb: [r[k].balance.R, r[k].balance.G, r[k].balance.B] }));
  const sets = [];
  if (rep.before) sets.push({ label: `Before: average error ${fmt(rep.before.avgDE)}`, grays: grays('before') });
  if (rep.after) sets.push({ label: `Now: average error ${fmt(rep.after.avgDE)}`, grays: grays('after') });
  return sets.length ? rampPicture(sets) : null;
}

// ---------- The small drawings on Setup's choices ----------

const TILES = {
  tv: (s) => { svgEl(s, 'rect', { x: 2, y: 2, width: 80, height: 46, rx: 3, ...TILE_LINE }); svgEl(s, 'path', { d: 'M24 50L20 56M60 50L64 56', ...TILE_LINE }); },
  monitor: (s) => { svgEl(s, 'rect', { x: 10, y: 2, width: 64, height: 42, rx: 3, ...TILE_LINE }); svgEl(s, 'path', { d: 'M42 45V54M28 56H56', ...TILE_LINE }); },
  hdr: (s) => tileRamp(s, [0, 20, 60, 130, 255], 12),
  sdr: (s) => tileRamp(s, [30, 70, 110, 150, 190], 12),
  controls: (s) => [[14, 30], [29, 58], [44, 44]].forEach(([y, x]) => { svgEl(s, 'path', { d: `M8 ${y}H76`, ...TILE_LINE }); svgEl(s, 'circle', { cx: x, cy: y, r: 6, fill: '#f4f4f4' }); }),
  profile: (s) => { svgEl(s, 'rect', { x: 10, y: 4, width: 64, height: 50, rx: 3, ...TILE_LINE }); svgEl(s, 'path', { d: 'M10 14H74', ...TILE_LINE }); svgEl(s, 'path', { d: 'M28 34L38 43L57 24', ...TILE_LINE, stroke: '#f4f4f4', 'stroke-width': 4 }); },
  guide: (s) => [14, 29, 44].forEach((y, i) => { svgEl(s, 'rect', { x: 8, y: y - 6, width: 68, height: 12, rx: 2, fill: i === 1 ? '#f4f4f4' : '#4a4a4a' }); }),
  enter: (s) => [14, 29, 44].forEach((y) => { svgEl(s, 'path', { d: `M8 ${y}H40`, ...TILE_LINE }); svgEl(s, 'rect', { x: 48, y: y - 6, width: 28, height: 12, rx: 2, ...TILE_LINE }); }),
  quick: (s) => tileBars(s, [44, 22]),
  thorough: (s) => tileBars(s, [44, 22, 14, 8, 6]),
  meter: (s) => { svgEl(s, 'path', { d: 'M42 2V16', ...TILE_LINE }); svgEl(s, 'circle', { cx: 42, cy: 34, r: 19, fill: '#2e2e2e', stroke: '#f4f4f4', 'stroke-width': 3 }); svgEl(s, 'circle', { cx: 42, cy: 34, r: 7, fill: '#d6d6d6' }); },
  unknown: (s) => { tileScreen(s); svgEl(s, 'path', { d: 'M34 20A8 8 0 1 1 42 29V33', ...TILE_LINE, stroke: '#f4f4f4' }); svgEl(s, 'circle', { cx: 42, cy: 40, r: 2.2, fill: '#f4f4f4' }); },
  dots: (s) => { tileScreen(s); [14, 25, 36].forEach((y) => [20, 31, 42, 53, 64].forEach((x) => svgEl(s, 'circle', { cx: x, cy: y, r: 3, fill: '#f4f4f4' }))); },
  wide: (s) => { tileScreen(s); tileLamps(s, 5, 9); },
  led: (s) => { tileScreen(s); tileLamps(s, 5, 4); },
  oled: (s) => { tileScreen(s, '#000'); svgEl(s, 'circle', { cx: 42, cy: 25, r: 7, fill: '#f4f4f4' }); },
  rgboled: (s) => { tileScreen(s, '#000'); [34, 42, 50].forEach((cx) => svgEl(s, 'circle', { cx, cy: 25, r: 3.5, fill: '#f4f4f4' })); },
  qdoled: (s) => { tileScreen(s, '#000'); [[42, 18], [34, 31], [50, 31]].forEach(([cx, cy]) => svgEl(s, 'circle', { cx, cy, r: 5, fill: '#f4f4f4' })); },
  tubes: (s) => { tileScreen(s); [15, 25, 35].forEach((y) => svgEl(s, 'path', { d: `M18 ${y}H66`, ...TILE_LINE, stroke: '#f4f4f4' })); },
  crt: (s) => { svgEl(s, 'rect', { x: 10, y: 4, width: 64, height: 50, rx: 6, ...TILE_LINE }); svgEl(s, 'path', { d: 'M18 14Q42 9 66 14Q69 29 66 44Q42 49 18 44Q15 29 18 14Z', ...TILE_LINE, stroke: '#f4f4f4' }); },
  demo: (s) => { svgEl(s, 'circle', { cx: 42, cy: 30, r: 22, fill: 'none', stroke: 'var(--pic-line)', 'stroke-width': 3, 'stroke-dasharray': '6 5' }); svgEl(s, 'path', { d: 'M36 20L52 30L36 40Z', fill: '#f4f4f4' }); },
};
const TILE_LINE = { fill: 'none', stroke: 'var(--pic-line)', 'stroke-width': 3, 'stroke-linecap': 'round', 'stroke-linejoin': 'round' };
function tileRamp(s, grays, y) { grays.forEach((g, i) => svgEl(s, 'rect', { x: 4 + i * 15.2, y, width: 15.4, height: 36, fill: `rgb(${g}, ${g}, ${g})` })); svgEl(s, 'rect', { x: 4, y, width: 76, height: 36, ...TILE_LINE, 'stroke-width': 2 }); }
function tileScreen(s, fill = 'none') { svgEl(s, 'rect', { x: 6, y: 2, width: 72, height: 46, rx: 3, ...TILE_LINE, fill }); }
function tileLamps(s, n, height) { for (let i = 0; i < n; i++) svgEl(s, 'rect', { x: 13 + i * 12.5, y: 40 - height, width: 8, height, fill: '#f4f4f4' }); }
function tileBars(s, hs) { hs.forEach((h, i) => svgEl(s, 'rect', { x: 8 + i * 14, y: 52 - h, width: 10, height: h, fill: i === hs.length - 1 ? '#f4f4f4' : '#6e6e6e' })); svgEl(s, 'path', { d: 'M4 54H80', ...TILE_LINE, 'stroke-width': 2 }); }

function drawTiles() {
  for (const box of document.querySelectorAll('[data-tile]')) {
    const svg = svgBox(84, 58);
    TILES[box.dataset.tile](svg);
    box.replaceChildren(svg);
  }
  // The question is the name of its group of choices.
  for (const box of document.querySelectorAll('.tiles')) {
    const h = box.closest('.page').querySelector('h2');
    h.id = 'ask-' + box.closest('.page').dataset.page;
    box.setAttribute('role', 'radiogroup');
    box.setAttribute('aria-labelledby', h.id);
  }
}

// ---------- How far along it is ----------

// stagesOf names the parts of a calibration, and says which one a phase is in.
function stagesOf(setup, phase) {
  const list = [['Setup', /^(setup|prep:)/], ['First look', /^(before|white)$/], ['Brightness', /^(contrast|gamma|brightness|peak)$/],
    ['Grays', /^(noise|gain|offset|best|fine|map)/], ['Colors', /^colors?[:?]/], ['Check', /^(sweep|done)$/]]
    .filter(([n]) => !(n === 'Colors' && !setup.color) && !(n === 'Brightness' && !setup.brightness));
  return { names: list.map(([n]) => n), at: list.findIndex(([, re]) => re.test(phase)) };
}

// renderStages draws the bar at the top. detail is what comes after the name.
function renderStages(names, at, detail) {
  const box = $('stages');
  box.hidden = at < 0;
  if (at < 0) return;
  const key = JSON.stringify([names, at, detail]);
  if (box.dataset.for === key) return;
  box.dataset.for = key;
  box.replaceChildren(el('p', {}, el('b', { text: names[at] }), detail ? ': ' + detail : ''),
    el('ol', { 'aria-label': `Step ${at + 1} of ${names.length}` }, ...names.map((n, i) =>
      el('li', { class: i < at ? 'past' : i === at ? 'now' : '', ...(i === at ? { 'aria-current': 'step' } : {}) }, el('span', { text: n })))));
}
