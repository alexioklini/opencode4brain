//go:build darwin

package main

// The calendar for brain-mail, natively: EventKit inside Brain Setup itself, no script. The way
// before (still the fallback, mail-kalender/brain-mail/apple.go jxaEvents) runs JXA in osascript,
// and the ObjC bridge of JXA costs milliseconds per property – eleven properties of a few hundred
// events took seconds. Here one call of predicateForEvents… (EventKit expands recurring events
// itself, as Calendar shows them) and the properties are read in C.
//
// The process is Brain Setup's own, so macOS asks and remembers the calendar access of
// »Brain Setup« – the same permission brain-mail's scripts already use as its children
// (apple_dienst_darwin.go). This code never asks: without full access it answers the status, and
// brain-mail takes its JXA way, which asks macOS (or tells the user how to allow it).

/*
#cgo LDFLAGS: -framework EventKit -framework Foundation
#import <EventKit/EventKit.h>
#include <stdlib.h>
#include <string.h>

// bm_clean: a field without the separators of the answer.
static NSString *bm_clean(NSString *s) {
	if (s == nil) return @"";
	s = [s stringByReplacingOccurrencesOfString:@"\x1e" withString:@" "];
	s = [s stringByReplacingOccurrencesOfString:@"\x1f" withString:@" "];
	return [s stringByReplacingOccurrencesOfString:@"\x1d" withString:@" "];
}

static int bm_cal_status(void) {
	return (int)[EKEventStore authorizationStatusForEntityType:EKEntityTypeEvent];
}

static char *bm_copy(NSString *s) {
	const char *u = [s UTF8String];
	return strdup(u ? u : "");
}

// bm_cal_count: the number of calendars, -1 without full access.
static int bm_cal_count(void) {
	@autoreleasepool {
		if (bm_cal_status() != 3) return -1;
		EKEventStore *store = [[[EKEventStore alloc] init] autorelease]; // no ARC in this package
		return (int)[[store calendarsForEntityType:EKEntityTypeEvent] count];
	}
}

// bm_cal_events: the events between two times (ms since 1970) as records split by \x1e, fields by
// \x1f: id, start ms, end ms, all-day, title, location, organizer, attendee count, availability,
// calendar, recurring, attendees (name|address, split by \x1d). NULL without full access.
static char *bm_cal_events(double fromMs, double toMs) {
	@autoreleasepool {
		if (bm_cal_status() != 3) return NULL;
		EKEventStore *store = [[[EKEventStore alloc] init] autorelease]; // no ARC in this package
		NSDate *from = [NSDate dateWithTimeIntervalSince1970:fromMs / 1000.0];
		NSDate *to = [NSDate dateWithTimeIntervalSince1970:toMs / 1000.0];
		NSPredicate *p = [store predicateForEventsWithStartDate:from endDate:to calendars:nil];
		NSArray<EKEvent *> *events = [store eventsMatchingPredicate:p];
		NSMutableArray<NSString *> *out = [NSMutableArray arrayWithCapacity:events.count];
		for (EKEvent *e in events) {
			NSMutableArray<NSString *> *people = [NSMutableArray array];
			for (EKParticipant *a in e.attendees) {
				NSString *addr = a.URL.resourceSpecifier ?: @"";
				[people addObject:[NSString stringWithFormat:@"%@|%@", bm_clean(a.name), bm_clean(addr)]];
			}
			NSArray *f = @[
				bm_clean(e.eventIdentifier),
				[NSString stringWithFormat:@"%.0f", e.startDate.timeIntervalSince1970 * 1000],
				[NSString stringWithFormat:@"%.0f", e.endDate.timeIntervalSince1970 * 1000],
				e.allDay ? @"1" : @"0",
				bm_clean(e.title),
				bm_clean(e.location),
				e.organizer ? bm_clean(e.organizer.name) : @"",
				[NSString stringWithFormat:@"%lu", (unsigned long)e.attendees.count],
				[NSString stringWithFormat:@"%ld", (long)e.availability],
				bm_clean(e.calendar.title),
				e.hasRecurrenceRules ? @"1" : @"0",
				[people componentsJoinedByString:@"\x1d"],
			];
			[out addObject:[f componentsJoinedByString:@"\x1f"]];
		}
		return bm_copy([out componentsJoinedByString:@"\x1e"]);
	}
}
*/
import "C"

import "unsafe"

// eventKit: the calls into EventKit; replaced in tests (which never touch the real calendar).
var eventKit = struct {
	status func() int
	count  func() int
	events func(fromMs, toMs int64) (string, bool)
}{
	status: func() int { return int(C.bm_cal_status()) },
	count:  func() int { return int(C.bm_cal_count()) },
	events: func(fromMs, toMs int64) (string, bool) {
		p := C.bm_cal_events(C.double(fromMs), C.double(toMs))
		if p == nil {
			return "", false
		}
		defer C.free(unsafe.Pointer(p))
		return C.GoString(p), true
	},
}
