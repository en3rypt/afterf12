// Shows what the computer sends while the deck isn't open. It keeps nothing and
// leaves all requests of the page alone.
const TEXTS = {
  need: ['An agent needs you', 'agents need you'],
  failed: ['An agent stopped with an error', 'agents stopped with an error'],
  done: ['An agent has finished', 'agents have finished'],
  test: ['This is a test', ''],
};

self.addEventListener('push', (event) => {
  let data = {};
  try { data = event.data.json(); } catch { /* shown as the most general text */ }
  const [one, many] = TEXTS[data.kind] ?? TEXTS.need;
  const text = data.n > 1 && many ? `${Math.min(data.n, 99)} ${many}` : one;
  // Something must always be shown, or the browser takes the permission away.
  event.waitUntil(self.registration.showNotification(text, { tag: 'deck', renotify: true }));
});

self.addEventListener('notificationclick', (event) => {
  event.notification.close();
  event.waitUntil(self.clients.matchAll({ type: 'window' })
    .then(([open]) => (open ? open.focus() : self.clients.openWindow('/'))));
});
