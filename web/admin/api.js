// Calls to the admin API.

const LIMIT = 15000; // ms for one request, body included

export function createApi({ onSignedOut }) {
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
      data = await response.json();
    } catch {
      if (response?.status !== 401) {
        throw { code: 'failed', message: `Can't reach ${document.documentElement.dataset.name}`, path: '' };
      }
    }
    if (response.ok) return data;
    if (response.status === 401) onSignedOut();
    throw {
      code: data?.error ?? 'failed',
      message: data?.message ?? response.statusText,
      path: data?.path ?? '',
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
