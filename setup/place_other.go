//go:build !darwin

package main

import "errors"

func makeBundle(bundle, program, v string) error { return errors.New("nur auf macOS") }
