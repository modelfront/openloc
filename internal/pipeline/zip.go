package pipeline

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"path"
	"strings"

	"openloc/internal/httputil"
)

// ZipWriter builds an archive one file at a time. Each Add compresses its
// file and flushes it to the destination, so a caller holds only the file it
// is adding (plus the archive itself when it writes to memory). Entry names
// are sanitized (they end up as paths inside the archive) and de-duplicated:
// a ZIP with two identical entry names extracts to one file, silently losing
// one.
type ZipWriter struct {
	buf  *bytes.Buffer
	zw   *zip.Writer
	used map[string]int
}

// NewZipWriter starts an empty archive in memory; Bytes returns it.
func NewZipWriter() *ZipWriter {
	buf := &bytes.Buffer{}
	w := NewZipWriterTo(buf)
	w.buf = buf
	return w
}

// NewZipWriterTo starts an empty archive written to out; Close finishes it.
func NewZipWriterTo(out io.Writer) *ZipWriter {
	return &ZipWriter{zw: zip.NewWriter(out), used: map[string]int{}}
}

// Add compresses one file into the archive and flushes it to the destination.
func (w *ZipWriter) Add(name string, data []byte) error {
	name = uniqueEntryName(httputil.SanitizeFilename(name), w.used)
	fw, err := w.zw.Create(name)
	if err != nil {
		return fmt.Errorf("create zip entry %q: %w", name, err)
	}
	if _, err := fw.Write(data); err != nil {
		return fmt.Errorf("write zip entry %q: %w", name, err)
	}
	if err := w.zw.Flush(); err != nil {
		return fmt.Errorf("flush zip entry %q: %w", name, err)
	}
	return nil
}

// Close writes the archive's directory.
func (w *ZipWriter) Close() error {
	if err := w.zw.Close(); err != nil {
		return fmt.Errorf("close zip: %w", err)
	}
	return nil
}

// Bytes closes an in-memory archive and returns it.
func (w *ZipWriter) Bytes() ([]byte, error) {
	if w.buf == nil {
		return nil, fmt.Errorf("zip writer has no in-memory buffer")
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

// uniqueEntryName turns a second "report.docx" into "report (2).docx".
func uniqueEntryName(name string, used map[string]int) string {
	n, seen := used[name]
	if !seen {
		used[name] = 1
		return name
	}
	ext := path.Ext(name)
	base := strings.TrimSuffix(name, ext)
	for {
		n++
		candidate := fmt.Sprintf("%s (%d)%s", base, n, ext)
		if _, taken := used[candidate]; !taken {
			used[name] = n
			used[candidate] = 1
			return candidate
		}
	}
}
