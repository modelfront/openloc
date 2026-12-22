package tempfile

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// The spool keeps exactly limit bytes and refuses one more: the upload
// handlers turn ErrSpoolTooLarge into a 413, so an off-by-one there either
// refuses a zip of exactly the limit or lets a bigger one through.
func TestSpool_Limit(t *testing.T) {
	f, size, err := Spool(strings.NewReader("12345"), "spool-test-*", 5)
	if err != nil {
		t.Fatalf("spool at the limit: %v", err)
	}
	defer f.Close()
	if size != 5 {
		t.Fatalf("size = %d, want 5", size)
	}
	got, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "12345" {
		t.Fatalf("content = %q, want it read from the start", got)
	}

	if _, _, err := Spool(strings.NewReader("123456"), "spool-test-*", 5); !errors.Is(err, ErrSpoolTooLarge) {
		t.Fatalf("spool over the limit: err = %v, want ErrSpoolTooLarge", err)
	}
}

// failingReader returns a few bytes, then an error, as a request body that
// stops part way does.
type failingReader struct{ sent bool }

func (r *failingReader) Read(p []byte) (int, error) {
	if !r.sent {
		r.sent = true
		return copy(p, "12"), nil
	}
	return 0, errors.New("connection reset")
}

// An error reading the source is the sender's, and says so; the limit and a
// spool that worked are not.
func TestSpool_SourceReadError(t *testing.T) {
	if _, _, err := Spool(&failingReader{}, "spool-test-*", 5); !errors.Is(err, ErrSourceRead) {
		t.Fatalf("source that stops: err = %v, want ErrSourceRead", err)
	}
	if _, _, err := Spool(strings.NewReader("123456"), "spool-test-*", 5); errors.Is(err, ErrSourceRead) {
		t.Fatalf("spool over the limit: err = %v, want not ErrSourceRead", err)
	}
	f, _, err := Spool(strings.NewReader("123"), "spool-test-*", 5)
	if err != nil {
		t.Fatalf("spool that works: %v", err)
	}
	f.Close()
}

// A spool has no name on disk: a process killed mid-request leaves nothing.
func TestUnlinkedTemp_LeavesNoFile(t *testing.T) {
	f, err := UnlinkedTemp("spool-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := os.Stat(f.Name()); !os.IsNotExist(err) {
		t.Fatalf("stat %s: err = %v, want not exist", f.Name(), err)
	}
	if _, err := f.Write(bytes.Repeat([]byte("x"), 10)); err != nil {
		t.Fatalf("write through the handle: %v", err)
	}
}
