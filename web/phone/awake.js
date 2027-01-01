// Keeps the screen on.

export function createAwake(video) {
  let lock = null; // of navigator.wakeLock, which a hidden page loses
  let wanted = false;
  let ok = true;
  const request = navigator.wakeLock
    ? async () => {
      if (lock && !lock.released) return;
      lock = await navigator.wakeLock.request('screen');
      if (!wanted) lock.release(); // stopped while it was on its way
    }
    : () => {
      video.muted = true;
      video.src = '/s/extra/awake.mp4';
      return video.play();
    };
  const run = () => request().then(() => { ok = true; return true; }, () => { ok = false; return false; });
  document.addEventListener('visibilitychange', () => {
    if (wanted && !document.hidden) run();
  });
  return {
    // false: the browser refused.
    get ok() { return ok; },
    // Call from a tap. Resolves to false when refused.
    start() {
      wanted = true;
      return run();
    },
    // Lets the screen sleep again.
    stop() {
      wanted = false;
      lock?.release().catch(() => {});
      lock = null;
      video.pause();
    },
  };
}
