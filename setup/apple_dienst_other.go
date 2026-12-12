//go:build !darwin

package main

// The resident way for brain-mail's scripts: only on the Mac (apple_dienst_darwin.go).
func (e *env) serveAppleZugriff() (stop func()) { return func() {} }
