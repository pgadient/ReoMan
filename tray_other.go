//go:build !windows

package main

import (
	"fmt"
	"os"
)

func runTray(string) {
	fmt.Fprintln(os.Stderr, "-tray gibt es nur unter Windows")
}
