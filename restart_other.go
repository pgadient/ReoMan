//go:build !windows

package main

import (
	"os"
	"syscall"
)

// restartProgram replaces this process with the new program (same process
// ID, so services like systemd do not notice).
func restartProgram(exe string) error {
	return syscall.Exec(exe, os.Args, os.Environ())
}
