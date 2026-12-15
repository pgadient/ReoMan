package main

import (
	"log"
	"os"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
)

// The Windows program is built as a GUI program (-H windowsgui), so that the
// tray icon and the service start without a console window flashing up.
// Started by hand it opens its console window itself, as before; started from
// a command prompt (or by the old program after an update) it writes into that
// one.

var (
	kernel32            = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole   = kernel32.NewProc("AttachConsole")
	procAllocConsole    = kernel32.NewProc("AllocConsole")
	procGetConsoleWin   = kernel32.NewProc("GetConsoleWindow")
	procSetConsoleTitle = kernel32.NewProc("SetConsoleTitleW")
)

const attachParentProcess = ^uintptr(0) // ATTACH_PARENT_PROCESS (-1)

func setupConsole() {
	if slices.Contains(os.Args[1:], "-tray") {
		return
	}
	if isSvc, _ := svc.IsWindowsService(); isSvc {
		return
	}
	if h, _, _ := procGetConsoleWin.Call(); h != 0 {
		return // built as a console program after all
	}
	if ok, _, _ := procAttachConsole.Call(attachParentProcess); ok == 0 {
		if ok, _, _ := procAllocConsole.Call(); ok == 0 {
			return
		}
		title, _ := windows.UTF16PtrFromString("ReoMan")
		procSetConsoleTitle.Call(uintptr(unsafe.Pointer(title))) //nolint:errcheck
	}
	if f, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = f, f
		log.SetOutput(f)
	}
	if f, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = f
	}
}
