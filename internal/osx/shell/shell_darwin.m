#import <AppKit/AppKit.h>
#import <CoreImage/CoreImage.h>
#include <dlfcn.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>

#include "_cgo_export.h"
#include "shell_darwin.h"

// The static helpers run inside their caller's autorelease pool.

@interface DeckShellTarget : NSObject
- (void)clicked:(NSMenuItem *)sender;
@end

@implementation DeckShellTarget
- (void)clicked:(NSMenuItem *)sender {
	@autoreleasepool {
		NSString *itemID = sender.representedObject;
		// Go copies the text before returning.
		deckShellClicked((char *)itemID.UTF8String);
	}
}
@end

@interface DeckShellDelegate : NSObject <NSApplicationDelegate>
@end

@implementation DeckShellDelegate
// The user opened the app again. Without room, the menu bar item is hidden, and
// this is then the only way in.
- (BOOL)applicationShouldHandleReopen:(NSApplication *)sender hasVisibleWindows:(BOOL)visible {
	deckShellClicked("reopen");
	return NO;
}
@end

// Used on the main thread only. A menu item does not keep its target, so this
// does.
static NSStatusItem *statusItem;
static DeckShellTarget *target;
static DeckShellDelegate *delegate; // the application does not keep it

int deckShellOnMainThread(void) {
	return pthread_main_np() != 0;
}

// Four squares of 6 pt with a 2 pt gap, centred in 18 pt: outlines of 1.5 pt, or
// filled.
static NSImage *icon(BOOL filled) {
	NSImage *image = [NSImage imageWithSize:NSMakeSize(18, 18)
	                                flipped:NO
	                         drawingHandler:^BOOL(NSRect bounds) {
		                       [NSColor.blackColor set];
		                       for (int i = 0; i < 4; i++) {
			                       NSRect square = NSMakeRect(2 + (i % 2) * 8, 2 + (i / 2) * 8, 6, 6);
			                       if (filled) {
				                       NSRectFill(square);
				                       continue;
			                       }
			                       // Inset by half the line, to stay within the square.
			                       NSBezierPath *path = [NSBezierPath bezierPathWithRect:NSInsetRect(square, 0.75, 0.75)];
			                       path.lineWidth = 1.5;
			                       [path stroke];
		                       }
		                       return YES;
	                         }];
	image.template = YES;
	return image;
}

void deckShellSetup(const char *productName) {
	@autoreleasepool {
		NSString *name = [NSString stringWithUTF8String:productName];
		[NSApplication sharedApplication];
		[NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
		delegate = [[DeckShellDelegate alloc] init];
		NSApp.delegate = delegate;
		target = [[DeckShellTarget alloc] init];
		statusItem = [NSStatusBar.systemStatusBar statusItemWithLength:NSSquareStatusItemLength];
		statusItem.autosaveName = @"main"; // keeps the place the user drags it to
		statusItem.button.image = icon(NO);
		statusItem.button.toolTip = name;
		statusItem.button.accessibilityLabel = name;
	}
}

int deckShellReopen(void) {
	@autoreleasepool {
		DeckShellDelegate *fresh = [[DeckShellDelegate alloc] init];
		return [fresh applicationShouldHandleReopen:NSApp hasVisibleWindows:NO];
	}
}

void deckShellRunLoop(void) {
	@autoreleasepool {
		[NSApp run];
	}
}

void deckShellDrain(void) {
	@autoreleasepool {
		CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.001, false);
	}
}

void deckShellTeardown(void) {
	@autoreleasepool {
		if (statusItem != nil) {
			[NSStatusBar.systemStatusBar removeStatusItem:statusItem];
			statusItem = nil;
		}
	}
}

void deckShellStop(void) {
	dispatch_async(dispatch_get_main_queue(), ^{
	  @autoreleasepool {
		  // An open menu has a loop of its own.
		  [statusItem.menu cancelTracking];
		  [NSApp stop:nil];
		  // stop: takes effect after an event, so post one.
		  [NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined
		                                      location:NSZeroPoint
		                                 modifierFlags:0
		                                     timestamp:0
		                                  windowNumber:0
		                                       context:nil
		                                       subtype:0
		                                         data1:0
		                                         data2:0]
		           atStart:YES];
	  }
	});
}

static NSString *textOf(id value) {
	return [value isKindOfClass:NSString.class] ? value : @"";
}

static NSMenu *menuOf(NSArray *items) {
	NSMenu *menu = [[NSMenu alloc] init];
	menu.autoenablesItems = NO;
	for (NSDictionary *item in items) {
		if ([item[@"separator"] boolValue]) {
			[menu addItem:NSMenuItem.separatorItem];
			continue;
		}
		NSMenuItem *entry = [[NSMenuItem alloc] initWithTitle:textOf(item[@"title"])
		                                               action:NULL
		                                        keyEquivalent:@""];
		entry.state = [item[@"checked"] boolValue] ? NSControlStateValueOn : NSControlStateValueOff;
		if ([item[@"disabled"] boolValue]) {
			entry.enabled = NO;
		} else {
			entry.representedObject = textOf(item[@"id"]);
			entry.target = target;
			entry.action = @selector(clicked:);
		}
		[menu addItem:entry];
	}
	return menu;
}

void deckShellSetMenu(const void *json, int len) {
	@autoreleasepool {
		// Parsed here, so that the block holds nothing of the caller's.
		id items = [NSJSONSerialization JSONObjectWithData:[NSData dataWithBytes:json length:len]
		                                           options:0
		                                             error:NULL];
		if (![items isKindOfClass:NSArray.class]) {
			return;
		}
		dispatch_async(dispatch_get_main_queue(), ^{
		  @autoreleasepool {
			  statusItem.menu = menuOf(items);
		  }
		});
	}
}

void deckShellSetAttention(int on) {
	dispatch_async(dispatch_get_main_queue(), ^{
	  @autoreleasepool {
		  statusItem.button.image = icon(on != 0);
	  }
	});
}

static BOOL writeClipboard(NSString *text) {
	NSPasteboard *pasteboard = NSPasteboard.generalPasteboard;
	[pasteboard clearContents];
	return [pasteboard setString:text forType:NSPasteboardTypeString];
}

int deckShellSetClipboard(const char *text, int len, int loopRunning) {
	@autoreleasepool {
		NSString *s = [[NSString alloc] initWithBytes:text length:len encoding:NSUTF8StringEncoding];
		if (s == nil) {
			return 0;
		}
		// Waiting for the main queue from the main thread would never end.
		if (!loopRunning || pthread_main_np()) {
			return writeClipboard(s);
		}
		__block BOOL ok = NO;
		dispatch_sync(dispatch_get_main_queue(), ^{
		  @autoreleasepool {
			  ok = writeClipboard(s);
		  }
		});
		return ok;
	}
}

typedef int (*lockFunction)(void);

static lockFunction findLock(void) {
	void *login = dlopen("/System/Library/PrivateFrameworks/login.framework/Versions/Current/login", RTLD_LAZY);
	if (login == NULL) {
		return NULL;
	}
	return (lockFunction)dlsym(login, "SACLockScreenImmediate");
}

int deckShellLockFound(void) {
	return findLock() != NULL;
}

int deckShellLock(void) {
	@autoreleasepool {
		lockFunction lock = findLock();
		return lock == NULL ? -1 : lock();
	}
}

static CIContext *softwareContext(void) {
	return [CIContext contextWithOptions:@{kCIContextUseSoftwareRenderer : @YES}];
}

void *deckShellQR(const char *text, int len, int *width, int *height) {
	@autoreleasepool {
		*width = 0;
		*height = 0;
		CIFilter *filter = [CIFilter filterWithName:@"CIQRCodeGenerator"];
		[filter setValue:[NSData dataWithBytes:text length:len] forKey:@"inputMessage"];
		[filter setValue:@"M" forKey:@"inputCorrectionLevel"];
		// nil when the text is too long for a QR code.
		CIImage *image = filter.outputImage;
		if (image == nil) {
			return NULL;
		}
		CGRect extent = image.extent;
		int w = (int)extent.size.width;
		int h = (int)extent.size.height;
		if (w <= 0 || h <= 0) {
			return NULL;
		}
		void *grey = calloc((size_t)w, (size_t)h);
		if (grey == NULL) {
			return NULL;
		}
		CGColorSpaceRef space = CGColorSpaceCreateDeviceGray();
		[softwareContext() render:image
		                 toBitmap:grey
		                 rowBytes:w
		                   bounds:extent
		                   format:kCIFormatL8
		               colorSpace:space];
		CGColorSpaceRelease(space);
		*width = w;
		*height = h;
		return grey;
	}
}

void *deckShellDecodeQR(const void *grey, int width, int height, int *len) {
	@autoreleasepool {
		*len = 0;
		CGColorSpaceRef space = CGColorSpaceCreateDeviceGray();
		CIImage *image = [CIImage imageWithBitmapData:[NSData dataWithBytes:grey length:(size_t)width * height]
		                                  bytesPerRow:width
		                                         size:CGSizeMake(width, height)
		                                       format:kCIFormatL8
		                                   colorSpace:space];
		CGColorSpaceRelease(space);
		CIDetector *detector = [CIDetector detectorOfType:CIDetectorTypeQRCode
		                                          context:softwareContext()
		                                          options:@{CIDetectorAccuracy : CIDetectorAccuracyHigh}];
		for (CIFeature *feature in [detector featuresInImage:image]) {
			NSData *message = [((CIQRCodeFeature *)feature).messageString dataUsingEncoding:NSUTF8StringEncoding];
			if (message.length == 0) {
				continue;
			}
			void *buf = malloc(message.length);
			if (buf == NULL) {
				return NULL;
			}
			memcpy(buf, message.bytes, message.length);
			*len = (int)message.length;
			return buf;
		}
		return NULL;
	}
}

static id activity;

int deckShellKeepResponsive(int on) {
	@autoreleasepool {
		if ((on != 0) == (activity != nil)) {
			return 0;
		}
		if (on) {
			activity = [NSProcessInfo.processInfo
			    beginActivityWithOptions:NSActivityUserInitiatedAllowingIdleSystemSleep
			                      reason:@"A phone is connected or an approval is waiting"];
		} else {
			[NSProcessInfo.processInfo endActivity:activity];
			activity = nil;
		}
		return 1;
	}
}
