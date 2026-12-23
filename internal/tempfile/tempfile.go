// Package tempfile holds a large upload or download on disk instead of in
// memory, in a temporary file that disappears with its handle.
package tempfile

import (
	"errors"
	"fmt"
	"io"
	"os"
)

// ErrSpoolTooLarge is a spool that passed its limit.
var ErrSpoolTooLarge = errors.New("spool limit passed")

// ErrSourceRead wraps an error reading what Spool copies, such as a request
// body that stopped: the sender's side, not the server's disk.
var ErrSourceRead = errors.New("spool source read failed")

// SourceReader returns r with its errors wrapped in ErrSourceRead, for a caller
// that copies r to a file of its own.
func SourceReader(r io.Reader) io.Reader { return sourceReader{r} }

type sourceReader struct{ r io.Reader }

func (s sourceReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if err != nil && err != io.EOF {
		err = fmt.Errorf("%w: %w", ErrSourceRead, err)
	}
	return n, err
}

// UnlinkedTemp creates a temporary file and removes its name at once, so its
// content lives only as long as the open handle: a process killed mid-request
// leaves nothing on disk. Reading an unlinked file through its handle works on
// Linux and macOS, where the server runs; on Windows the unlink fails.
func UnlinkedTemp(pattern string) (*os.File, error) {
	f, err := os.CreateTemp("", pattern)
	if err != nil {
		return nil, fmt.Errorf("create spool: %w", err)
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, fmt.Errorf("unlink spool: %w", err)
	}
	return f, nil
}

// Spool copies r into an UnlinkedTemp file and returns it rewound, with its
// size. More than limit bytes is ErrSpoolTooLarge; an error reading r wraps
// ErrSourceRead, and any other error is the server's own.
func Spool(r io.Reader, pattern string, limit int64) (*os.File, int64, error) {
	f, err := UnlinkedTemp(pattern)
	if err != nil {
		return nil, 0, err
	}
	size, err := io.Copy(f, io.LimitReader(SourceReader(r), limit+1))
	if err == nil && size > limit {
		err = ErrSpoolTooLarge
	}
	if err == nil {
		_, err = f.Seek(0, io.SeekStart)
	}
	if err != nil {
		f.Close()
		return nil, 0, err
	}
	return f, size, nil
}
