#ifndef DECK_SHELL_DARWIN_H
#define DECK_SHELL_DARWIN_H

// No argument is kept after a call returns. Functions returning a pointer give a
// malloc buffer, which the caller frees, or NULL.

int deckShellOnMainThread(void);

// The next four are for the main thread only.

// Creates the application, as an accessory, its delegate and the menu bar item.
// productName is UTF-8 and names the item in its tooltip and to accessibility.
void deckShellSetup(const char *productName);
// Runs the application until deckShellStop.
void deckShellRunLoop(void);
// Runs what is still waiting for the main thread.
void deckShellDrain(void);
// Removes the menu bar item.
void deckShellTeardown(void);

// Makes deckShellRunLoop return. Any thread.
void deckShellStop(void);

// The menu as a UTF-8 JSON array of {"id","title","checked","disabled",
// "separator"}. A click calls deckShellClicked with the item's id. Any thread.
void deckShellSetMenu(const void *json, int len);
void deckShellSetAttention(int on);

// Makes a delegate, tells it that the user opened the app again, and returns
// what it answers. Nothing is shown. Only the tests use it.
int deckShellReopen(void);

// Replaces the clipboard with len bytes of UTF-8, on the main thread when
// loopRunning is set and here otherwise. Returns 0 on failure.
int deckShellSetClipboard(const char *text, int len, int loopRunning);

// Whether the private function that locks the screen is there. It does not call
// it.
int deckShellLockFound(void);
// Locks the screen. Returns 0 on success.
int deckShellLock(void);

// The QR code of len bytes of text as width * height grey bytes, row by row from
// the top.
void *deckShellQR(const char *text, int len, int *width, int *height);
// The text of the QR code in such an image, as UTF-8 of *len bytes. Only the
// tests use it.
void *deckShellDecodeQR(const void *grey, int width, int height, int *len);

// Begins or ends the activity that stops App Nap. Returns 0 when there was
// nothing to do. Calls must not overlap.
int deckShellKeepResponsive(int on);

#endif
