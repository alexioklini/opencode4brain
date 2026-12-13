package main

import (
	"fmt"
	"strings"
	"testing"
)

// Beta 140: the Mac program in the release did not match the manifest's checksum. The update
// service tried every 17 s and each run ended »Auf dem Soll-Stand 140« – the window showed the new
// state while the old program ran. A failed self-update is a problem and the state stays behind.
func TestAFailedSelfUpdateIsAProblemAndKeepsTheState(t *testing.T) {
	d := newDevice(t)
	saved := version
	version = "0.1.0"
	t.Cleanup(func() { version = saved })
	d.write("geheim\n", ".config", "opencode", "nutzer.key")
	d.publish(1, fmt.Sprintf(`"opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`, platformKey(), d.cli("2.4.3"), plugins("v1")))
	d.expect(d.run("update"), exitOK)

	e, _ := newEnv()
	bad := fmt.Sprintf(`{"file": "brain-setup-neu", "sha256": %q}`, strings.Repeat("0", 64))
	d.artifact("brain-setup-neu", "brain-setup", "#!/bin/sh\necho neu\n")
	d.publish(2, fmt.Sprintf(`"setup": {"version": "0.2.0", "files": {%q: %s}}, "opencode": {"version": "2.4.3", "files": {%q: %s}}, %s`,
		e.programKey(), bad, platformKey(), d.cli("2.4.3"), plugins("v1")))
	d.expect(d.run("update"), exitProblem)
	out := d.out.String()
	if !strings.Contains(out, "✗ brain-setup: 0.1.0 → 0.2.0 gescheitert") || strings.Contains(out, "Auf dem Soll-Stand 2") {
		t.Fatalf("output:\n%s", out)
	}
	if st := e.loadState(); st.Serial != 1 {
		t.Fatalf("state serial %d, want 1", st.Serial)
	}
}
