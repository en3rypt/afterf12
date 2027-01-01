// The twelve settings of a style: what each is called, what it changes and its control. It shows what it is given and
// says what the person set; it saves nothing.

import { el, clamp } from '/s/shared/dom.js';

// From the lowest value to the highest; the program takes no other.
const BOUNDS = {
  hue: [0, 359], tint: [0, 100], hue2: [0, 359], corners: [0, 18], gap: [4, 10],
};
const STEP = { ArrowLeft: -10, ArrowDown: -10, ArrowRight: 10, ArrowUp: 10 }; // with Shift

const degrees = (n) => `${n}°`;
const pixels = (n) => `${n} px`;

// Under its heading: the setting, its name, what it changes, and its choices or how its number is written.
const GROUPS = [
  ['Colour and ground', [
    ['light', 'Base', 'A dark deck with light words, or a light one with dark words.', [[false, 'Dark'], [true, 'Light']]],
    ['hue', 'Colour', 'The colour of the ground and the keys.', degrees],
    ['tint', 'Tint', 'How strongly that colour shows.', String],
    ['contrast', 'Contrast', 'How far the keys and words stand out from the ground.',
      [['gentle', 'Gentle'], ['normal', 'Normal'], ['strong', 'Strong']]],
    ['pools', 'Ground', 'One even colour behind the keys, or soft pools of colour.', [[false, 'Plain'], [true, 'Pools']]],
    ['hue2', 'Second colour', 'The colour of the second pool on the ground.', degrees],
  ]],
  ['Keys', [
    ['surface', 'Surface', 'What a key is made of: flat, raised, see-through or only an outline.',
      [['matte', 'Matte'], ['soft', 'Soft'], ['glass', 'Glass'], ['contrast', 'Contrast']]],
    ['corners', 'Corners', 'How round the corners of the keys are.', pixels],
    ['gap', 'Gap', 'The space between the keys.', pixels],
  ]],
  ['Names and signals', [
    ['weight', 'Weight', 'How heavy the names on the keys are.', [[500, '500'], [600, '600'], [700, '700']]],
    ['mark', 'Mark', 'The picture on a key: a drawing alone, or on a coloured plate.', [['plain', 'Plain'], ['plate', 'On a plate']]],
    ['hold', 'Hold signal', 'What fills while a key that needs it is held.',
      [['ring', 'Ring'], ['line', 'Bottom line'], ['key', 'Whole key']]],
  ]],
];
const STACKED = ['surface', 'hold']; // too wide to stand beside their name

// In the order of a style's file.
export const SETTINGS = GROUPS.flatMap(([, rows]) => rows.map(([key]) => key));

// onInput(settings, key) while a slider moves; onChange(settings, key, repeat) when a value is set. repeat says that a
// held key set it, as part of the change before.
export function createMaker({ onInput, onChange }) {
  let values = null;
  let off = ''; // the id of what says why nothing can be set, or ''
  const rows = new Map();

  // A control that can't be set says why: everything at once, or its own reason.
  function lock(control, own) {
    const why = [off, own].filter(Boolean).join(' ');
    if (why) {
      control.setAttribute('aria-disabled', 'true');
      control.setAttribute('aria-describedby', why);
    } else {
      control.removeAttribute('aria-disabled');
      control.removeAttribute('aria-describedby');
    }
  }

  function slider(key, name, about, write) {
    const [min, max] = BOUNDS[key];
    const id = `sy-${key}`;
    const input = el('input', {
      type: 'range', id, min, max, step: 1, class: write === degrees ? 'sy-range sy-hues' : 'sy-range', title: about,
    });
    const value = el('span', { class: 'sy-val', 'aria-hidden': 'true' });
    const why = key === 'hue2' && el('p', { class: 'sy-why', id: `${id}-why` }, 'Needs pools');
    const locked = () => input.hasAttribute('aria-disabled');
    let repeat = false;
    const show = (n) => {
      input.value = n;
      input.style.setProperty('--v', `${(100 * (n - min)) / (max - min)}%`);
      input.setAttribute('aria-valuetext', write(n));
      value.textContent = write(n);
    };
    input.addEventListener('pointerdown', () => { repeat = false; });
    input.addEventListener('keydown', (e) => {
      repeat = e.repeat;
      const by = STEP[e.key];
      if (!by) return;
      if (locked()) e.preventDefault();
      if (locked() || !e.shiftKey) return;
      e.preventDefault();
      const next = clamp(Number(input.value) + by, min, max);
      if (next === Number(input.value)) return;
      input.value = next;
      for (const type of ['input', 'change']) input.dispatchEvent(new Event(type, { bubbles: true }));
    });
    input.addEventListener('input', () => {
      if (locked()) {
        show(values[key]);
        return;
      }
      show(Number(input.value));
      onInput({ ...values, [key]: Number(input.value) }, key);
    });
    input.addEventListener('change', () => {
      if (!locked()) onChange({ ...values, [key]: Number(input.value) }, key, repeat);
    });
    return {
      kids: [el('label', { class: 'sy-name', for: id, title: about }, name), input, value],
      after: why,
      paint() {
        const needs = key === 'hue2' && !values.pools;
        show(values[key]);
        lock(input, needs && why.id);
        if (why) why.hidden = !needs;
      },
    };
  }

  function choice(key, name, about, choices) {
    const id = `sy-${key}`;
    const why = key === 'hold' && el('p', { class: 'sy-why', id: `${id}-why` }, 'A ring needs a plate.');
    const buttons = choices.map(([word, text]) => el('button', {
      type: 'button',
      title: about,
      onClick: (e) => {
        if (e.currentTarget.hasAttribute('aria-disabled') || values[key] === word) return;
        const next = { ...values, [key]: word };
        // A ring goes round a plate: without one the line says it, in the same step.
        if (key === 'mark' && word === 'plain' && next.hold === 'ring') next.hold = 'line';
        onChange(next, key, false);
      },
    }, text));
    return {
      kids: [el('span', { class: 'sy-name', id, title: about }, name),
        el('div', { class: 'seg wide', role: 'group', 'aria-labelledby': id }, buttons)],
      after: why,
      paint() {
        const needs = key === 'hold' && values.mark === 'plain';
        buttons.forEach((button, i) => {
          const [word] = choices[i];
          button.setAttribute('aria-pressed', String(values[key] === word));
          lock(button, needs && word === 'ring' && why.id);
        });
        if (why) why.hidden = !needs;
      },
    };
  }

  const groups = GROUPS.map(([title, list]) => el('section', { class: 'sect' }, el('h3', {}, title), list.map(
    ([key, name, about, how]) => {
      const row = Array.isArray(how) ? choice(key, name, about, how) : slider(key, name, about, how);
      row.error = el('p', { class: 'error sy-error', role: 'alert' });
      rows.set(key, row);
      const kind = STACKED.includes(key) ? 'sy-set sy-stack' : `sy-set${Array.isArray(how) ? ' sy-span' : ''}`;
      return el('div', { class: 'sy-item' }, el('div', { class: kind }, row.kids), row.after, row.error);
    },
  )));
  // Side by side in a narrow window.
  const node = [el('div', { class: 'sy-col' }, groups[0]), el('div', { class: 'sy-col' }, groups.slice(1))];

  return {
    node,
    // why: the id of what says why nothing can be set, or ''.
    show(settings, why = '') {
      values = { ...settings };
      off = why;
      for (const row of rows.values()) row.paint();
    },
    // The setting whose preview could not be drawn; none without one.
    failed(key) {
      for (const [name, row] of rows) {
        const text = name === key ? 'The preview couldn\'t be drawn. Try again.' : '';
        if (row.error.textContent !== text) row.error.textContent = text;
      }
    },
  };
}
