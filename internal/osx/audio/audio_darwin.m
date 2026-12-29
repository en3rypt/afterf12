#import <AudioToolbox/AudioToolbox.h>
#import <CoreAudio/CoreAudio.h>
#import <Foundation/Foundation.h>

#include "_cgo_export.h"
#include "audio_darwin.h"

// Only device properties are read and set here. No audio stream is opened.

static AudioObjectPropertyAddress address(AudioObjectPropertySelector selector, AudioObjectPropertyScope scope) {
	return (AudioObjectPropertyAddress){selector, scope, kAudioObjectPropertyElementMain};
}

static AudioObjectPropertyAddress deviceAddress(int input, int property) {
	return address(property == deckAudioVolume ? kAudioHardwareServiceDeviceProperty_VirtualMainVolume
	                                           : kAudioDevicePropertyMute,
	               input ? kAudioDevicePropertyScopeInput : kAudioDevicePropertyScopeOutput);
}

static AudioObjectPropertyAddress defaultAddress(int input) {
	return address(input ? kAudioHardwarePropertyDefaultInputDevice : kAudioHardwarePropertyDefaultOutputDevice,
	               kAudioObjectPropertyScopeGlobal);
}

uint32_t deckAudioDefaultDevice(int input) {
	AudioObjectPropertyAddress a = defaultAddress(input);
	AudioObjectID device = kAudioObjectUnknown;
	UInt32 size = sizeof device;
	if (AudioObjectGetPropertyData(kAudioObjectSystemObject, &a, 0, NULL, &size, &device) != noErr) {
		return kAudioObjectUnknown;
	}
	return device;
}

int deckAudioHas(uint32_t device, int input, int property) {
	AudioObjectPropertyAddress a = deviceAddress(input, property);
	return AudioObjectHasProperty(device, &a);
}

int deckAudioSettable(uint32_t device, int input, int property) {
	AudioObjectPropertyAddress a = deviceAddress(input, property);
	Boolean settable = false;
	return AudioObjectIsPropertySettable(device, &a, &settable) == noErr && settable;
}

// The volume is a Float32 and mute is a UInt32.
int32_t deckAudioGet(uint32_t device, int input, int property, float *value) {
	AudioObjectPropertyAddress a = deviceAddress(input, property);
	if (property == deckAudioVolume) {
		Float32 volume = 0;
		UInt32 size = sizeof volume;
		OSStatus status = AudioObjectGetPropertyData(device, &a, 0, NULL, &size, &volume);
		*value = volume;
		return status;
	}
	UInt32 mute = 0;
	UInt32 size = sizeof mute;
	OSStatus status = AudioObjectGetPropertyData(device, &a, 0, NULL, &size, &mute);
	*value = mute;
	return status;
}

int32_t deckAudioSet(uint32_t device, int input, int property, float value) {
	AudioObjectPropertyAddress a = deviceAddress(input, property);
	if (property == deckAudioVolume) {
		Float32 volume = value;
		return AudioObjectSetPropertyData(device, &a, 0, NULL, sizeof volume, &volume);
	}
	UInt32 mute = value != 0;
	return AudioObjectSetPropertyData(device, &a, 0, NULL, sizeof mute, &mute);
}

// All listener blocks, and all changes to a listener, run on this queue.
static dispatch_queue_t listenerQueue(void) {
	static dispatch_queue_t queue;
	static dispatch_once_t once;
	dispatch_once(&once, ^{
		queue = dispatch_queue_create("com.en3rypt.afterf12.audio", DISPATCH_QUEUE_SERIAL);
	});
	return queue;
}

// Two slots for the default devices on the system object, then volume and mute
// of the output device, then of the input device.
enum { systemSlots = 2, slotCount = 6 };

typedef struct {
	BOOL used;
	AudioObjectID object;
	AudioObjectPropertyAddress address;
} Slot;

@interface DeckAudioListener : NSObject
- (void)start;
- (int)stop;
- (int)count;
@end

@implementation DeckAudioListener {
	Slot _slots[slotCount];
	// Removing needs the very block that was added.
	AudioObjectPropertyListenerBlock _systemBlock;
	AudioObjectPropertyListenerBlock _deviceBlock;
	BOOL _stopped;
}

- (void)add:(int)slot object:(AudioObjectID)object address:(AudioObjectPropertyAddress)a {
	AudioObjectPropertyListenerBlock block = slot < systemSlots ? _systemBlock : _deviceBlock;
	if (AudioObjectAddPropertyListenerBlock(object, &a, listenerQueue(), block) == noErr) {
		_slots[slot] = (Slot){YES, object, a};
	}
}

// Reports whether the slot is free now without an error.
- (BOOL)remove:(int)slot {
	Slot *s = &_slots[slot];
	if (!s->used) {
		return YES;
	}
	s->used = NO;
	AudioObjectPropertyListenerBlock block = slot < systemSlots ? _systemBlock : _deviceBlock;
	return AudioObjectRemovePropertyListenerBlock(s->object, &s->address, listenerQueue(), block) == noErr;
}

// Moves the device listeners to the current default devices. Removing fails for
// a device that is gone, which does no harm.
- (void)bindDevices {
	for (int input = 0; input < 2; input++) {
		int first = systemSlots + 2 * input;
		[self remove:first + deckAudioVolume];
		[self remove:first + deckAudioMute];
		AudioObjectID device = deckAudioDefaultDevice(input);
		if (device == kAudioObjectUnknown) {
			continue;
		}
		[self add:first + deckAudioVolume object:device address:deviceAddress(input, deckAudioVolume)];
		[self add:first + deckAudioMute object:device address:deviceAddress(input, deckAudioMute)];
	}
}

- (void)start {
	__weak DeckAudioListener *weakSelf = self;
	_systemBlock = ^(UInt32 n, const AudioObjectPropertyAddress *addresses) {
		DeckAudioListener *listener = weakSelf;
		if (listener == nil || listener->_stopped) {
			return;
		}
		[listener bindDevices];
		deckAudioChanged();
	};
	_deviceBlock = ^(UInt32 n, const AudioObjectPropertyAddress *addresses) {
		DeckAudioListener *listener = weakSelf;
		if (listener == nil || listener->_stopped) {
			return;
		}
		deckAudioChanged();
	};
	for (int input = 0; input < systemSlots; input++) {
		[self add:input object:kAudioObjectSystemObject address:defaultAddress(input)];
	}
	[self bindDevices];
}

- (int)stop {
	_stopped = YES;
	int failed = 0;
	for (int slot = 0; slot < slotCount; slot++) {
		if (![self remove:slot]) {
			failed++;
		}
	}
	return failed;
}

- (int)count {
	int n = 0;
	for (int slot = 0; slot < slotCount; slot++) {
		n += _slots[slot].used;
	}
	return n;
}

@end

void *deckAudioListen(void) {
	@autoreleasepool {
		DeckAudioListener *listener = [[DeckAudioListener alloc] init];
		dispatch_sync(listenerQueue(), ^{
			[listener start];
		});
		return (__bridge_retained void *)listener;
	}
}

int deckAudioListenerCount(void *pointer) {
	@autoreleasepool {
		DeckAudioListener *listener = (__bridge DeckAudioListener *)pointer;
		__block int n = 0;
		dispatch_sync(listenerQueue(), ^{
			n = [listener count];
		});
		return n;
	}
}

int deckAudioUnlisten(void *pointer) {
	@autoreleasepool {
		DeckAudioListener *listener = (__bridge_transfer DeckAudioListener *)pointer;
		__block int failed = 0;
		dispatch_sync(listenerQueue(), ^{
			failed = [listener stop];
		});
		return failed;
	}
}
