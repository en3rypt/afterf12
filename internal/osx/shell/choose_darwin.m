#import <AppKit/AppKit.h>

#include "_cgo_export.h"
#include "choose_darwin.h"

// Used on the main thread only: the open window and its token.
static NSOpenPanel *panel;
static uint64_t panelToken;

void deckShellChoose(uint64_t token) {
	dispatch_async(dispatch_get_main_queue(), ^{
	  @autoreleasepool {
		  NSOpenPanel *open = [NSOpenPanel openPanel];
		  open.canChooseDirectories = YES;
		  open.canChooseFiles = NO;
		  open.allowsMultipleSelection = NO;
		  open.message = @"Choose a folder for the project";
		  panel = open;
		  panelToken = token;
		  // The program has no window of its own, so it is behind the others.
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		  [NSApp activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
		  [open beginWithCompletionHandler:^(NSModalResponse response) {
			  @autoreleasepool {
				  const char *path = response == NSModalResponseOK ? open.URL.path.UTF8String : NULL;
				  // Go copies the text before returning.
				  deckShellChose(token, (char *)path);
				  if (panelToken == token) {
					  panel = nil;
				  }
			  }
		  }];
	  }
	});
}

void deckShellChooseCancel(uint64_t token) {
	dispatch_async(dispatch_get_main_queue(), ^{
	  @autoreleasepool {
		  if (panelToken == token) {
			  [panel cancel:nil];
		  }
	  }
	});
}
