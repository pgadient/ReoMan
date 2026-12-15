//go:build !windows && !darwin && !linux

package main

import (
	"errors"
	"fmt"
	"os"
)

func autostartStartup(*Config) {}
func startServiceHandler()     {}

func runServiceCommand(string, string, string) int {
	fmt.Fprintln(os.Stderr, "-service gibt es nur unter Windows")
	return 2
}

func (a *app) autostartStatus() autostartStatus { return autostartStatus{} }

func (a *app) enableAutostart() (bool, error) {
	return false, errors.New("auf diesem System nicht verfuegbar")
}

func (a *app) disableAutostart() error { return nil }
