package main

import (
	"os"
	"os/exec"
)

// restartProgram starts the new program in the same console window. A
// running .exe cannot replace itself, so the old process exits right after.
// As a Windows service it only exits: Windows restarts the service with the
// new file (recovery actions set up with the service).
func restartProgram(exe string) error {
	if runningAsService() {
		return nil
	}
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Dir, _ = os.Getwd()
	return cmd.Start()
}
