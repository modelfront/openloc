package pipeline

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// writeArchive must compress each artifact into the output before it builds
// the next one, so the server never holds more than one artifact. Each build
// records how much archive is already written; that count must grow from
// one build to the next.
func TestWriteArchive_CompressesEachEntryBeforeTheNext(t *testing.T) {
	var out bytes.Buffer
	var seen []int
	item := func(name string) downloadItem {
		return downloadItem{build: func(context.Context) (string, []byte, error) {
			seen = append(seen, out.Len())
			return name, []byte(strings.Repeat(name, 1000)), nil
		}}
	}
	items := []downloadItem{item("a.txt"), item("b.txt"), item("c.txt")}

	if err := writeArchive(context.Background(), &out, items, 1<<20); err != nil {
		t.Fatalf("writeArchive: %v", err)
	}
	for i := 1; i < len(seen); i++ {
		if seen[i] <= seen[i-1] {
			t.Fatalf("entry %d was built before entry %d reached the output (written bytes at each build: %v)", i, i-1, seen)
		}
	}
	zr, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	if len(zr.File) != 3 {
		t.Fatalf("expected 3 entries, got %d", len(zr.File))
	}
}

// The size cap stops the build at the first item that passes it.
func TestWriteArchive_StopsAtSizeCap(t *testing.T) {
	built := 0
	item := downloadItem{build: func(context.Context) (string, []byte, error) {
		built++
		return "x.txt", make([]byte, 10), nil
	}}
	err := writeArchive(context.Background(), &bytes.Buffer{}, []downloadItem{item, item, item, item}, 15)
	if !errors.Is(err, errDownloadTooLarge) {
		t.Fatalf("expected errDownloadTooLarge, got %v", err)
	}
	if built != 2 {
		t.Errorf("expected the build to stop at the second item, built %d", built)
	}
}

// The spool file has no name on disk from the moment it exists: not while the
// archive is built, not once it is ready to send, not after a failed build.
// A process killed at any point then leaves no customer content behind.
// (Unlinking an open file keeps its data readable through the handle on Linux
// and macOS, the platforms the server runs on.)
func TestSpoolArchive_LeavesNoFileOnDisk(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	onDisk := func() []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read temp dir: %v", err)
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		return names
	}
	var duringBuild []string
	item := func(name string, fail bool) downloadItem {
		return downloadItem{build: func(context.Context) (string, []byte, error) {
			duringBuild = append(duringBuild, onDisk()...)
			if fail {
				return "", nil, errors.New("injected build failure")
			}
			return name, []byte(strings.Repeat(name, 100)), nil
		}}
	}

	f, size, err := spoolItems([]downloadItem{item("a.txt", false), item("b.txt", false)})
	if err != nil {
		t.Fatalf("spool: %v", err)
	}
	defer f.Close()
	if len(duringBuild) > 0 {
		t.Errorf("spool file visible in the temp dir during the build: %v", duringBuild)
	}
	if names := onDisk(); len(names) > 0 {
		t.Errorf("spool file visible in the temp dir while the archive waits to be sent: %v", names)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		t.Fatalf("read spool through its handle: %v", err)
	}
	if int64(len(data)) != size {
		t.Fatalf("read %d bytes through the handle, size says %d", len(data), size)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), size)
	if err != nil {
		t.Fatalf("open spooled archive: %v", err)
	}
	if len(zr.File) != 2 {
		t.Errorf("expected 2 entries, got %d", len(zr.File))
	}

	if _, _, err := spoolItems([]downloadItem{item("c.txt", false), item("d.txt", true)}); err == nil {
		t.Fatal("expected the injected build failure")
	}
	if names := onDisk(); len(names) > 0 {
		t.Errorf("spool file left in the temp dir after a failed build: %v", names)
	}
}

// spoolItems builds the archive of items into a spool, as a download does.
func spoolItems(items []downloadItem) (*os.File, int64, error) {
	return spoolWith(context.Background(), func(ctx context.Context, out io.Writer) error {
		return writeArchive(ctx, out, items, 1<<20)
	})
}
