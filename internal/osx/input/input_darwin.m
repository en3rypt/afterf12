#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>
#import <Security/Security.h>
#include <pthread.h>
#include <string.h>

#include "input_darwin.h"

// The most a press waits for the main thread, when no main loop runs or it is
// busy. A press has 8 seconds in all.
static const int64_t mainWait = 3 * NSEC_PER_SEC;

// Runs block on the main thread and waits for it. Returns 0 when the main thread
// did not run it in time; it may then still run later, so it must write only
// what it holds itself.
static int onMain(dispatch_block_t block) {
	// Waiting for the main queue from the main thread would never end.
	if (pthread_main_np()) {
		block();
		return 1;
	}
	dispatch_semaphore_t done = dispatch_semaphore_create(0);
	dispatch_async(dispatch_get_main_queue(), ^{
	  @autoreleasepool {
		  block();
	  }
	  dispatch_semaphore_signal(done);
	});
	return dispatch_semaphore_wait(done, dispatch_time(DISPATCH_TIME_NOW, mainWait)) == 0;
}

// A media key is a system-defined event of subtype 8.
static NSEvent *mediaEvent(int key, int down) {
	int state = down ? 0xA : 0xB;
	return [NSEvent otherEventWithType:NSEventTypeSystemDefined
	                          location:NSZeroPoint
	                     modifierFlags:(NSEventModifierFlags)(state << 8)
	                         timestamp:0
	                      windowNumber:0
	                           context:nil
	                           subtype:8
	                             data1:(key << 16) | (state << 8)
	                             data2:-1];
}

int deckInputSend(int kind, uint16_t code, int down, uint64_t flags, const uint16_t *text, int len) {
	@autoreleasepool {
		CGEventRef made = NULL; // ours to release
		NSEvent *media = nil;   // owns its CGEvent
		switch (kind) {
		case deckInputKey:
		case deckInputText:
			made = CGEventCreateKeyboardEvent(NULL, kind == deckInputKey ? code : 0, down != 0);
			if (made == NULL) {
				return 0;
			}
			CGEventSetFlags(made, (CGEventFlags)flags);
			if (kind == deckInputText) {
				CGEventKeyboardSetUnicodeString(made, len, text);
			}
			break;
		case deckInputMedia:
			media = mediaEvent(code, down);
			break;
		default:
			return 0;
		}
		CGEventRef event = made != NULL ? made : media.CGEvent;
		if (event == NULL) {
			return 0;
		}
		CGEventPost(kCGHIDEventTap, event);
		if (made != NULL) {
			CFRelease(made);
		}
		return 1;
	}
}

void deckInputAsk(void) {
	@autoreleasepool {
		CGRequestPostEventAccess();
	}
}

int deckInputAllowed(void) {
	return CGPreflightPostEventAccess();
}

int deckInputHeld(void) {
	CGEventFlags held = CGEventSourceFlagsState(kCGEventSourceStateCombinedSessionState);
	CGEventFlags modifiers =
	    kCGEventFlagMaskCommand | kCGEventFlagMaskShift | kCGEventFlagMaskAlternate | kCGEventFlagMaskControl;
	return (held & modifiers) != 0;
}

int deckInputPasswordField(void) {
	@autoreleasepool {
		__block int active = 1;
		int ran = onMain(^{
		  active = IsSecureEventInputEnabled() ? 1 : 0;
		});
		return ran ? active : 1;
	}
}

// Fills table from the present layout, on the main thread. Returns 0 when the
// layout cannot be read.
static int readLayout(uint32_t *table) {
	TISInputSourceRef source = TISCopyCurrentKeyboardLayoutInputSource();
	if (source == NULL) {
		return 0;
	}
	CFDataRef data = (CFDataRef)TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData);
	if (data == NULL) {
		CFRelease(source);
		return 0;
	}
	const UCKeyboardLayout *layout = (const UCKeyboardLayout *)CFDataGetBytePtr(data);
	UInt32 keyboard = LMGetKbdType();
	// In the order of the states: UCKeyTranslate takes the modifiers shifted by 8.
	const UInt32 modifiers[deckInputStates] = {0, shiftKey >> 8, cmdKey >> 8, (cmdKey | shiftKey) >> 8};
	for (int state = 0; state < deckInputStates; state++) {
		for (int code = 0; code < deckInputCodes; code++) {
			UInt32 dead = 0;
			UniCharCount length = 0;
			UniChar units[4];
			OSStatus status = UCKeyTranslate(layout, code, kUCKeyActionDisplay, modifiers[state], keyboard,
			                                 kUCKeyTranslateNoDeadKeysMask, &dead, 4, &length, units);
			// One character, and none outside the basic plane: no keyboard has one.
			table[state * deckInputCodes + code] = status == noErr && length == 1 ? units[0] : 0;
		}
	}
	CFRelease(source);
	return 1;
}

int deckInputLayout(uint32_t *table) {
	@autoreleasepool {
		NSMutableData *own = [NSMutableData dataWithLength:deckInputStates * deckInputCodes * sizeof(uint32_t)];
		__block int ok = 0;
		int ran = onMain(^{
		  ok = readLayout(own.mutableBytes);
		});
		if (!ran || !ok) {
			return 0;
		}
		memcpy(table, own.bytes, own.length);
		return 1;
	}
}

// These four calls only read the program's own signature. They open no keychain.
int deckInputStableSignature(void) {
	@autoreleasepool {
		SecCodeRef running = NULL;
		SecStaticCodeRef code = NULL;
		SecRequirementRef requirement = NULL;
		CFStringRef text = NULL;
		int stable = 0;
		if (SecCodeCopySelf(kSecCSDefaultFlags, &running) == errSecSuccess &&
		    SecCodeCopyStaticCode(running, kSecCSDefaultFlags, &code) == errSecSuccess &&
		    SecCodeCopyDesignatedRequirement(code, kSecCSDefaultFlags, &requirement) == errSecSuccess &&
		    SecRequirementCopyString(requirement, kSecCSDefaultFlags, &text) == errSecSuccess && text != NULL) {
			stable = [(__bridge NSString *)text rangeOfString:@"cdhash"].location == NSNotFound;
		}
		if (text != NULL) {
			CFRelease(text);
		}
		if (requirement != NULL) {
			CFRelease(requirement);
		}
		if (code != NULL) {
			CFRelease(code);
		}
		if (running != NULL) {
			CFRelease(running);
		}
		return stable;
	}
}

int deckInputOnMainThread(void) {
	return pthread_main_np() != 0;
}

void deckInputPumpRunLoop(double seconds) {
	@autoreleasepool {
		CFRunLoopRunInMode(kCFRunLoopDefaultMode, seconds, false);
	}
}
