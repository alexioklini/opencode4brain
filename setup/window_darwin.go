//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#include <stdlib.h>

// A window without a menu cannot paste: the edit menu gives Cmd-V and its friends.
static void brainSetupMenu(void) {
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenuItem *appItem = [[NSMenuItem alloc] init];
	[bar addItem:appItem];
	NSMenu *appMenu = [[NSMenu alloc] init];
	// Hide and minimize as every Mac app has them (mac-test, Beta 191: cmd-H and cmd-M did nothing)
	[appMenu addItemWithTitle:@"Brain Agent ausblenden" action:@selector(hide:) keyEquivalent:@"h"];
	[appMenu addItemWithTitle:@"Im Dock ablegen" action:@selector(performMiniaturize:) keyEquivalent:@"m"];
	[appMenu addItem:[NSMenuItem separatorItem]];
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
// The file dialog of <input type=file> (»+« in the chat view): webview_go hands the web view an
// autoreleased UI delegate, WKWebView keeps it only weakly – it is gone before the first click
// and the »+« opened nothing (mac-test, Beta 193). This delegate is kept for good.
@interface BrainUIDelegate : NSObject <WKUIDelegate>
@end
@implementation BrainUIDelegate
- (void)webView:(WKWebView *)webView runOpenPanelWithParameters:(WKOpenPanelParameters *)parameters
    initiatedByFrame:(WKFrameInfo *)frame completionHandler:(void (^)(NSArray<NSURL *> *))completionHandler {
	NSOpenPanel *panel = [NSOpenPanel openPanel];
	panel.canChooseFiles = YES;
	panel.canChooseDirectories = parameters.allowsDirectories;
	panel.allowsMultipleSelection = parameters.allowsMultipleSelection;
	[panel beginSheetModalForWindow:webView.window completionHandler:^(NSModalResponse r) {
		completionHandler(r == NSModalResponseOK ? panel.URLs : nil);
	}];
}
@end
static BrainUIDelegate *brainUI;
static void brainKeepUI(void *window) {
	NSView *view = ((NSWindow *)window).contentView;
	if (![view isKindOfClass:[WKWebView class]]) return;
	if (!brainUI) brainUI = [[BrainUIDelegate alloc] init];
	((WKWebView *)view).UIDelegate = brainUI;
}
// The print dialog for the page (»Herunterladen – Als PDF«): WKWebView does nothing on
// window.print(), so the window asks the web view for its print operation and runs it as a sheet
// of the window; the dialog has »Als PDF sichern«. The page prints with its print rules (app.css).
static void brainPrint(void *window) {
	dispatch_async(dispatch_get_main_queue(), ^{
		NSWindow *win = (NSWindow *)window;
		NSView *view = win.contentView;
		if (![view isKindOfClass:[WKWebView class]]) return;
		WKWebView *web = (WKWebView *)view;
		NSPrintInfo *info = [[NSPrintInfo sharedPrintInfo] copy];
		info.horizontalPagination = NSPrintingPaginationModeFit;
		info.verticalPagination = NSPrintingPaginationModeAutomatic;
		info.verticallyCentered = NO;
		info.topMargin = 36; info.bottomMargin = 36; info.leftMargin = 36; info.rightMargin = 36;
		NSPrintOperation *op = [web printOperationWithPrintInfo:info];
		op.showsPrintPanel = YES;
		op.showsProgressPanel = YES;
		// Without a frame the operation prints empty pages.
		op.view.frame = web.bounds;
		[op runOperationModalForWindow:win delegate:nil didRunSelector:nil contextInfo:nil];
	});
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
	// brainPrint(): the print dialog for the page as it is shown (board_export.go, »Als PDF«).
	w.Bind("brainPrint", func() {
		C.brainPrint(w.Window())
	})
	w.Dispatch(func() {
		C.brainSetupMenu()
		C.brainKeepUI(w.Window())
		C.brainFocus(w.Window())
	})
	w.Navigate(url)
	w.Run()
	return exitOK
}
