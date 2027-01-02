#ifndef DECK_CHOOSE_DARWIN_H
#define DECK_CHOOSE_DARWIN_H

#include <stdint.h>

// Both may be called from any thread. They only queue work for the main thread,
// so neither waits for it, and what is queued runs in the order of the calls.

// Shows the system's window for choosing one folder. Its end calls deckShellChose
// with token and the folder's path, or NULL if the user gave up.
void deckShellChoose(uint64_t token);

// Closes the window of token, if it is still open.
void deckShellChooseCancel(uint64_t token);

#endif
