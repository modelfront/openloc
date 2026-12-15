package translationmemory

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"log/slog"
	"os"
	"time"

	"openloc/internal/logging"
	"openloc/internal/parser"
	"openloc/internal/tmx"
)

// importSource is the file a TM import reads its entries from.
type importSource interface {
	// count is the units in the file.
	count(ctx context.Context) (units int, err error)
	// left is the units the source itself rules out, each with its reason.
	left() []skippedUnit
	// units hands the other units to emit, in file order and in batches of
	// up to size; attrs name the import in its log events.
	units(ctx context.Context, size int, emit func([]importUnit) error, attrs []slog.Attr) error
	// release frees what the source holds once the import ends.
	release(ctx context.Context, s *Service)
}

// errSourceUnreadable is a source whose file could not be opened.
var errSourceUnreadable = errors.New("import source unreadable")

// tmxFile streams a spooled TMX upload. Each batch touches the file, so the
// spool sweep leaves a running import's file alone.
type tmxFile struct{ path string }

func (t tmxFile) count(context.Context) (int, error) { return countTMXEntries(t.path) }

func (tmxFile) left() []skippedUnit { return nil }

func (t tmxFile) units(_ context.Context, size int, emit func([]importUnit) error, attrs []slog.Attr) error {
	f, err := os.Open(t.path)
	if err != nil {
		return errors.Join(errSourceUnreadable, err)
	}
	defer f.Close()
	var read int32
	return tmx.StreamUnits(f, size, func(entries []tmx.Entry) error {
		batch := make([]importUnit, len(entries))
		for i, e := range entries {
			read++
			batch[i] = importUnit{Entry: e, id: e.TUId, pos: read}
		}
		if err := emit(batch); err != nil {
			return err
		}
		touchSpool(t.path, attrs)
		return nil
	})
}

// touchSpool marks a spooled upload as in use, so the spool sweep leaves a
// running import's file alone.
func touchSpool(path string, attrs []slog.Attr) {
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		logging.Warn(context.Background(), err, "TMX spool file not touched", "tm-import-spool-touch-failed", attrs...)
	}
}

func (t tmxFile) release(ctx context.Context, s *Service) { s.removeSpool(ctx, t.path) }

// isXLIFFUpload reports whether the spooled upload is XLIFF: by its root
// element, or by its file name when it has no readable root, so a broken
// file is refused in the terms of the format its name gives.
func isXLIFFUpload(path, fileName string) bool {
	root := rootElement(path)
	return root == "xliff" || root == "" && parser.FormatFromFilename(fileName) == "xliff"
}

// rootElement is the local name of the file's first element; "" when the
// file cannot be read or holds no element before its first error.
func rootElement(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	dec := xml.NewDecoder(io.LimitReader(f, 1<<20))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if el, ok := tok.(xml.StartElement); ok {
			return el.Name.Local
		}
	}
}
