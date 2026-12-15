//go:build !darwin && !linux && !windows

package main

func desktopStartup(*Config, bool) {}
func startupProblem(string, error) {}
