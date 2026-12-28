//go:build cgo

#import <AppKit/AppKit.h>
#import <WebKit/WebKit.h>
#include "native_darwin.h"

enum { DROPPED = 1, NOT_DROPPED = 0, NO_WINDOW = -1, NO_BUTTON = -2, NO_FILE = -3, BUSY = -4 };

@interface RCWindow : NSObject <NSApplicationDelegate, NSWindowDelegate, WKNavigationDelegate, NSDraggingSource>
@property NSWindow *window;
@property WKWebView *web;
@property NSURL *home;
@property NSEvent *last; // of the mouse, in this window
@property (copy) void (^ended)(int);
@end

static RCWindow *shown; // main thread only

@implementation RCWindow

- (void)stop {
	[NSApp stop:nil]; // seen after the next event
	[NSApp postEvent:[NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0 timestamp:0 windowNumber:0 context:nil subtype:0 data1:0 data2:0] atStart:NO];
}

- (void)windowWillClose:(NSNotification *)n {
	[self stop];
}

// Command-Q: the program must be able to finish what it is writing.
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)app {
	[self.window close];
	return NSTerminateCancel;
}

- (BOOL)applicationShouldHandleReopen:(NSApplication *)app hasVisibleWindows:(BOOL)visible {
	[self.window makeKeyAndOrderFront:nil];
	return NO;
}

- (BOOL)applicationSupportsSecureRestorableState:(NSApplication *)app { return YES; }

// Only the page of the program is shown here.
- (void)webView:(WKWebView *)web decidePolicyForNavigationAction:(WKNavigationAction *)action decisionHandler:(void (^)(WKNavigationActionPolicy))decide {
	NSURL *to = action.request.URL;
	BOOL own = [to.scheme isEqual:self.home.scheme] && [to.host isEqual:self.home.host] && [to.port isEqual:self.home.port];
	decide(own || [to.absoluteString isEqual:@"about:blank"] ? WKNavigationActionPolicyAllow : WKNavigationActionPolicyCancel);
}

- (void)webViewWebContentProcessDidTerminate:(WKWebView *)web { [web reload]; }

// The file is only ever copied, never moved, and not dropped on this window.
- (NSDragOperation)draggingSession:(NSDraggingSession *)s sourceOperationMaskForDraggingContext:(NSDraggingContext)c {
	return c == NSDraggingContextOutsideApplication ? NSDragOperationCopy : NSDragOperationNone;
}

- (BOOL)ignoreModifierKeysForDraggingSession:(NSDraggingSession *)s { return YES; }

- (void)draggingSession:(NSDraggingSession *)s endedAtPoint:(NSPoint)p operation:(NSDragOperation)op {
	// the page did not see the button go up
	NSEvent *up = [NSEvent mouseEventWithType:NSEventTypeLeftMouseUp location:NSMakePoint(-10, -10) modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:self.window.windowNumber context:nil eventNumber:0 clickCount:1 pressure:0];
	[self.web mouseUp:up];
	void (^ended)(int) = self.ended;
	self.ended = nil;
	if (ended) ended(op == NSDragOperationNone ? NOT_DROPPED : DROPPED);
}

- (void)drag:(NSString *)file ended:(void (^)(int))ended {
	if (self.ended) return ended(BUSY);
	if (!self.last || !([NSEvent pressedMouseButtons] & 1)) return ended(NO_BUTTON);
	if (![NSFileManager.defaultManager fileExistsAtPath:file]) return ended(NO_FILE);
	NSDraggingItem *item = [[NSDraggingItem alloc] initWithPasteboardWriter:[NSURL fileURLWithPath:file isDirectory:NO]];
	NSPoint at = [self.web convertPoint:self.last.locationInWindow fromView:nil];
	[item setDraggingFrame:NSMakeRect(at.x - 16, at.y - 16, 32, 32) contents:[NSWorkspace.sharedWorkspace iconForFile:file]];
	self.ended = ended;
	NSDraggingSession *s = [self.web beginDraggingSessionWithItems:@[ item ] event:self.last source:self];
	s.animatesToStartingPositionsOnCancelOrFail = YES;
}
@end

static NSMenu *submenu(NSMenu *bar, NSString *title) {
	NSMenuItem *item = [bar addItemWithTitle:title action:nil keyEquivalent:@""];
	return item.submenu = [[NSMenu alloc] initWithTitle:title];
}

static void addMenus(const char **words) {
	NSString *(^w)(int) = ^(int i) { return @(words[i]); };
	NSMenu *bar = [NSMenu new], *m = submenu(bar, @"RiddimCrate");
	[m addItemWithTitle:w(0) action:@selector(hide:) keyEquivalent:@"h"];
	[m addItem:NSMenuItem.separatorItem];
	[m addItemWithTitle:w(1) action:@selector(terminate:) keyEquivalent:@"q"];
	m = submenu(bar, w(2));
	[m addItemWithTitle:w(3) action:NSSelectorFromString(@"undo:") keyEquivalent:@"z"];
	[m addItemWithTitle:w(4) action:NSSelectorFromString(@"redo:") keyEquivalent:@"Z"];
	[m addItem:NSMenuItem.separatorItem];
	[m addItemWithTitle:w(5) action:@selector(cut:) keyEquivalent:@"x"];
	[m addItemWithTitle:w(6) action:@selector(copy:) keyEquivalent:@"c"];
	[m addItemWithTitle:w(7) action:@selector(paste:) keyEquivalent:@"v"];
	[m addItemWithTitle:w(8) action:@selector(selectAll:) keyEquivalent:@"a"];
	m = submenu(bar, w(9));
	[m addItemWithTitle:w(10) action:@selector(performMiniaturize:) keyEquivalent:@"m"];
	[m addItemWithTitle:w(11) action:@selector(performClose:) keyEquivalent:@"w"];
	NSApp.mainMenu = bar;
}

int rcShow(const char *url, const char **words) {
	@autoreleasepool {
		[NSApplication sharedApplication];
		if (!NSScreen.mainScreen) return 0;
		RCWindow *r = [RCWindow new];
		r.home = [NSURL URLWithString:@(url)];
		WKWebViewConfiguration *c = [WKWebViewConfiguration new];
		c.websiteDataStore = WKWebsiteDataStore.nonPersistentDataStore; // nothing is left on the disk
		c.mediaTypesRequiringUserActionForPlayback = WKAudiovisualMediaTypeNone;
		NSRect size = NSMakeRect(0, 0, 1180, 820);
		r.web = [[WKWebView alloc] initWithFrame:size configuration:c];
		r.window = [[NSWindow alloc] initWithContentRect:size styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable backing:NSBackingStoreBuffered defer:NO];
		if (!r.web || !r.window) return 0;
		r.window.releasedWhenClosed = NO;
		r.window.title = @"RiddimCrate";
		r.window.appearance = [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua]; // as the page
		r.window.backgroundColor = [NSColor colorWithWhite:0.08 alpha:1];
		r.window.minSize = NSMakeSize(360, 300);
		r.window.contentView = r.web;
		r.window.delegate = r;
		r.web.navigationDelegate = r;
		NSApp.delegate = r;
		addMenus(words);
		id watch = [NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskLeftMouseDown | NSEventMaskLeftMouseDragged handler:^NSEvent *(NSEvent *e) {
			if (e.window == shown.window) shown.last = e;
			return e;
		}];
		shown = r;
		[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
		[r.window center];
		[r.window makeKeyAndOrderFront:nil];
		[r.web loadRequest:[NSURLRequest requestWithURL:r.home]];
		[NSApp activateIgnoringOtherApps:YES];
		[NSApp run];
		[NSEvent removeMonitor:watch];
		if (r.ended) r.ended(NOT_DROPPED);
		r.ended = nil;
		shown = nil;
		[r.window orderOut:nil];
	}
	return 1;
}

void rcClose(void) {
	dispatch_async(dispatch_get_main_queue(), ^{ [shown.window close]; });
}

int rcDrag(const char *file) {
	@autoreleasepool {
		NSString *path = [NSFileManager.defaultManager stringWithFileSystemRepresentation:file length:strlen(file)];
		dispatch_semaphore_t done = dispatch_semaphore_create(0);
		__block int result = NO_WINDOW;
		dispatch_async(dispatch_get_main_queue(), ^{
			void (^ended)(int) = ^(int r) { result = r; dispatch_semaphore_signal(done); };
			if (shown) [shown drag:path ended:ended]; else ended(NO_WINDOW);
		});
		dispatch_semaphore_wait(done, DISPATCH_TIME_FOREVER);
		return result;
	}
}

char *rcLanguage(void) {
	@autoreleasepool { return strdup((NSLocale.preferredLanguages.firstObject ?: @"en").UTF8String); }
}
