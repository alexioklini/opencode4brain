//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

// A window without a menu cannot paste: the edit menu gives Cmd-V and its friends.
static void brainSetupMenu(void) {
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenuItem *appItem = [[NSMenuItem alloc] init];
	[bar addItem:appItem];
	NSMenu *appMenu = [[NSMenu alloc] init];
	[appMenu addItemWithTitle:@"Fenster schließen" action:@selector(performClose:) keyEquivalent:@"w"];
	[appMenu addItemWithTitle:@"Beenden" action:@selector(terminate:) keyEquivalent:@"q"];
	[appItem setSubmenu:appMenu];
	NSMenuItem *editItem = [[NSMenuItem alloc] init];
	[bar addItem:editItem];
	NSMenu *edit = [[NSMenu alloc] initWithTitle:@"Bearbeiten"];
	[edit addItemWithTitle:@"Widerrufen" action:@selector(undo:) keyEquivalent:@"z"];
	[edit addItemWithTitle:@"Wiederholen" action:@selector(redo:) keyEquivalent:@"Z"];
	[edit addItem:[NSMenuItem separatorItem]];
	[edit addItemWithTitle:@"Ausschneiden" action:@selector(cut:) keyEquivalent:@"x"];
	[edit addItemWithTitle:@"Kopieren" action:@selector(copy:) keyEquivalent:@"c"];
	[edit addItemWithTitle:@"Einsetzen" action:@selector(paste:) keyEquivalent:@"v"];
	[edit addItemWithTitle:@"Alles auswählen" action:@selector(selectAll:) keyEquivalent:@"a"];
	[editItem setSubmenu:edit];
	[NSApp setMainMenu:bar];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
	[NSApp activateIgnoringOtherApps:YES];
}

// The free part of the main screen (without menu bar and Dock), in points.
static void brainScreen(int *width, int *height) {
	NSRect r = [[NSScreen mainScreen] visibleFrame];
	*width = (int)r.size.width;
	*height = (int)r.size.height;
}

static void brainFocus(void *window) {
	[NSApp activateIgnoringOtherApps:YES];
	[(NSWindow *)window makeKeyAndOrderFront:nil];
	[(NSWindow *)window center];
}
// The folder or file dialog of the window itself: osascript from the service is a background
// process, its dialog stays behind the window. Returns a malloc'd path, NULL when cancelled.
static char *brainChoose(void *window, int folder) {
	__block char *result = NULL;
	void (^show)(void) = ^{
		NSOpenPanel *panel = [NSOpenPanel openPanel];
		panel.canChooseDirectories = folder ? YES : NO;
		panel.canChooseFiles = folder ? NO : YES;
		panel.allowsMultipleSelection = NO;
		panel.canCreateDirectories = folder ? YES : NO;
		panel.message = folder ? @"Ordner für Brain-Agent wählen" : @"Datei für Brain-Agent wählen";
		panel.directoryURL = [NSURL fileURLWithPath:(folder ? NSHomeDirectory()
			: [NSHomeDirectory() stringByAppendingPathComponent:@"Documents"])];
		[NSApp activateIgnoringOtherApps:YES];
		[(NSWindow *)window makeKeyAndOrderFront:nil];
		if ([panel runModal] == NSModalResponseOK && panel.URL.path) {
			result = strdup(panel.URL.path.fileSystemRepresentation);
		}
	};
	if ([NSThread isMainThread]) show(); else dispatch_sync(dispatch_get_main_queue(), show);
	return result;
}
*/
import "C"

import (
	"unsafe"

	webview "github.com/webview/webview_go"
)

const trayUsesTemplate = true

func allowForeground() {}

func runWindow(e *env, url string) int {
	w := webview.New(false)
	if w == nil {
		e.openURL(url)
		return exitOK
	}
	defer w.Destroy()
	w.SetTitle("Brain-Agent")
	var sw, sh C.int
	C.brainScreen(&sw, &sh)
	width, height := windowSize(int(sw), int(sh))
	w.SetSize(width, height, webview.HintNone)
	w.SetSize(760, 560, webview.HintMin)
	w.Bind("brainFocus", func() {
		w.Dispatch(func() { C.brainFocus(w.Window()) })
	})
	// brainChoose("folder"|"file") → the chosen path, "" when cancelled (the page uses it
	// before the service's dialog).
	w.Bind("brainChoose", func(kind string) string {
		folder := C.int(0)
		if kind == "folder" {
			folder = 1
		}
		p := C.brainChoose(w.Window(), folder)
		if p == nil {
			return ""
		}
		defer C.free(unsafe.Pointer(p))
		return C.GoString(p)
	})
	w.Dispatch(func() {
		C.brainSetupMenu()
		C.brainFocus(w.Window())
	})
	w.Navigate(url)
	w.Run()
	return exitOK
}
