//go:build !darwin

package main

func newApple() (Source, error) {
	return nil, fail("nicht-installiert", "Apple Mail gibt es nur auf dem Mac.")
}
