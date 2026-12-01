//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>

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

static void brainFocus(void *window) {
	[NSApp activateIgnoringOtherApps:YES];
	[(NSWindow *)window makeKeyAndOrderFront:nil];
	[(NSWindow *)window center];
}
*/
import "C"

import (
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
	w.SetTitle("Brain Setup – opencode")
	w.SetSize(1060, 800, webview.HintNone)
	w.SetSize(760, 560, webview.HintMin)
	w.Bind("brainFocus", func() {
		w.Dispatch(func() { C.brainFocus(w.Window()) })
	})
	w.Dispatch(func() {
		C.brainSetupMenu()
		C.brainFocus(w.Window())
	})
	w.Navigate(url)
	w.Run()
	return exitOK
}
