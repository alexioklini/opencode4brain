package main

import "strings"

// openTarget: what goes to the system's opener. Windows' url.dll takes a file:// address with
// %20 or %C3%A4 (»Anhänge«) as a file that is not there and opens nothing (win-test Beta 253); the
// plain path opens the file with its program. Other addresses go on as they are.
func openTarget(address string, windows bool) string {
	if windows && strings.HasPrefix(strings.ToLower(address), "file:") {
		if path := fileURLPath(address); path != "" && path != address {
			return path
		}
	}
	return address
}
