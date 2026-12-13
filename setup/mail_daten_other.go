//go:build !darwin

package main

// Mail's own data are read only on the Mac (apple_daten_darwin.go); the card is not shown elsewhere.
func (e *env) mailDataState() string { return "" }

func (e *env) forgetMailData() {}
