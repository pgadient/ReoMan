package main

import (
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
)

// server.log next to the config keeps the server's own messages and, above all,
// the stack trace of a crash: a console window that closes with the process
// takes both with it. Past 2 MB the old file is kept once as server.log.old.

const serverLogMax = 2 << 20

func openServerLog(dir string) {
	path := filepath.Join(dir, "server.log")
	if st, err := os.Stat(path); err == nil && st.Size() > serverLogMax {
		os.Rename(path, path+".old") //nolint:errcheck
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Printf("server.log: %v", err)
		return
	}
	log.SetOutput(logWriter{f})
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Printf("server.log: %v", err)
	}
	log.Printf("ReoMan %s gestartet (PID %d)", version, os.Getpid())
}

// logWriter writes to the file and, where there is one, the console. A Windows
// service has no console: writing to stderr fails there, and io.MultiWriter would
// stop at that error before the file.
type logWriter struct{ f *os.File }

func (w logWriter) Write(p []byte) (int, error) {
	os.Stderr.Write(p) //nolint:errcheck
	return w.f.Write(p)
}
