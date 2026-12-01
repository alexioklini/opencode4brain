//go:build !windows

package main

import (
	"os"
	"os/exec"
	"os/signal"
)

// hideInput stops the terminal from showing what is typed. The returned function shows it
// again; an interrupted program does not leave the terminal silent.
func hideInput() (func(), bool) {
	stty := func(arg string) error {
		cmd := exec.Command("/bin/stty", arg)
		cmd.Stdin = os.Stdin
		return cmd.Run()
	}
	if stty("-echo") != nil {
		return nil, false
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	go func() {
		if _, ok := <-interrupted; ok {
			stty("echo")
			os.Exit(130)
		}
	}()
	return func() {
		signal.Stop(interrupted)
		close(interrupted)
		stty("echo")
	}, true
}
