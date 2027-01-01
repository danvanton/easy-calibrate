'use strict';

// The guided setup's screens, drawn inside the step card. The app decides what
// is on them (internal/guide/prep.go). Uses the helpers in app.js.

let prepBusy = false;

function renderPrep(st) {
  const p = st.prep;
  $('prep').hidden = !p || st.kind !== 'prep';
  $('prep-nav').hidden = !p || !p.back;
  $('leave-row').hidden = !p;
  if (!p) return;
  $('prep-back').disabled = $('prep-leave').disabled = prepBusy || busy;
  if (st.kind !== 'prep') return;

  const box = $('prep-fields');
  const key = JSON.stringify([state.session.id, st.phase, st.title, p.value, p.readings]);
  if (box.dataset.for !== key) { // keep what was typed when the page refreshes
    box.dataset.for = key;
    box.replaceChildren();
    if (p.label) {
      const list = el('datalist', { id: 'prep-options' }, ...(p.options || []).map((o) => el('option', { value: o })));
      box.append(el('label', {}, p.label, el('input', { name: 'value', value: p.value || '', list: 'prep-options' })), list);
      if (p.options) box.append(el('p', { class: 'hint', text: 'The demo TV has: ' + p.options.join(', ') + '.' }));
    }
    if (p.numbers) {
      const now = state.session.controls;
      box.append(el('div', { class: 'grid3' }, ...p.numbers.map((c) => el('label', {}, c,
        el('input', { type: 'number', step: 'any', 'data-prep': c, value: now[c] || '' }))))); // an unset value is 0
    }
  }

  const tries = p.tries || [];
  $('prep-tries').replaceChildren(...(tries.length ? [el('table', {},
    el('tr', {}, ...['Choice', 'Measured', 'Error'].map((h) => el('th', { text: h }))),
    ...tries.map((t) => el('tr', { class: t.best ? 'best' : '' },
      el('td', { text: t.name + (t.best && tries.length > 1 ? ' (closest)' : '') }), el('td', { text: t.result }), el('td', { text: t.error }))))] : []));
  $('prep-facts').replaceChildren(...(p.facts || []).map((f) => el('li', {}, el('b', { text: f.name }), ' ' + f.value)));
  $('prep-actions').replaceChildren(...(p.actions || []).flatMap((a) => {
    // The main button is the one Enter presses.
    const b = el('button', { type: a.primary ? 'submit' : 'button', class: a.primary ? 'primary' : 'secondary', text: a.label, 'data-action': a.id });
    b.disabled = prepBusy;
    if (!a.primary) b.addEventListener('click', () => answerPrep(a.id));
    return a.hint ? [b, el('p', { class: 'hint', text: a.hint })] : [b];
  }));
}

async function answerPrep(action) {
  if (prepBusy || busy) return;
  const form = $('prep-form');
  const values = {};
  for (const inp of form.querySelectorAll('[data-prep]')) {
    if (inp.value.trim() !== '' && Number.isFinite(Number(inp.value))) values[inp.dataset.prep] = Number(inp.value);
  }
  const field = form.querySelector('[name=value]');
  prepBusy = true;
  showError(null);
  let moved = false;
  try {
    await api('POST', '/api/prep', { phase: state.step.phase, action, value: field ? field.value : '', values });
    moved = true;
  } catch (e) { showError(e); }
  prepBusy = false;
  await refresh();
  if (moved || !$('error').hidden) window.scrollTo(0, 0);
}

// app.js, which has the helpers, loads after this file.
document.getElementById('prep-form').addEventListener('submit', (ev) => {
  ev.preventDefault();
  const main = state.step.prep && (state.step.prep.actions || []).find((a) => a.primary);
  if (main) answerPrep(main.id);
});
document.getElementById('prep-back').addEventListener('click', () => answerPrep('back'));
document.getElementById('prep-leave').addEventListener('click', () => answerPrep('leave'));
