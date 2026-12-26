#ifndef DECK_APPS_DARWIN_H
#define DECK_APPS_DARWIN_H

#include <stdint.h>

// Kinds of workspace notification, passed to deckAppsEvent.
enum { deckAppsChanged, deckFrontChanged, deckWoke };

// What the open functions return. The completion block runs, and calls
// deckAppsOpenDone, only after deckOpenStarted.
enum { deckOpenStarted, deckOpenNoApp, deckOpenBadItem };

// Functions returning a pointer give a malloc buffer of *len bytes, which the
// caller frees, or NULL. The buffer holds UTF-8 JSON unless said otherwise.
// No argument is kept after the call returns.

// An app object {"id","name","path"} for the bundle at path, or NULL when it
// has no identifier, or is background only and skipBackground is set.
void *deckAppsBundle(const char *path, int skipBackground, int *len);
// The paths of the Dock's apps, in order.
void *deckAppsDock(int *len);
// The app objects of the running regular apps.
void *deckAppsRunning(int *len);
// The app object of the frontmost app, or NULL.
void *deckAppsFront(int *len);
// The PNG bytes of the icon of the file at path, px by px.
void *deckAppsIcon(const char *path, int px, int *len);
// The local host name, as plain UTF-8.
void *deckAppsHostName(int *len);

// Copies the value of the environment variable name of the process pid into
// value, which holds max bytes; a longer value is cut. Returns the number of
// bytes copied, without a terminator, or -1 if the value cannot be read.
int deckAppsProcessEnv(int pid, const char *name, char *value, int max);

int deckAppsOpen(const char *bundleID, uintptr_t handle);
// appID "" means the default app.
int deckAppsOpenPath(const char *path, const char *appID, uintptr_t handle);
int deckAppsOpenURL(const char *url, uintptr_t handle);

void deckAppsObserve(void);
// Runs the current thread's run loop for a while. Only the tests use it.
void deckAppsPumpRunLoop(double seconds);

#endif
