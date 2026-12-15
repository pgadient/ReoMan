//go:build !darwin && !linux

package main

func desktopStartup(*Config)        {}
func startupProblem(string, error) {}
