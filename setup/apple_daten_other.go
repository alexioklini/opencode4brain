//go:build !darwin && !windows

package main

// Mail's data and EventKit exist only on the Mac (apple_daten_darwin.go).
var appleDataKinds = map[string]bool{}

func (e *env) appleData(r appleRequest) appleAnswer {
	return appleAnswer{Exit: 7, Stderr: "nur auf dem Mac"}
}
