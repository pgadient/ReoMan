package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// client.log next to the config collects player events from the browsers
// (e.g. why a phone shows no picture). Kept small: past 1 MB it starts over.

const clientLogMax = 1 << 20

var clientLogMu sync.Mutex

func (a *app) clientLogPath() string {
	return filepath.Join(filepath.Dir(a.cfg.path), "client.log")
}

func (a *app) handleClientLog(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UA    string   `json:"ua"`
		Lines []string `json:"lines"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	clean := func(s string, n int) string {
		s = strings.Map(func(c rune) rune {
			if c < ' ' {
				return ' '
			}
			return c
		}, s)
		if len(s) > n {
			s = s[:n]
		}
		return s
	}
	var b strings.Builder
	client := clean(r.RemoteAddr, 60) + " " + clean(req.UA, 200)
	for i, l := range req.Lines {
		if i == 100 {
			break
		}
		fmt.Fprintf(&b, "%s | %s\n", clean(l, 500), client)
	}

	clientLogMu.Lock()
	defer clientLogMu.Unlock()
	path := a.clientLogPath()
	flag := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if st, err := os.Stat(path); err == nil && st.Size() > clientLogMax {
		flag = os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flag, 0o600)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer f.Close()
	f.WriteString(b.String()) //nolint:errcheck
	writeJSON(w, map[string]bool{"ok": true})
}
