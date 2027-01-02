// Calls to the admin API.

const LIMIT = 15000; // ms for one request, body included

// onAnswer is told whether the program answered at all, onSignedOut the name of
// the program's start as a 401 gives it, and onNewer why the settings can't be
// read by this version.
export function createApi({ onSignedOut, onNewer, onAnswer }) {
  // signal: ends a request that may take longer than the limit.
  async function call(method, path, body, signal) {
    const headers = {};
    const token = sessionStorage.getItem('deck.token');
    if (token) headers.Authorization = `Bearer ${token}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';

    let response;
    let data;
    try {
      response = await fetch(path, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
        cache: 'no-store',
        signal: signal ?? AbortSignal.timeout(LIMIT),
      });
      onAnswer(true);
      data = await response.json();
    } catch {
      // A request that its caller ended says nothing about the program.
      if (!response && !signal?.aborted) onAnswer(false);
      if (response?.status !== 401) {
        const message = `Can't reach ${document.documentElement.dataset.name}`;
        throw { code: 'failed', message, path: '', away: !response };
      }
    }
    if (response.ok) return data;
    if (response.status === 401) onSignedOut(data?.start);
    if (data?.error === 'newer') onNewer(data.message);
    throw {
      code: data?.error ?? 'failed',
      message: data?.message ?? response.statusText,
      path: data?.path ?? '',
      // Why there is no code for a phone.
      cause: data?.cause,
      // Which checks a refused template passed.
      checks: data?.checks,
    };
  }

  return {
    get: (path) => call('GET', path),
    post: (path, body, signal) => call('POST', path, body, signal),
    put: (path, body) => call('PUT', path, body),
    patch: (path, body) => call('PATCH', path, body),
    del: (path) => call('DELETE', path),
  };
}
