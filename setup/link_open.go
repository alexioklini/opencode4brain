package main

import (
	"os"
	"strings"
)

// openTarget: what goes to the system's opener. Windows' url.dll takes a file:// address with
// %20 or %C3%A4 (»Anhänge«) as a file that is not there and opens nothing (win-test Beta 253); the
// plain path opens the file with its program. Only such an encoded address of an existing FILE is
// turned into its path: folders go on as they came – the app opens them as »file://C:/…«, which
// url.dll shows in the Explorer, and as a path it opened nothing (stable 107, 2026-12-21).
func openTarget(address string, windows bool) string {
	if !windows || !strings.HasPrefix(strings.ToLower(address), "file:") || !strings.Contains(address, "%") {
		return address
	}
	path := fileURLPath(address)
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
		return path
	}
	return address
}
