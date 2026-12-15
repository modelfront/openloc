// Package envfile sets keys in a Docker Compose .env file (KEY=value lines)
// and leaves every other line, comment and line ending as it is.
package envfile

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// ErrValue is returned for a value the file cannot hold: a single quote or a
// line break.
var ErrValue = errors.New("value has a character that cannot be saved")

// addedComment heads the keys Set adds at the end of the file.
const addedComment = "# Saved by the setup page"

var keyPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// plain is a value that needs no quotes. Anything else is single-quoted, so
// Compose reads it literally (no $ interpolation).
var plain = regexp.MustCompile(`^[A-Za-z0-9._~+/=:@-]*$`)

// Set gives each key its value in the file at path: a line that assigns the
// key is replaced, a missing key is added at the end. The file must exist.
// The file is rewritten in place, not replaced: a single file bind-mounted
// into a container cannot be renamed over. The new content is checked to read
// back as the given values before anything is written.
func Set(path string, values map[string]string) error {
	for k, v := range values {
		if !keyPattern.MatchString(k) {
			return fmt.Errorf("envfile: bad key %q", k)
		}
		if strings.ContainsAny(v, "'\r\n") {
			return ErrValue
		}
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated := render(old, values)
	got := Parse(updated)
	for k, v := range values {
		if got[k] != v {
			return fmt.Errorf("envfile: %s does not read back as written", k)
		}
	}
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	if err := writeInPlace(f, old, updated); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

type file interface {
	WriteAt(b []byte, off int64) (int, error)
	Truncate(size int64) error
	Sync() error
}

// writeInPlace overwrites the file's content old with updated, without
// emptying it first, and puts old back when the write fails. The file also
// holds the database password and the server's secret keys: a full disk must
// not leave it empty or cut short.
func writeInPlace(f file, old, updated []byte) error {
	err := overwrite(f, updated)
	if err == nil {
		return nil
	}
	if restoreErr := overwrite(f, old); restoreErr != nil {
		return fmt.Errorf("envfile: write failed (%w) and the old content could not be put back: %v", err, restoreErr)
	}
	return err
}

func overwrite(f file, content []byte) error {
	if _, err := f.WriteAt(content, 0); err != nil {
		return err
	}
	if err := f.Truncate(int64(len(content))); err != nil {
		return err
	}
	return f.Sync()
}

func render(old []byte, values map[string]string) []byte {
	eol := "\n"
	if bytes.Contains(old, []byte("\r\n")) {
		eol = "\r\n"
	}
	text := strings.ReplaceAll(string(old), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	trailing := len(lines) > 0 && lines[len(lines)-1] == ""
	if trailing {
		lines = lines[:len(lines)-1]
	}
	done := map[string]bool{}
	for i, line := range lines {
		if k, ok := assignedKey(line); ok {
			if v, set := values[k]; set {
				lines[i] = k + "=" + quote(v)
				done[k] = true
			}
		}
	}
	var missing []string
	for k := range values {
		if !done[k] {
			missing = append(missing, k)
		}
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, addedComment)
		for _, k := range missing {
			lines = append(lines, k+"="+quote(values[k]))
		}
	}
	return []byte(strings.Join(lines, eol) + eol)
}

// assignedKey is the key a line assigns, if it assigns one.
func assignedKey(line string) (string, bool) {
	s := strings.TrimSpace(line)
	s = strings.TrimPrefix(s, "export ")
	eq := strings.IndexByte(s, '=')
	if eq <= 0 {
		return "", false
	}
	k := strings.TrimSpace(s[:eq])
	return k, keyPattern.MatchString(k)
}

func quote(v string) string {
	if plain.MatchString(v) {
		return v
	}
	return "'" + v + "'"
}

// Parse reads the KEY=value lines of an env file: the last assignment of a key
// wins, a single- or double-quoted value loses its quotes, and an unquoted
// value ends at " #".
func Parse(content []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n") {
		k, ok := assignedKey(line)
		if !ok {
			continue
		}
		s := strings.TrimPrefix(strings.TrimSpace(line), "export ")
		v := strings.TrimSpace(s[strings.IndexByte(s, '=')+1:])
		switch {
		case len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && strings.IndexByte(v[1:], v[0]) >= 0:
			v = v[1 : 1+strings.IndexByte(v[1:], v[0])]
		default:
			if i := strings.Index(v, " #"); i >= 0 {
				v = strings.TrimSpace(v[:i])
			}
		}
		out[k] = v
	}
	return out
}
