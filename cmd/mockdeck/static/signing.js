// Signs random requests with the pages' own code and has the mock work them out
// again in Go. Every value is made at run time, so each run is different.

import { hex } from '/s/shared/sha256.js';
import { authHeader, b64uEncode, deriveKey, randomNonce } from '/s/shared/sign.js';

const CASES = 20;

const BODIES = [
  '',
  '{"rid":"r1","keyId":"k1","held":false}',
  '{"name":"Zoë’s café phone 📱🎛️","note":"naïve façade 👍"}',
  JSON.stringify({ text: 'More than two hundred bytes. '.repeat(12) }),
];

const random = (length) => crypto.getRandomValues(new Uint8Array(length));

// check runs one case and returns what it sent and what was wrong, if anything.
async function check(i) {
  const secret = random(16);
  // Every fifth case signs with the secret itself, as pairing does.
  const pairing = i % 5 === 4;
  const deviceId = `${pairing ? 'p' : 'd'}_${hex(random(8))}`;
  const key = pairing ? secret : deriveKey(secret, deviceId);
  const body = BODIES[i % BODIES.length];
  const method = body === '' && i % 8 === 0 ? 'GET' : 'POST';
  const paths = [`/api/run?id=r_${hex(random(4))}`, '/api/press', '/api/approval'];
  const path = paths[i % paths.length];
  const ts = Date.now();
  const nonce = randomNonce();
  const header = authHeader({ id: deviceId, key }, method, path, body, ts, nonce);
  const sent = `${method} ${path}, ${new TextEncoder().encode(body).length} bytes, ${pairing ? 'pairing' : 'device key'}`;

  try {
    const response = await fetch('/mock/sign-check', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        secret: b64uEncode(secret),
        deviceId,
        pairing,
        method,
        path,
        body,
        ts,
        nonce,
        key: b64uEncode(key),
        header,
      }),
    });
    const answer = await response.json();
    return { sent, problem: answer.ok === true ? '' : answer.message };
  } catch (err) {
    return { sent, problem: err.message };
  }
}

const list = document.getElementById('results');
let failed = false;
try {
  for (let i = 0; i < CASES; i++) {
    const { sent, problem } = await check(i);
    const item = document.createElement('li');
    item.textContent = problem ? `FAIL: ${sent}: ${problem}` : `PASS: ${sent}`;
    list.append(item);
    failed ||= problem !== '';
  }
} catch (err) {
  failed = true;
  const item = document.createElement('li');
  item.textContent = `FAIL: ${err.message}`;
  list.append(item);
}
document.title = failed ? 'FAIL' : 'PASS';
