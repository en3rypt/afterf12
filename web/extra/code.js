// Typing the code, for a phone without a camera. The letters are the secret of
// the picture, written out. They stay in the field: they are never put into the
// address and never stored.

import { attachPress } from '/s/shared/press.js';
import { el } from '/s/shared/dom.js';
import { hex, sha256, utf8 } from '/s/shared/sha256.js';
import { b64uEncode } from '/s/shared/sign.js';

// As the program writes a code and names its offer.
const LETTERS = '0123456789ABCDEFGHJKMNPQRSTVWXYZ';
const LABEL = 'afterf12-pair-id-v1\n';

const SHORT = "This code isn't complete. It has 26 letters and digits.";
const REFUSED = "This code doesn't work. Compare it with the computer, or show a new one.";

// The 16 bytes that a typed text stands for, or null. 26 letters hold 130 bits,
// so the last two must be zero.
export function read(text) {
  const typed = text.toUpperCase().replace(/[\s\p{Pd}]/gu, '').replace(/O/g, '0').replace(/[IL]/g, '1');
  if (typed.length !== 26) return null;
  const bytes = new Uint8Array(16);
  let held = 0;
  let bits = 0;
  let filled = 0;
  for (const letter of typed) {
    const value = LETTERS.indexOf(letter);
    if (value < 0) return null;
    held = (held << 5) | value;
    bits += 5;
    if (bits >= 8) {
      bits -= 8;
      bytes[filled++] = held >> bits;
      held &= (1 << bits) - 1;
    }
  }
  return held ? null : bytes;
}

const offerId = (secret) => `p_${hex(sha256(Uint8Array.of(...utf8(LABEL), ...secret))).slice(0, 20)}`;

function button(type, label, handlers) {
  const node = el('button', { class: 'btn', type }, label);
  attachPress(node, handlers);
  return node;
}

// Puts "Type a code" below the sentence in place. pair(id, secret) gives the
// device, or null after it has painted over place.
export function offer(place, pair) {
  const field = el('input', {
    class: 'row',
    id: 'code',
    type: 'text',
    autocapitalize: 'characters',
    autocomplete: 'off',
    autocorrect: 'off',
    spellcheck: 'false',
    enterkeyhint: 'go',
    'aria-describedby': 'code-why',
  });
  const why = el('p', { class: 'note', id: 'code-why', role: 'alert' });

  const refuse = (text) => {
    why.textContent = text;
    field.setAttribute('aria-invalid', 'true');
    field.focus();
  };

  async function connect(event) {
    event.preventDefault();
    why.textContent = '';
    field.removeAttribute('aria-invalid');
    const secret = read(field.value);
    if (!secret) {
      refuse(SHORT);
      return;
    }
    const shown = [...place.childNodes];
    if (await pair(offerId(secret), b64uEncode(secret))) return;
    const said = place.textContent;
    // The page is on its way to the computer's name.
    if (said.startsWith('Connecting')) return;
    place.replaceChildren(...shown);
    refuse(said.startsWith("Can't reach") ? said : REFUSED);
  }

  const form = el('form', { onSubmit: connect },
    el('p', { class: 'note' }, el('label', { for: 'code' }, 'The code on the computer')),
    field,
    why,
    el('div', { class: 'actions' }, button('submit', 'Connect', {})));

  // The classes of the sheets, so that the gate needs no look of its own.
  const panel = el('div', { class: 'panel' });
  panel.append(el('div', { class: 'actions' }, button('button', 'Type a code', {
    onTap: () => {
      panel.replaceChildren(form);
      field.focus();
    },
  })));
  place.append(panel);
}
