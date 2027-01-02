// Typing the code, for a phone without a camera. The letters are the secret of
// the picture, written out. They stay in the field: they are never put into the
// address and never stored.

import { button } from '/s/extra/frame.js';
import { NETWORK } from '/s/phone/pair.js';
import { el } from '/s/shared/dom.js';
import { attachPress } from '/s/shared/press.js';
import { hex, sha256, utf8 } from '/s/shared/sha256.js';
import { b64uEncode } from '/s/shared/sign.js';
import { mark, symbol } from '/s/shared/symbols.js';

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

// Puts "Type the code" under words, for a phone without a camera. onTap shows the page of the field.
export function offer(words, onTap) {
  const node = button('fr-b st-type', 'Type the code', { onTap });
  node.prepend(symbol('keyboard', 20));
  words.after(node);
}

// The field, what it refuses, and "Connect". connect(id, secret) pairs. node is put on the page, and refused(why) is
// called once it is there: why is 'away' for a computer that did not answer, another word for a code that it refused,
// and nothing if no code has been sent.
export function codeForm(connect) {
  const field = el('input', {
    class: 'st-field',
    id: 'code',
    type: 'text',
    autocapitalize: 'characters',
    autocomplete: 'off',
    autocorrect: 'off',
    spellcheck: 'false',
    enterkeyhint: 'go',
    'aria-describedby': 'code-why',
  });
  const why = el('p', { class: 'fr-note', id: 'code-why', role: 'alert' });

  const clear = () => {
    why.replaceChildren();
    field.removeAttribute('aria-invalid');
  };
  const refuse = (text) => {
    const sign = mark('cross');
    sign.classList.add('fr-bad');
    why.replaceChildren(sign, el('span', {}, text));
    field.setAttribute('aria-invalid', 'true');
    field.focus();
  };

  async function submit(event) {
    event.preventDefault();
    clear();
    const secret = read(field.value);
    if (!secret) {
      refuse(SHORT);
      return;
    }
    // Once it has paired, the code is nowhere any more.
    if (await connect(offerId(secret), b64uEncode(secret))) field.value = '';
  }

  const send = el('button', { class: 'btn fr-b fr-prime', type: 'submit' }, 'Connect');
  attachPress(send, {});
  const node = el('form', { class: 'st-form', onSubmit: submit },
    el('label', { class: 'cap', for: 'code' }, 'The code on the computer'),
    field,
    why,
    send);

  return {
    node,
    refused(reason) {
      if (reason) {
        refuse(reason === 'away' ? NETWORK : REFUSED);
        return;
      }
      clear();
      field.focus();
    },
  };
}
