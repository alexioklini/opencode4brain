//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>

extern void brainReopen(void);

static BOOL brainShouldReopen(id self, SEL _cmd, NSApplication *app, BOOL visible) {
	brainReopen();
	return NO;
}

// The icon's process is the app LaunchServices knows: opening »Brain Setup« again (Finder, Dock,
// `open`) only reactivates it. With the window closed (cmd-Q in the window) nothing came back
// (mac-test, Beta 192). The tray's delegate learns to answer »reopen« with the window.
static void brainHandleReopen(void) {
	Class c = NSClassFromString(@"SystrayAppDelegate");
	if (c == nil) return;
	class_addMethod(c, @selector(applicationShouldHandleReopen:hasVisibleWindows:), (IMP)brainShouldReopen, "c@:@c");
}
*/
import "C"

var reopenWindow func()

//export brainReopen
func brainReopen() {
	if f := reopenWindow; f != nil {
		go f()
	}
}

// handleReopen: opening the app again shows the window (called once the icon runs).
func handleReopen(show func()) {
	reopenWindow = show
	C.brainHandleReopen()
}
