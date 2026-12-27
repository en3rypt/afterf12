// Keeps the screen on. Call from a tap. Resolves to false when refused.

export async function startAwake(video) {
  let request;
  if (navigator.wakeLock) {
    request = () => navigator.wakeLock.request('screen');
  } else {
    video.muted = true;
    video.src = '/s/extra/awake.mp4';
    request = () => video.play();
  }
  const run = () => request().then(() => true, () => false);
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) run();
  });
  return run();
}
