package main

import (
	"runtime"
	"testing"
)

func TestOpenTargetDecodesFileLinksOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		got := openTarget("file:///C:/Users/admin/Brain%20Agent/Chats/2026-12-21%2013.22.10/Anh%C3%A4nge/kunden-test%20(2).csv", true)
		if got != `C:\Users\admin\Brain Agent\Chats\2026-12-21 13.22.10\Anhänge\kunden-test (2).csv` {
			t.Fatalf("got %q", got)
		}
	} else if got := openTarget("file:///Users/a/Anh%C3%A4nge/x%20(2).csv", true); got != "/Users/a/Anhänge/x (2).csv" {
		t.Fatalf("got %q", got)
	}
	for _, a := range []string{"https://www.oenb.at/a%20b", "mailto:x@y.de"} {
		if got := openTarget(a, true); got != a {
			t.Fatalf("%s → %s", a, got)
		}
	}
	if got := openTarget("file:///x%20y", false); got != "file:///x%20y" {
		t.Fatalf("other systems keep the address: %s", got)
	}
}
