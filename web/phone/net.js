// The event stream and signed requests.

import { newId } from '/s/shared/dom.js';
import { utf8 } from '/s/shared/sha256.js';
import { authHeader } from '/s/shared/sign.js';

// offline: nothing was sent, or it was only a question. unsure: a press or the
// like left at the time at, and no answer came.
const offline = () => ({ code: 'offline', message: 'Not connected' });
const unsure = (at) => ({ code: 'unsure', message: 'Not sure whether it arrived', at });

// ms after a press in which what became of it can still be asked.
export const ASKABLE = 100000;

// onRefused is told why the computer refuses the stream, by its word, and '' once it no longer does.
export function createNet({
  device, onEvent, onLink, onAuthLost, onRefused,
}) {
  let link = 'off';
  let offset = null; // server time minus ours
  let stream = null; // AbortController of the open connection
  let again = null; // reconnect timer
  let fails = 0;
  let loss = []; // timers from a loss to "trying" and "lost"
  let stopped = true;
  let started = 0; // when the program started; it forgets its answers with that
  let refused = ''; // the cause of the last refusal of the stream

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

  const tellRefused = (cause) => {
    if (cause === refused) return;
    refused = cause;
    onRefused(cause);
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
      started = value.start;
      fails = 0;
      settled();
      tellRefused('');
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
    let cause = ''; // why the computer refused, if it did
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
        cause = error.cause ?? '';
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
    // A refusal is no loss that may pass in a second: it is said at once. The tries go on.
    if (cause) {
      settled();
      loss = [0]; // lost already
    }
    tellRefused(cause);
    if (cause) setLink('lost');
    else losing();
    again = setTimeout(connect, Math.min(500 * 2 ** fails++, 8000));
  }

  // A POST is sent once: it may have done its work though no answer came. A
  // question is asked once more.
  async function request(method, path, body) {
    const signal = AbortSignal.timeout(10000);
    let retried = false;
    let resigned = false;
    for (;;) {
      let res;
      let data;
      const sent = now(); // when this fetch was begun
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
        if (method === 'POST') throw unsure(sent);
        if (retried || signal.aborted) throw offline();
        retried = true;
        await new Promise((done) => setTimeout(done, 500));
        continue;
      }
      if (res.ok) return data;
      if (data.error === 'clock' && !resigned) {
        resigned = true;
        offset = data.now - Date.now();
        continue; // that one was refused and did nothing
      }
      if (data.error === 'auth') authLost();
      throw { code: data.error, message: data.message };
    }
  }

  // Every failure names the ID of its request, so that it can be asked about.
  const act = async (path, body) => {
    const rid = newId('r');
    try {
      if (link !== 'on') throw offline();
      return await request('POST', path, JSON.stringify({ rid, ...body }));
    } catch (error) {
      error.rid = rid;
      throw error;
    }
  };

  // What became of the request rid, which left at the time at and was never
  // answered: 'unsent' if it did nothing and now never will, {ok, answer} with
  // the answer of then, 'never' if that can't be learned any more, or 'unknown'
  // if the question didn't get through. The program keeps an answer for 2
  // minutes and no longer than it runs.
  async function settle({ rid, at }) {
    if (started > at || now() - at > ASKABLE) return 'never';
    try {
      const { known, ok = false, answer, lost } = await act('/api/outcome', { of: rid });
      if (known) return { ok, answer };
      return lost ? 'never' : 'unsent';
    } catch {
      return 'unknown';
    }
  }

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
    act, settle, get: (path) => request('GET', path, ''), start, stop, retry, now, stream: () => stream,
  };
}
