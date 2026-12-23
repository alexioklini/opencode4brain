//go:build windows

package main

// The ODBC driver: on Windows it calls odbc32.dll directly, without cgo. Elsewhere the program only
// runs its tests (a connection then fails with an unknown driver).
import _ "github.com/alexbrainman/odbc"
