package main

import (
	"os"
	"strings"
	"testing"
)

// The window's token never stands among a program's arguments (ps shows them): mac-test, Beta 293.
func TestWindowAddressComesThroughThePipe(t *testing.T) {
	for in, want := range map[string]string{
		"http://127.0.0.1:5000/?t=abc\n": "http://127.0.0.1:5000/?t=abc", "": "", "\n": "", "https://example.com/?t=abc\n": "", "http://example.com\n": "", "file:///etc/passwd\n": "",
	} {
		if got := readWindowAddress(strings.NewReader(in)); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	src, err := os.ReadFile("app.go")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(src), `"window", w.url`) {
		t.Fatal("the address is an argument again")
	}
}
