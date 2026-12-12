package main

import (
	"os/exec"
	"strings"
	"testing"
)

// The request of jxaCalendarAsk with a fake EventKit that answers as JXA does on macOS 27: the
// status as a string. Runs the script's JavaScript in node (skipped without node); no EventKit,
// no calendar of this Mac.
func TestCalendarAskWithStatusAsString(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node fehlt")
	}
	fake := `
let status = process.argv[1], asked = 0;
const $ = {
	EKEntityTypeEvent: 0,
	EKEventStore: { authorizationStatusForEntityType: () => status },
	NSDate: {
		dateWithTimeIntervalSinceNow: (s) => ({ t: Date.now() + s * 1000 }),
		get date() { return { compare: (o) => (Date.now() < o.t ? -1 : 1) }; },
	},
	NSRunLoop: { currentRunLoop: { runUntilDate: () => {} } },
};
const store = { requestFullAccessToEventsWithCompletion: (cb) => { asked++; status = process.argv[2]; if (process.argv[4] !== 'ohne') cb(true, null); } };
` + jxaCalendarAsk + `
const st = calendarAsk(store, process.argv[3] === '1');
console.log([asked, st[0], st[1], typeof st[1], st[1] !== 3 ? 'STATUS' : 'LESEN'].join(' '));
`
	for _, c := range []struct{ before, after, ask, want string }{
		{"0", "3", "1", "1 0 3 number LESEN"},  // not asked: macOS asks, full access
		{"0", "2", "1", "1 0 2 number STATUS"}, // not asked: refused in the dialog
		{"4", "3", "1", "1 4 3 number LESEN"},  // write only: asked for full access
		{"0", "3", "0", "0 0 0 number STATUS"}, // BRAIN_MAIL_NICHT_FRAGEN: no dialog
		{"3", "3", "1", "0 3 3 number LESEN"},  // full access: no request
		{"2", "3", "1", "0 2 2 number STATUS"}, // refused before: no request (Settings)
	} {
		out, err := exec.Command(node, "-e", fake, "--", c.before, c.after, c.ask, "").CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		if got := strings.TrimSpace(string(out)); got != c.want {
			t.Errorf("vorher %s, nachher %s, fragen %s: %q, erwartet %q", c.before, c.after, c.ask, got, c.want)
		}
	}
}

// The completion of requestFullAccess… does not come (JXA on mac-test, Beta 122): the answer is the
// changed status, not the end of the 120 s wait.
func TestCalendarAskEndsWhenStatusChangesWithoutCompletion(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node fehlt")
	}
	fake := `
let status = 0, asked = 0, polls = 0;
const $ = {
	EKEntityTypeEvent: 0,
	EKEventStore: { authorizationStatusForEntityType: () => status },
	NSDate: {
		dateWithTimeIntervalSinceNow: (s) => ({ t: Date.now() + s * 1000 }),
		get date() { return { compare: (o) => (Date.now() < o.t ? -1 : 1) }; },
	},
	NSRunLoop: { currentRunLoop: { runUntilDate: () => { if (++polls === 3) status = 3; } } },
};
const store = { requestFullAccessToEventsWithCompletion: (cb) => { asked++; } };
` + jxaCalendarAsk + `
const st = calendarAsk(store, true);
console.log([asked, st[0], st[1], st[2] < 5000 ? 'schnell' : 'gewartet'].join(' '));
`
	out, err := exec.Command(node, "-e", fake).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got := strings.TrimSpace(string(out)); got != "1 0 3 schnell" {
		t.Fatalf("%q", got)
	}
}
