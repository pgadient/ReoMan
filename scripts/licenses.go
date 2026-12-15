//go:build ignore

// Writes the license texts of everything linked into ReoMan (the Go standard
// library and the modules from go.mod) to web/licenses.txt. Their licenses
// (MIT, BSD) ask for the notice to go along with every copy of the program,
// so the build embeds the file and the web page links to it.
//
//	go run scripts/licenses.go
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var licenseFile = regexp.MustCompile(`(?i)^(licen[cs]e|copying)(\.(md|txt))?$`)

func main() {
	mods := map[string]string{} // "path version" -> dir
	for _, goos := range []string{"windows", "linux", "darwin"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}\t{{.Dir}}{{end}}", ".")
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			log.Fatalf("go list (%s): %v", goos, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			name, dir, ok := strings.Cut(strings.TrimSpace(line), "\t")
			if ok && strings.Contains(name, " v") { // skip ReoMan itself (no version)
				mods[name] = dir
			}
		}
	}
	goroot, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		log.Fatal(err)
	}

	var b bytes.Buffer
	b.WriteString("ReoMan contains the following software. Their licenses follow.\n")
	b.WriteString("ReoMan enthaelt die folgende Software, mit den Lizenztexten.\n")
	section(&b, "Go standard library (golang.org)", strings.TrimSpace(string(goroot)))
	names := slices.Sorted(func(yield func(string) bool) {
		for n := range mods {
			if !yield(n) {
				return
			}
		}
	})
	for _, n := range names {
		section(&b, n, mods[n])
	}
	if err := os.WriteFile(filepath.Join("web", "licenses.txt"), b.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("web/licenses.txt: %d Module\n", len(names)+1)
}

func section(b *bytes.Buffer, name, dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	var text []byte
	for _, e := range entries {
		if !e.IsDir() && licenseFile.MatchString(e.Name()) {
			if text, err = os.ReadFile(filepath.Join(dir, e.Name())); err != nil {
				log.Fatal(err)
			}
			break
		}
	}
	if text == nil {
		log.Fatalf("%s: keine Lizenzdatei in %s", name, dir)
	}
	fmt.Fprintf(b, "\n%s\n%s\n\n%s\n", strings.Repeat("=", 78), name, bytes.TrimSpace(bytes.ReplaceAll(text, []byte("\r\n"), []byte("\n"))))
}
