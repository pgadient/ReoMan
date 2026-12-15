//go:build !windows

package main

import "errors"

const dpapiAvailable = false

func dpapiProtect([]byte, bool) ([]byte, error) { return nil, errors.New("nur unter Windows") }
func dpapiUnprotect([]byte) ([]byte, error)     { return nil, errors.New("nur unter Windows") }
