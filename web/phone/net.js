// The event stream and signed requests.

import { newId } from '/s/shared/dom.js';
import { utf8 } from '/s/shared/sha256.js';
import { authHeader } from '/s/shared/sign.js';

const offline = () => ({ code: 'offline', message: 'Not connected' });

export function createNet({ device, onEvent, onLink, onAuthLost }) {
  let link = 'off';
  let offset = null; // server time minus ours
  let stream = null; // AbortController of the open connection
  let again = null; // reconnect timer
  let fails = 0;
  let loss = []; // timers from a loss to "trying" and "lost"
  let stopped = true;

  const now = () => Date.now() + (offset ?? 0);

  const setLink = (next) => {
    if (next === link) return;
    link = next;
    onLink(next);
  };

  const losing = () => {
    if (loss.length) return;
    loss = [
      setTimeout(() => setLink('trying'), 1000),
      setTimeout(() => setLink('lost'), 10000),
    ];
  };

  const settled = () => {
    loss.forEach(clearTimeout);
    loss = [];
  };

  const drop = () => {
    clearTimeout(again);
    stream?.abort();
    stream = null;
  };

  const headers = (method, path, body) => ({
    'X-Deck-Auth': authHeader(device, method, path, body, now()),
  });

  const authLost = () => {
    stop();
    onAuthLost();
  };

  function emit(frame) {
    let name = '';
    let data = '';
    for (const line of frame.split('\n')) {
      if (line.startsWith('event:')) name = line.slice(6).trim();
      else if (line.startsWith('data:')) data += line.slice(5);
    }
    if (!name || !data) return;
    const value = JSON.parse(data);
    if (name === 'hello') {
      offset = value.now - Date.now();
      fails = 0;
      settled();
      setLink('on');
    }
    onEvent(name, value);
  }

  async function connect(retried) {
    drop();
    losing();
    const control = new AbortController();
    stream = control;
    const { signal } = control;
    let watchdog;
    const fed = () => {
      clearTimeout(watchdog);
      watchdog = setTimeout(() => control.abort(), 35000);
    };
    fed();
    try {
      if (offset === null) {
        const res = await fetch('/ping', { cache: 'no-store', signal });
        if (res.ok) offset = (await res.json()).now - Date.now();
      }
      const res = await fetch('/api/events', {
        headers: headers('GET', '/api/events', ''), cache: 'no-store', signal,
      });
      if (!res.ok) {
        const error = await res.json();
        if (error.error === 'clock' && !retried) {
          offset = error.now - Date.now();
          return connect(true);
        }
        if (error.error === 'auth') return authLost();
        throw error;
      }
      const reader = res.body.getReader();
      const decoder = new TextDecoder();
      let buffer = '';
      for (;;) {
        const { done, value } = await reader.read();
        if (done || stream !== control) break;
        fed();
        const frames = (buffer + decoder.decode(value, { stream: true })).split('\n\n');
        buffer = frames.pop();
        frames.forEach(emit);
      }
    } catch { /* every failure is a loss */ } finally {
      clearTimeout(watchdog);
    }
    // A connection that was replaced or stopped schedules nothing.
    if (stream !== control) return;
    control.abort();
    losing();
    again = setTimeout(connect, Math.min(500 * 2 ** fails++, 8000));
  }

  async function request(method, path, body) {
    const signal = AbortSignal.timeout(10000);
    let retried = false;
    let resigned = false;
    for (;;) {
      let res;
      let data;
      try {
        res = await fetch(path, {
          method,
          headers: headers(method, path, body),
          body: body ? utf8(body) : undefined,
          cache: 'no-store',
          signal,
        });
        data = await res.json();
      } catch {
        if (retried || signal.aborted) throw offline();
        retried = true;
        await new Promise((done) => setTimeout(done, 500));
        continue;
      }
      if (res.ok) return data;
      if (data.error === 'clock' && !resigned) {
        resigned = true;
        offset = data.now - Date.now();
        continue;
      }
      if (data.error === 'auth') authLost();
      throw { code: data.error, message: data.message };
    }
  }

  const act = (path, body) => (link === 'on'
    ? request('POST', path, JSON.stringify({ rid: newId('r'), ...body }))
    : Promise.reject(offline()));

  const retry = () => {
    if (!stopped && !document.hidden) connect();
  };

  const visibility = () => {
    if (!document.hidden) return retry();
    drop();
    settled();
    setLink('off');
  };

  function start() {
    stopped = false;
    document.addEventListener('visibilitychange', visibility);
    addEventListener('pageshow', retry);
    addEventListener('online', retry);
    retry();
  }

  function stop() {
    stopped = true;
    drop();
    settled();
    document.removeEventListener('visibilitychange', visibility);
    removeEventListener('pageshow', retry);
    removeEventListener('online', retry);
  }

  return {
    act, get: (path) => request('GET', path, ''), start, stop, retry, now, stream: () => stream,
  };
}
