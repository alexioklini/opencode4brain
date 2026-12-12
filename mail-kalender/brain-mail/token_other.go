//go:build !windows

package main

// Prototype: the file alone (mode 600). Before a release: the Keychain (Security framework).
func seal(plain []byte) ([]byte, error)  { return plain, nil }
func unseal(data []byte) ([]byte, error) { return data, nil }
