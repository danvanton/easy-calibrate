'use strict';

// The live graphs next to the guided steps. The numbers come worked out from
// the server (state.graph); this file only draws them. Uses el() and fmt()
// from app.js.

const RGB = [
  { key: 'R', name: 'Red', color: 'var(--chart-r)', shape: 'circle' },
  { key: 'G', name: 'Green', color: 'var(--chart-g)', shape: 'square' },
  { key: 'B', name: 'Blue', color: 'var(--chart-b)', shape: 'triangle' },
];
const nits = (v) => fmt(v, v < 10 ? 2 : v < 100 ? 1 : 0);

function svgEl(parent, tag, attrs, text) {
  const e = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v);
  if (text !== undefined) e.textContent = text;
  parent.append(e);
  return e;
}

function marker(parent, shape, x, y, color) {
  const a = { fill: color, stroke: 'var(--panel)', 'stroke-width': 1.5 };
  if (shape === 'square') svgEl(parent, 'rect', { x: x - 4, y: y - 4, width: 8, height: 8, ...a });
  else if (shape === 'triangle') svgEl(parent, 'path', { d: `M${x} ${y - 5.5}L${x + 5} ${y + 4}L${x - 5} ${y + 4}Z`, ...a });
  else svgEl(parent, 'circle', { cx: x, cy: y, r: 4.5, ...a });
}

// drawLines draws one chart into box, at the box's real width so the text is
// as readable on a phone as on a laptop. It draws again when the width changes.
//   xs      a label for each position: an array of lines, or null for none
//   at      a number for each position, to space them by; evenly if left out
//   series  { name, color, values, shape?, dash?, end? }; end is the letter at the line's end
//   y       { lo, hi, ticks, log?, text(v) }; values outside are drawn at the edge with their number
//   ref     value of the dashed target line, if it is the same everywhere
//   tip(i)  lines of text for position i, or null
function drawLines(box, opt) {
  box.draw = () => {
    const w = box.clientWidth;
    if (!w) return; // hidden
    box.drawnAt = w;
    const lines = Math.max(...opt.xs.map((x) => (x ? x.length : 0)));
    const left = 42, right = 24, top = 10, plot = 160, h = top + plot + 8 + lines * 14;
    const { lo, hi } = opt.y;
    const scale = opt.y.log ? Math.log10 : (v) => v;
    const at = opt.at || opt.xs.map((_, i) => i), span = at[at.length - 1] - at[0];
    const X = (i) => left + (span ? (at[i] - at[0]) / span : 0.5) * (w - left - right - 16) + 8;
    const Y = (v) => top + plot - (scale(Math.max(lo, Math.min(hi, v))) - scale(lo)) / (scale(hi) - scale(lo)) * plot;
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
    for (const [k, v] of Object.entries({ viewBox: `0 0 ${w} ${h}`, width: w, height: h, role: 'img', 'aria-label': opt.label })) svg.setAttribute(k, v);
    for (const t of opt.y.ticks) {
      svgEl(svg, 'line', { x1: left, x2: w - right, y1: Y(t), y2: Y(t), stroke: 'var(--line)' });
      svgEl(svg, 'text', { x: left - 6, y: Y(t) + 4, 'text-anchor': 'end' }, opt.y.text(t));
    }
    if (opt.ref !== undefined) svgEl(svg, 'line', { x1: left, x2: w - right, y1: Y(opt.ref), y2: Y(opt.ref), stroke: 'var(--muted)', 'stroke-width': 1.5, 'stroke-dasharray': '5 4' });
    opt.xs.forEach((x, i) => (x || []).forEach((t, n) => svgEl(svg, 'text', { x: X(i), y: top + plot + 18 + n * 14, 'text-anchor': 'middle' }, t)));

    const hair = svgEl(svg, 'line', { y1: top, y2: top + plot, stroke: 'var(--muted)', visibility: 'hidden' });
    const ends = [];
    for (const s of opt.series) {
      let d = '', pen = false;
      s.values.forEach((v, i) => {
        if (v === null) { pen = false; return; }
        d += `${pen ? 'L' : 'M'}${X(i)} ${Y(v)}`;
        pen = true;
      });
      if (!d) continue;
      svgEl(svg, 'path', { d, fill: 'none', stroke: s.color, 'stroke-width': 2, 'stroke-linejoin': 'round', ...(s.dash ? { 'stroke-dasharray': s.dash } : {}) });
      s.values.forEach((v, i) => {
        if (v === null) return;
        if (s.shape) marker(svg, s.shape, X(i), Y(v), s.color);
        if (v < lo || v > hi) svgEl(svg, 'text', { x: X(i) + 8, y: Y(v) + (v > hi ? 12 : -4), class: 'edge' }, opt.y.text(Math.round(v)));
        if (s.end && s.values.slice(i + 1).every((n) => n === null)) ends.push({ t: s.end, x: X(i) + 9, y: Y(v) });
      });
    }
    // Letters at the line ends, moved apart where the lines meet.
    ends.sort((a, b) => a.y - b.y);
    ends.forEach((e, i) => { if (i) e.y = Math.max(e.y, ends[i - 1].y + 12); });
    const over = ends.length ? Math.max(0, ends[ends.length - 1].y - top - plot) : 0;
    for (const e of ends) svgEl(svg, 'text', { x: e.x, y: e.y - over + 4, class: 'end' }, e.t);

    const tip = el('div', { class: 'tip', hidden: '' });
    const show = (ev) => {
      const px = ev.clientX - svg.getBoundingClientRect().left;
      let i = 0;
      opt.xs.forEach((_, n) => { if (Math.abs(X(n) - px) < Math.abs(X(i) - px)) i = n; });
      const text = opt.tip(i);
      hair.setAttribute('visibility', text ? 'visible' : 'hidden');
      tip.hidden = !text;
      if (!text) return;
      hair.setAttribute('x1', X(i));
      hair.setAttribute('x2', X(i));
      tip.replaceChildren(...text.map((t, n) => el(n ? 'div' : 'b', { text: t })));
      tip.style.left = Math.max(0, Math.min(w - tip.offsetWidth, X(i) + (X(i) > w / 2 ? -tip.offsetWidth - 10 : 10))) + 'px';
    };
    svg.addEventListener('pointermove', show);
    svg.addEventListener('pointerdown', show);
    svg.addEventListener('pointerleave', () => { tip.hidden = true; hair.setAttribute('visibility', 'hidden'); });
    box.replaceChildren(svg, tip);
  };
  box.draw();
  plotSizes.observe(box);
}
const plotSizes = new ResizeObserver((es) => {
  for (const { target } of es) if (target.draw && target.clientWidth !== target.drawnAt) target.draw();
});

// balanceAxis fits the channel percentages, symmetric around 100. One very
// tinted dark gray shouldn't flatten everything else, so it stops at 50 and 150.
function balanceAxis(values, least) {
  const off = Math.max(least, ...values.filter((v) => v !== null).map((v) => Math.abs(v - 100)));
  const span = [5, 10, 20, 30, 50].find((s) => s >= off) || 50;
  return { lo: 100 - span, hi: 100 + span, ticks: [100 - span, 100 - span / 2, 100, 100 + span / 2, 100 + span], text: (v) => `${v}%` };
}

function balanceSeries(balances) {
  return RGB.map((c) => ({ name: c.name, color: c.color, shape: c.shape, end: c.key, values: balances.map((b) => (b ? b[c.key] : null)) }));
}
const balanceText = (b) => RGB.map((c) => `${c.name} ${fmt(b[c.key])}%`);

function legend(items) {
  return el('div', { class: 'legend' }, ...items.map((s) => {
    const key = el('span', {});
    const svg = svgEl(key, 'svg', { width: 24, height: 12, 'aria-hidden': 'true' });
    svgEl(svg, 'line', { x1: 0, x2: 24, y1: 6, y2: 6, stroke: s.color, 'stroke-width': 2, ...(s.dash ? { 'stroke-dasharray': s.dash } : {}) });
    if (s.shape) marker(svg, s.shape, 12, 6, s.color);
    key.append(s.name);
    return key;
  }));
}

const TARGET = { name: 'Target', color: 'var(--muted)', dash: '5 4' };

// figure returns a titled chart. It is drawn once it is on the page.
function figure(title, items, opt, later) {
  const box = el('div', { class: 'plot' });
  later.push(() => drawLines(box, opt));
  return el('div', {}, el('h3', { text: title }), legend(items), box);
}

function numbers(head, rows) {
  return el('table', {}, el('tr', {}, ...head.map((h) => el('th', { text: h }))),
    ...rows.map((r) => el('tr', {}, ...r.map((c) => el('td', { text: c })))));
}

let graphFor = '';

// renderGraphs draws state.graph. With the last few tries on screen the full
// gray graphs are folded away, since they only change during a sweep.
function renderGraphs(graph) {
  const unfold = ['before', 'sweep', 'done'].includes(state.step.phase); // the grays are changing, or this is the report
  const key = unfold + JSON.stringify(graph || null);
  if (key === graphFor) return; // nothing new: keep what the user opened
  graphFor = key;
  const steps = graph && graph.steps;
  const tries = graph && graph.tries && graph.tries.tries.length > 1 ? graph.tries : null; // one dot says nothing
  $('graphs').hidden = !steps && !tries;
  $('try-result').hidden = !tries || !tries.message;
  $('tries').hidden = !tries;
  $('steps-graph').hidden = !steps;
  const later = [];
  if (tries) renderTries(tries, later);
  if (steps) {
    const box = $('steps-graph');
    if (box.dataset.mode !== String(unfold)) { box.dataset.mode = unfold; box.open = unfold; }
    renderSteps(steps, later);
  }
  for (const f of later) f();
}

function renderTries(g, later) {
  const mark = { better: '✓ ', worse: '✗ ', same: '≈ ' }[g.result] || '';
  $('try-result').textContent = g.message ? mark + g.message : '';
  $('try-result').className = 'try-result ' + ({ better: 'good', worse: 'bad', same: 'warn' }[g.result] || '');

  // As many of the newest tries as fit, with room for the label under each.
  const width = ($('graphs').clientWidth || 360) - 36;
  const each = width > 640 && !g.color ? width / 2 : width;
  const from = Math.max(0, g.tries.length - Math.max(3, Math.min(8, Math.floor((each - 90) / 58) + 1)));
  const shown = g.tries.slice(from);
  const change = (c) => `${c.control} ${c.from} → ${c.to}`;
  const label = (t, i) => {
    const cs = t.changes || [];
    if (!cs.length) return [from + i ? 'again' : 'start'];
    if (cs.length > 1) return [`${cs.length}`, 'changes'];
    return [...cs[0].control.split(' ').slice(g.color ? 1 : 0), `→ ${cs[0].to}`];
  };
  const tip = (i) => {
    const t = shown[i];
    return [`Reading ${from + i + 1}`, ...(t.changes || []).map(change), ...(t.balance ? balanceText(t.balance) : []), `Error ${fmt(t.de)}`];
  };
  const xs = shown.map(label);
  const des = shown.map((t) => t.de);
  const top = [2, 4, 6, 10, 20, 40, 100].find((v) => v >= Math.max(...des, g.passDE)) || 200;
  const figs = [];
  if (!g.color) {
    const series = balanceSeries(shown.map((t) => t.balance));
    figs.push(figure('Color balance', [...series, TARGET], {
      label: `Red, green and blue for the last ${shown.length} readings of ${g.name}. The numbers are in the table below.`,
      xs, series, ref: 100, tip, y: balanceAxis(series.flatMap((s) => s.values), 5),
    }, later));
  }
  const err = [{ name: 'Error', color: 'var(--text)', shape: 'circle', values: des }];
  figs.push(figure('Error', [...err, { ...TARGET, name: `Target, under ${fmt(g.passDE)}` }], {
    label: `Error for the last ${shown.length} readings of ${g.name}. The numbers are in the table below.`,
    xs, series: err, ref: g.passDE, tip, y: { lo: 0, hi: top, ticks: [0, top / 2, top], text: (v) => String(v) },
  }, later));
  $('tries-title').textContent = `Did it help? ${g.name}, ${from ? `last ${shown.length} of ${g.tries.length} readings` : 'every reading so far'}`;
  $('tries-plots').className = g.color ? '' : 'plots';
  $('tries-plots').replaceChildren(...figs);
  $('tries-numbers').replaceChildren(numbers(['Reading', 'Change', ...(g.color ? [] : RGB.map((c) => c.name)), 'Error'],
    g.tries.map((t, i) => [i + 1, (t.changes || []).map(change).join(', ') || '–', ...(g.color ? [] : RGB.map((c) => fmt(t.balance[c.key]) + '%')), fmt(t.de)])));
}

function renderSteps(g, later) {
  const pts = g.points;
  const final = g.phase === 'sweep';
  const read = pts.filter((p) => p.y !== undefined).length;
  $('steps-title').textContent = `${final ? 'Every gray step, after adjusting' : 'Every gray step, before adjusting'}${read < pts.length ? ` (${read} of ${pts.length} read)` : ''}`;
  const xs = pts.map((p) => (p.level % 20 === 0 ? [`${p.level}%`] : null));
  const at = pts.map((p) => p.level);
  const series = balanceSeries(pts.map((p) => p.balance));
  const tip = (i) => {
    const p = pts[i];
    if (p.y === undefined) return null;
    const off = p.targetY > 0 ? ` (${p.y >= p.targetY ? '+' : ''}${fmt((p.y / p.targetY - 1) * 100, 0)}%)` : '';
    return [`${p.level}% gray`, ...(p.balance ? balanceText(p.balance) : []), `${nits(p.y)} nits`, ...(p.targetY > 0 ? [`target ${nits(p.targetY)}${off}`] : []),
      ...(p.beforeY !== undefined ? [`before ${nits(p.beforeY)}`] : [])];
  };

  // Brightness covers a few thousand to one, so it is on a log scale: on a
  // plain one, shadows that are four times too bright would look fine. A log
  // scale has no zero, so black is only in the table.
  const pos = (v) => (v > 0 ? v : null);
  const bright = [
    { name: 'Before', color: 'var(--chart-before)', values: pts.map((p) => pos(p.beforeY)) },
    { ...TARGET, values: pts.map((p) => pos(p.targetY)) },
    { name: 'Your ' + device(), color: 'var(--text)', shape: 'circle', values: pts.map((p) => (p.level > 0 ? pos(p.y) : null)) },
  ].map((s) => ({ ...s, values: s.values.map((v, i) => (pts[i].level > 0 ? v : null)) }));
  const all = bright.flatMap((s) => s.values).filter((v) => v !== null);
  const hi = Math.max(...all, 100) * 1.15;
  const ticks = [];
  for (let e = Math.max(-2, Math.floor(Math.log10(Math.min(...all, 1)))); 10 ** e <= hi; e++) ticks.push(Number((10 ** e).toPrecision(1)));
  const drawn = bright.filter((s) => s.values.some((v) => v !== null));

  $('steps-plots').replaceChildren(
    figure('Color balance', [...series, TARGET], {
      label: 'Red, green and blue at each gray step. The numbers are in the table below.',
      xs, at, series, ref: 100, tip, y: balanceAxis(series.flatMap((s) => s.values), 10),
    }, later),
    figure('Brightness, nits', drawn, {
      label: 'Brightness at each gray step against the target. The numbers are in the table below.',
      xs, at, series: drawn, tip, y: { lo: ticks[0], hi, ticks, log: true, text: (v) => String(v) },
    }, later));
  $('steps-note').textContent = pts.some((p) => p.targetY > 0) ? '' : 'The brightness target appears once 100% white has been read.';
  $('steps-numbers').replaceChildren(numbers(['Step', ...RGB.map((c) => c.name), 'Nits', 'Target'],
    pts.filter((p) => p.y !== undefined).map((p) => [`${p.level}%`, ...RGB.map((c) => (p.balance ? fmt(p.balance[c.key]) + '%' : '–')), nits(p.y), p.targetY > 0 ? nits(p.targetY) : '–'])));
}
