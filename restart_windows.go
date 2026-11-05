package main

import (
	"os"
	"os/exec"
)

// restartProgram starts the new program in the same console window. A
// running .exe cannot replace itself, so the old process exits right after.
func restartProgram(exe string) error {
	cmd := exec.Command(exe, os.Args[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Dir, _ = os.Getwd()
	return cmd.Start()
}
