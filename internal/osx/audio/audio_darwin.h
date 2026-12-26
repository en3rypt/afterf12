#ifndef DECK_AUDIO_DARWIN_H
#define DECK_AUDIO_DARWIN_H

#include <stdint.h>

// The device properties. input selects the input scope, else the output scope.
enum { deckAudioVolume, deckAudioMute };

// The default input or output device, or 0 when there is none.
uint32_t deckAudioDefaultDevice(int input);

int deckAudioHas(uint32_t device, int input, int property);
int deckAudioSettable(uint32_t device, int input, int property);

// Both return an OSStatus. The volume is 0 to 1; mute is 0 or 1.
int32_t deckAudioGet(uint32_t device, int input, int property, float *value);
int32_t deckAudioSet(uint32_t device, int input, int property, float value);

// Starts listening for changes, which are passed to deckAudioChanged.
void *deckAudioListen(void);
// The number of property listeners that are registered now.
int deckAudioListenerCount(void *listener);
// Removes the listeners, frees the object and returns how many could not be
// removed.
int deckAudioUnlisten(void *listener);

#endif
