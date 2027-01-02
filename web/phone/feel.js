// Vibration and full screen.

import { store } from './pair.js';

const PATTERNS = {
  down: 8, hold: 20, fail: [30, 60, 30], call: [40, 80, 40], done: 40,
};

export const canBuzz = () => 'vibrate' in navigator;

// A choice of this phone, kept in its storage.
const choice = (key, first) => {
  const on = () => (store.get(key) ?? (first ? '1' : '0')) === '1';
  return { on, toggle: () => store.set(key, on() ? '0' : '1') };
};
export const choices = {
  buzz: choice('deck.buzz', true),
  sound: choice('deck.sound', false),
  done: choice('deck.done', true),
  rest: choice('deck.rest', false), // the rest screen
  far: choice('deck.far', false), // larger text
};

export function buzz(kind) {
  // Chrome refuses, with a console message, before the first tap.
  if (!canBuzz() || !choices.buzz.on() || navigator.userActivation?.hasBeenActive === false) return;
  navigator.vibrate(PATTERNS[kind]);
}

export const canFull = () => !!document.fullscreenEnabled;
export const isFull = () => !!document.fullscreenElement;

export function goFull() {
  if (!isFull()) document.documentElement.requestFullscreen().catch(() => {});
}
