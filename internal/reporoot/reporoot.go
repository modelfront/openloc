// Package reporoot finds the repository root for tests that read files
// outside their own package (migrations, testdata, generated SQL).
//
// It walks up from the working directory, which go test sets to the test's
// package folder. runtime.Caller is no use here: under -trimpath (the local
// gate's GOFLAGS) it returns "openloc/internal/...", not a path on disk.
package reporoot

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const modulePath = "openloc"

var (
	once sync.Once
	dir  string
	err  error
)

// Dir returns the folder holding the openloc module's go.mod. It panics when
// there is none above the working directory: a test run outside the module
// cannot find its inputs either way.
func Dir() string {
	once.Do(func() { dir, err = find() })
	if err != nil {
		panic(err)
	}
	return dir
}

// Join is filepath.Join(Dir(), elem...).
func Join(elem ...string) string {
	return filepath.Join(append([]string{Dir()}, elem...)...)
}

func find() (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("reporoot: working directory: %w", err)
	}
	for d := wd; ; d = filepath.Dir(d) {
		if isModuleRoot(filepath.Join(d, "go.mod")) {
			return d, nil
		}
		if filepath.Dir(d) == d {
			return "", fmt.Errorf("reporoot: no go.mod for module %s above %s", modulePath, wd)
		}
	}
}

// isModuleRoot reports whether path is the go.mod of the openloc module, so
// the go.mod of a nested module is skipped.
func isModuleRoot(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if fields := strings.Fields(s.Text()); len(fields) == 2 && fields[0] == "module" {
			return fields[1] == modulePath
		}
	}
	return false
}
