#define __STDC_WANT_LIB_EXT1__ 1 // for memset_s

#import <AppKit/AppKit.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include <stdlib.h>
#include <string.h>
#include <sys/sysctl.h>

#include "_cgo_export.h"
#include "apps_darwin.h"

// The static helpers run inside their caller's autorelease pool.

static void *copyData(NSData *data, int *len) {
	*len = 0;
	if (data.length == 0) {
		return NULL;
	}
	void *buf = malloc(data.length);
	if (buf == NULL) {
		return NULL;
	}
	memcpy(buf, data.bytes, data.length);
	*len = (int)data.length;
	return buf;
}

static void *copyJSON(id object, int *len) {
	return copyData([NSJSONSerialization dataWithJSONObject:object options:0 error:NULL], len);
}

// nil for NULL and for bytes that are not UTF-8.
static NSString *stringFrom(const char *s) {
	return s == NULL ? nil : [NSString stringWithUTF8String:s];
}

static id entry(id dictionary, NSString *key) {
	return [dictionary isKindOfClass:NSDictionary.class] ? [dictionary objectForKey:key] : nil;
}

// The app object, or nil without an identifier or a path.
static NSDictionary *record(NSString *identifier, NSString *path) {
	if (identifier.length == 0 || path.length == 0) {
		return nil;
	}
	NSString *name = [NSFileManager.defaultManager displayNameAtPath:path];
	if ([name hasSuffix:@".app"]) {
		name = [name substringToIndex:name.length - 4];
	}
	return @{@"id" : identifier, @"name" : name, @"path" : path};
}

static NSDictionary *runningRecord(NSRunningApplication *app) {
	return record(app.bundleIdentifier, app.bundleURL.path);
}

void *deckAppsBundle(const char *path, int skipBackground, int *len) {
	@autoreleasepool {
		*len = 0;
		NSString *p = stringFrom(path);
		if (p == nil) {
			return NULL;
		}
		NSBundle *bundle = [NSBundle bundleWithPath:p];
		if (bundle == nil) {
			return NULL;
		}
		if (skipBackground) {
			id only = [bundle objectForInfoDictionaryKey:@"LSBackgroundOnly"];
			if ([only respondsToSelector:@selector(boolValue)] && [only boolValue]) {
				return NULL;
			}
		}
		NSDictionary *app = record(bundle.bundleIdentifier, bundle.bundlePath);
		return app == nil ? NULL : copyJSON(app, len);
	}
}

void *deckAppsDock(int *len) {
	@autoreleasepool {
		NSUserDefaults *dock = [[NSUserDefaults alloc] initWithSuiteName:@"com.apple.dock"];
		NSMutableArray *paths = [NSMutableArray array];
		for (id tile in [dock arrayForKey:@"persistent-apps"]) {
			id url = entry(entry(entry(tile, @"tile-data"), @"file-data"), @"_CFURLString");
			if (![url isKindOfClass:NSString.class]) {
				continue;
			}
			NSString *path = [url hasPrefix:@"file:"] ? [NSURL URLWithString:url].path : url;
			if (path != nil) {
				[paths addObject:path];
			}
		}
		return copyJSON(paths, len);
	}
}

void *deckAppsRunning(int *len) {
	@autoreleasepool {
		NSMutableArray *apps = [NSMutableArray array];
		for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
			if (app.activationPolicy != NSApplicationActivationPolicyRegular) {
				continue;
			}
			NSDictionary *r = runningRecord(app);
			if (r != nil) {
				[apps addObject:r];
			}
		}
		return copyJSON(apps, len);
	}
}

void *deckAppsFront(int *len) {
	@autoreleasepool {
		*len = 0;
		NSDictionary *r = runningRecord(NSWorkspace.sharedWorkspace.frontmostApplication);
		return r == nil ? NULL : copyJSON(r, len);
	}
}

void *deckAppsIcon(const char *path, int px, int *len) {
	@autoreleasepool {
		*len = 0;
		NSString *p = stringFrom(path);
		if (p == nil) {
			return NULL;
		}
		NSImage *icon = [NSWorkspace.sharedWorkspace iconForFile:p];
		NSBitmapImageRep *rep =
		    [[NSBitmapImageRep alloc] initWithBitmapDataPlanes:NULL
		                                            pixelsWide:px
		                                            pixelsHigh:px
		                                         bitsPerSample:8
		                                       samplesPerPixel:4
		                                              hasAlpha:YES
		                                              isPlanar:NO
		                                        colorSpaceName:NSDeviceRGBColorSpace
		                                           bytesPerRow:0
		                                          bitsPerPixel:0];
		rep = [rep bitmapImageRepByRetaggingWithColorSpace:NSColorSpace.sRGBColorSpace];
		NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
		if (context == nil) {
			return NULL;
		}
		[NSGraphicsContext saveGraphicsState];
		NSGraphicsContext.currentContext = context;
		context.imageInterpolation = NSImageInterpolationHigh;
		// Copy, so that nothing already in the new bitmap shows through.
		[icon drawInRect:NSMakeRect(0, 0, px, px)
		        fromRect:NSZeroRect
		       operation:NSCompositingOperationCopy
		        fraction:1];
		[NSGraphicsContext restoreGraphicsState];
		return copyData([rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}], len);
	}
}

void *deckAppsHostName(int *len) {
	@autoreleasepool {
		*len = 0;
		NSString *name = CFBridgingRelease(SCDynamicStoreCopyLocalHostName(NULL));
		return name == nil ? NULL : copyData([name dataUsingEncoding:NSUTF8StringEncoding], len);
	}
}

// Finds name in the size bytes that KERN_PROCARGS2 gave and copies its value,
// as deckAppsProcessEnv does. The bytes are argc, the program path, padding
// zeros, argc arguments and then the environment, which ends at an empty string.
// Nothing past size is read.
static int envValue(const char *args, size_t size, const char *name, char *value, int max) {
	int argc = 0;
	if (size < sizeof argc) {
		return -1;
	}
	memcpy(&argc, args, sizeof argc);
	const char *end = args + size;
	const char *p = args + sizeof argc;

	const char *zero = memchr(p, '\0', end - p); // the program path
	if (zero == NULL) {
		return -1;
	}
	for (p = zero; p < end && *p == '\0'; p++) {
	}
	for (int i = 0; i < argc; i++) {
		zero = memchr(p, '\0', end - p);
		if (zero == NULL) {
			return -1;
		}
		p = zero + 1;
	}

	size_t n = strlen(name);
	for (; p < end && *p != '\0'; p = zero + 1) {
		zero = memchr(p, '\0', end - p);
		if (zero == NULL) {
			return -1;
		}
		size_t length = zero - p;
		if (length > n && memcmp(p, name, n) == 0 && p[n] == '=') {
			length -= n + 1;
			if (length > (size_t)max) {
				length = max;
			}
			memcpy(value, p + n + 1, length);
			return (int)length;
		}
	}
	return -1;
}

int deckAppsProcessEnv(int pid, const char *name, char *value, int max) {
	@autoreleasepool {
		int mib[3] = {CTL_KERN, KERN_ARGMAX, 0};
		int argmax = 0;
		size_t size = sizeof argmax;
		if (sysctl(mib, 2, &argmax, &size, NULL, 0) != 0 || argmax <= 0) {
			return -1;
		}
		char *args = malloc(argmax);
		if (args == NULL) {
			return -1;
		}
		mib[1] = KERN_PROCARGS2;
		mib[2] = pid;
		size = argmax;
		int found = -1;
		if (sysctl(mib, 3, args, &size, NULL, 0) == 0 && size <= (size_t)argmax) {
			found = envValue(args, size, name, value, max);
		}
		// It holds the whole environment of the process, which can hold secrets.
		memset_s(args, argmax, 0, argmax);
		free(args);
		return found;
	}
}

typedef void (^openCompletion)(NSRunningApplication *, NSError *);

static openCompletion completion(uintptr_t handle) {
	return ^(NSRunningApplication *app, NSError *error) {
	  @autoreleasepool {
		  // NULL when there was no error. Go copies the text before returning.
		  deckAppsOpenDone(handle, (char *)error.localizedDescription.UTF8String);
	  }
	};
}

static NSURL *appURL(const char *bundleID) {
	NSString *identifier = stringFrom(bundleID);
	if (identifier.length == 0) {
		return nil;
	}
	return [NSWorkspace.sharedWorkspace URLForApplicationWithBundleIdentifier:identifier];
}

static NSWorkspaceOpenConfiguration *activating(void) {
	NSWorkspaceOpenConfiguration *configuration = [NSWorkspaceOpenConfiguration configuration];
	configuration.activates = YES;
	return configuration;
}

// Opens item with the app of appID, or with the default app when it is empty.
static int openItem(NSURL *item, const char *appID, uintptr_t handle) {
	if (appID != NULL && appID[0] != '\0') {
		NSURL *app = appURL(appID);
		if (app == nil) {
			return deckOpenNoApp;
		}
		[NSWorkspace.sharedWorkspace openURLs:@[ item ]
		                 withApplicationAtURL:app
		                        configuration:activating()
		                    completionHandler:completion(handle)];
	} else {
		[NSWorkspace.sharedWorkspace openURL:item
		                       configuration:activating()
		                   completionHandler:completion(handle)];
	}
	return deckOpenStarted;
}

int deckAppsOpen(const char *bundleID, uintptr_t handle) {
	@autoreleasepool {
		NSURL *app = appURL(bundleID);
		if (app == nil) {
			return deckOpenNoApp;
		}
		[NSWorkspace.sharedWorkspace openApplicationAtURL:app
		                                    configuration:activating()
		                                completionHandler:completion(handle)];
		return deckOpenStarted;
	}
}

int deckAppsOpenPath(const char *path, const char *appID, uintptr_t handle) {
	@autoreleasepool {
		NSString *p = stringFrom(path);
		if (p == nil) {
			return deckOpenBadItem;
		}
		return openItem([NSURL fileURLWithPath:p], appID, handle);
	}
}

int deckAppsOpenURL(const char *url, uintptr_t handle) {
	@autoreleasepool {
		NSString *s = stringFrom(url);
		NSURL *u = s == nil ? nil : [NSURL URLWithString:s];
		if (u == nil) {
			return deckOpenBadItem;
		}
		return openItem(u, NULL, handle);
	}
}

// The notification centre keeps the observer for as long as the program runs.
static void observe(NSNotificationName name, int kind) {
	[NSWorkspace.sharedWorkspace.notificationCenter addObserverForName:name
	                                                            object:nil
	                                                             queue:nil
	                                                        usingBlock:^(NSNotification *note) {
		                                                  @autoreleasepool {
			                                                  deckAppsEvent(kind);
		                                                  }
	                                                        }];
}

void deckAppsObserve(void) {
	@autoreleasepool {
		observe(NSWorkspaceDidLaunchApplicationNotification, deckAppsChanged);
		observe(NSWorkspaceDidTerminateApplicationNotification, deckAppsChanged);
		observe(NSWorkspaceDidActivateApplicationNotification, deckFrontChanged);
		observe(NSWorkspaceDidWakeNotification, deckWoke);
	}
}

void deckAppsPumpRunLoop(double seconds) {
	@autoreleasepool {
		CFRunLoopRunInMode(kCFRunLoopDefaultMode, seconds, false);
	}
}
