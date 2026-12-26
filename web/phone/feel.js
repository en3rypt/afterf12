// Vibration and full screen.

import { store } from './pair.js';

const PATTERNS = { down: 8, hold: 20, fail: [30, 60, 30], call: [40, 80, 40] };

export const canBuzz = () => 'vibrate' in navigator;
export const buzzOn = () => store.get('deck.buzz') !== '0';
export const toggleBuzz = () => store.set('deck.buzz', buzzOn() ? '0' : null);

export function buzz(kind) {
  // Chrome refuses, with a console message, before the first tap.
  if (!canBuzz() || !buzzOn() || navigator.userActivation?.hasBeenActive === false) return;
  navigator.vibrate(PATTERNS[kind]);
}

export const canFull = () => !!document.fullscreenEnabled;
export const isFull = () => !!document.fullscreenElement;

export function goFull() {
  if (!isFull()) document.documentElement.requestFullscreen().catch(() => {});
}
