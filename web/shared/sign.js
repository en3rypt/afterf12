// Request signing, specification section 3.4.

import { hex, hmacSha256, sha256, utf8 } from './sha256.js';

export function b64uEncode(bytes) {
  return btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}

export function b64uDecode(str) {
  if (!/^[A-Za-z0-9_-]*$/.test(str) || str.length % 4 === 1) throw new Error('bad base64url');
  const binary = atob(str.replace(/-/g, '+').replace(/_/g, '/'));
  return Uint8Array.from(binary, (c) => c.charCodeAt(0));
}

export function randomNonce() {
  return b64uEncode(crypto.getRandomValues(new Uint8Array(12)));
}

export function deriveKey(secretBytes, deviceId) {
  return hmacSha256(secretBytes, utf8(`deck-device-v1\n${deviceId}`));
}

export function authHeader({ id, key }, method, pathWithQuery, body, nowMs, nonce = randomNonce()) {
  const ts = String(Math.trunc(nowMs));
  const message = ['v1', method, pathWithQuery, ts, nonce, hex(sha256(utf8(body)))].join('\n');
  return `v1 ${id} ${ts} ${nonce} ${hex(hmacSha256(key, utf8(message)))}`;
}
