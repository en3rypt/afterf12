#ifndef DECK_INPUT_DARWIN_H
#define DECK_INPUT_DARWIN_H

#include <stdint.h>

// The kinds of event, as Kind in Go.
enum { deckInputKey = 1, deckInputText, deckInputMedia };

// The key states of a layout table: no modifier, Shift, Command and both. A
// table has deckInputStates rows of deckInputCodes characters.
enum { deckInputStates = 4, deckInputCodes = 128 };

// No argument is kept after a call returns.

// Sends one event. The only function that sends, and only post in Go may call
// it. code is the key code, or the number of a media key; text and len are for
// deckInputText. Returns 0 when nothing was sent.
int deckInputSend(int kind, uint16_t code, int down, uint64_t flags, const uint16_t *text, int len);

// Asks macOS to ask the user for the permission to send.
void deckInputAsk(void);

// Whether this program may send. Asks nobody.
int deckInputAllowed(void);

// Whether Command, Shift, Option or Control is held.
int deckInputHeld(void);

// Whether this program is signed so that a new build keeps what macOS has
// permitted: its designated requirement is there and is no checksum. 0 on any
// failure. Asks nobody.
int deckInputStableSignature(void);

// The next two run on the main thread and wait for it.

// Whether a password field is active, in any app. 1 too when the main thread
// did not answer.
int deckInputPasswordField(void);

// Fills table with the character each key of the present keyboard layout gives,
// 0 for none. Returns 0 on failure, and then leaves table as it was.
int deckInputLayout(uint32_t *table);

// Only the tests use these two.
int deckInputOnMainThread(void);
// Runs the current thread's run loop for a while.
void deckInputPumpRunLoop(double seconds);

#endif
