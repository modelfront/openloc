package translationmemory

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strconv"
	"time"

	"openloc/internal/langcode"
	"openloc/internal/limiter"
	"openloc/internal/parser"
	"openloc/internal/tmx"
)

// maxXLIFFImportSize caps an XLIFF import: it is parsed whole in memory, like
// an XLIFF project file, which has the same cap. A variable so a test can
// lower it.
var maxXLIFFImportSize int64 = 50 << 20

// maxXLIFFChecks is how many XLIFF files a server process reads inside
// requests at once, and maxTenantXLIFFChecks how many of them for one tenant:
// a file is parsed whole in memory, and the parser's own budget does not count
// XLIFF. The parse of a running import is under importSlots instead.
const (
	maxXLIFFChecks       = 2
	maxTenantXLIFFChecks = 1
)

var xliffCheckSlots = limiter.New(maxXLIFFChecks, maxTenantXLIFFChecks, 5*time.Second, parser.ErrBusy)

// ImportUnits says which units of an XLIFF file become TM entries.
type ImportUnits string

const (
	// ImportConfirmed takes the units the file marks confirmed (translated,
	// reviewed, final, signed-off or approved, in the CAT tool's own terms),
	// except those OpenLoc's own export marks approved automatically or by the
	// AI assistant.
	ImportConfirmed ImportUnits = "confirmed"
	// ImportAll takes every unit with a target.
	ImportAll ImportUnits = "all"
)

// ParseImportUnits reads the `units` field of an import; "" is
// ImportConfirmed.
func ParseImportUnits(s string) (ImportUnits, error) {
	switch u := ImportUnits(s); u {
	case "":
		return ImportConfirmed, nil
	case ImportConfirmed, ImportAll:
		return u, nil
	}
	return "", invalid("units must be %q or %q", ImportConfirmed, ImportAll)
}

// ImportOptions are the choices of an import. Units and IncludeLocked are
// an XLIFF's, Sheet an Excel or CSV file's; OnConflict is every format's.
type ImportOptions struct {
	Units ImportUnits
	// IncludeLocked takes the units the file marks translate="no" like any
	// other unit; without it they are left out.
	IncludeLocked bool
	// Sheet reads an .xlsx or .csv by its columns; such a file needs one.
	Sheet *SheetMapping
	// OnConflict is what the import does with a unit whose source the TM
	// holds with another target; "" is ConflictNewest.
	OnConflict OnConflict
	// UserID is the user who imports: an Excel or CSV import names them as
	// the author of its entries, and an entry the import overwrites as its
	// editor when the file names none.
	UserID int64
}

// ParseImportOptions reads the `units`, `include_locked` and `on_conflict`
// fields of an import; "" is ImportConfirmed, locked units left out and
// ConflictNewest.
func ParseImportOptions(units, includeLocked, onConflict string) (ImportOptions, error) {
	u, err := ParseImportUnits(units)
	if err != nil {
		return ImportOptions{}, err
	}
	c, err := ParseOnConflict(onConflict)
	if err != nil {
		return ImportOptions{}, err
	}
	opts := ImportOptions{Units: u, OnConflict: c}
	if includeLocked != "" {
		if opts.IncludeLocked, err = strconv.ParseBool(includeLocked); err != nil {
			return ImportOptions{}, invalid("include_locked must be true or false")
		}
	}
	return opts, nil
}

// xliffEntries is an XLIFF upload, parsed: the units that can become
// entries, the units the options rule out, and the number of units in it.
type xliffEntries struct {
	list     []importUnit
	ruledOut []skippedUnit
	total    int
}

func (x xliffEntries) left() []skippedUnit { return x.ruledOut }

func (x xliffEntries) units(_ context.Context, size int, emit func([]importUnit) error, _ []slog.Attr) error {
	for batch := range slices.Chunk(x.list, size) {
		if err := emit(batch); err != nil {
			return err
		}
	}
	return nil
}

// xliffFile is a spooled XLIFF upload. count parses it, so an import that
// waits for its slot holds the file on disk and nothing in memory.
type xliffFile struct {
	path     string
	tenantID int64
	opts     ImportOptions
	xliffEntries
}

func (x *xliffFile) count(ctx context.Context) (int, error) {
	entries, err := openXLIFFImport(ctx, x.tenantID, x.path, x.opts)
	if err != nil {
		return 0, err
	}
	x.xliffEntries = entries
	return entries.total, nil
}

// checkXLIFFImport reads the spooled XLIFF at path like openXLIFFImport, for
// its errors only, once a request may read one.
func checkXLIFFImport(ctx context.Context, tenantID int64, path string, opts ImportOptions) error {
	release, err := xliffCheckSlots.Acquire(ctx, tenantID, 1)
	if err != nil {
		return err
	}
	defer release()
	_, err = openXLIFFImport(ctx, tenantID, path, opts)
	return err
}

// openXLIFFImport parses the spooled XLIFF at path into the units opts
// picks, in the file's language pair. A file that is too large, not
// readable XLIFF, names no single language pair, or gives no entry is a
// ValidationError; parser.ErrBusy passes through.
func openXLIFFImport(ctx context.Context, tenantID int64, path string, opts ImportOptions) (xliffEntries, error) {
	info, err := os.Stat(path)
	if err != nil {
		return xliffEntries{}, fmt.Errorf("stat spool file: %w", err)
	}
	if info.Size() > maxXLIFFImportSize {
		return xliffEntries{}, invalid("XLIFF files can be up to %d MB", maxXLIFFImportSize>>20)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return xliffEntries{}, fmt.Errorf("read spool file: %w", err)
	}
	segs, src, tgt, err := readXLIFF(ctx, tenantID, content)
	if err != nil {
		return xliffEntries{}, err
	}

	out := xliffEntries{total: len(segs)}
	locked := 0
	for i, seg := range segs {
		pos := int32(i + 1)
		if reason, status := ruleOut(seg, opts); reason != "" {
			if reason == SkipLocked {
				locked++
			}
			out.ruledOut = append(out.ruledOut, skippedUnit{
				pos: pos, id: seg.Key, reason: reason, status: status,
				sourceLang: src, targetLang: tgt,
				source: seg.Text, target: seg.Target,
				sourceRich: seg.RichText, targetRich: seg.TargetRichText,
			})
			continue
		}
		out.list = append(out.list, importUnit{
			Entry: tmx.Entry{
				SourceLang:     src,
				TargetLang:     tgt,
				SourceText:     seg.Text,
				TargetText:     seg.Target,
				SourceRichText: seg.RichText,
				TargetRichText: seg.TargetRichText,
			},
			id:  seg.Key,
			pos: pos,
		})
	}
	switch {
	case len(out.list) > 0:
		return out, nil
	case locked == len(segs):
		return xliffEntries{}, invalid(`every unit of the XLIFF file is locked (translate="no") — choose "Include locked units" (include_locked=true) to import them`)
	case opts.Units == ImportConfirmed:
		return xliffEntries{}, invalid(`the XLIFF file has no confirmed units with a translation — choose "All with a translation" (units=all) to import the others`)
	}
	return xliffEntries{}, invalid("the XLIFF file has no units with a translation")
}

// readXLIFF parses an XLIFF upload into its units, the translate="no" ones
// included, and its language pair. A file that is not readable XLIFF or
// names no single language pair is a ValidationError; parser.ErrBusy passes
// through.
func readXLIFF(ctx context.Context, tenantID int64, content []byte) (segs []parser.Segment, src, tgt string, err error) {
	src, tgt, err = parser.XLIFFLanguages(content)
	switch {
	case errors.Is(err, parser.ErrXLIFFMixedLanguages):
		return nil, "", "", invalid("the files in this XLIFF have different language pairs — import them one at a time")
	case err != nil:
		return nil, "", "", invalid("invalid XLIFF file — check that the file is well-formed XML")
	}
	src, tgt = langcode.Normalize(src), langcode.Normalize(tgt)
	if src == "" || tgt == "" {
		return nil, "", "", invalid("the XLIFF file does not name its source and target language")
	}
	segs, err = parser.ParseContext(ctx, parser.XLIFF{KeepNoTranslate: true}, content, tenantID)
	if errors.Is(err, parser.ErrBusy) {
		return nil, "", "", err
	}
	if err != nil {
		return nil, "", "", invalid("invalid XLIFF file — check that it is well-formed XML with translation units")
	}
	return segs, src, tgt, nil
}

// XLIFFPreview is what an XLIFF file holds, for the import dialog.
type XLIFFPreview struct {
	// Units is the number of units in the file.
	Units int `json:"units"`
	// Locked is how many of them the file marks translate="no".
	Locked int `json:"locked"`
}

// PreviewXLIFF counts the units of an XLIFF upload without importing any. It
// reads the file once a request may; parser.ErrBusy means there was no room. A
// file that is too large or cannot be imported is a ValidationError.
func (s *Service) PreviewXLIFF(ctx context.Context, tenantID int64, file io.Reader) (XLIFFPreview, error) {
	release, err := xliffCheckSlots.Acquire(ctx, tenantID, 1)
	if err != nil {
		return XLIFFPreview{}, err
	}
	defer release()
	content, err := io.ReadAll(io.LimitReader(file, maxXLIFFImportSize+1))
	if err != nil {
		return XLIFFPreview{}, invalid("the file could not be read")
	}
	if int64(len(content)) > maxXLIFFImportSize {
		return XLIFFPreview{}, invalid("XLIFF files can be up to %d MB", maxXLIFFImportSize>>20)
	}
	segs, _, _, err := readXLIFF(ctx, tenantID, content)
	if err != nil {
		return XLIFFPreview{}, err
	}
	p := XLIFFPreview{Units: len(segs)}
	for _, seg := range segs {
		if seg.NoTranslate {
			p.Locked++
		}
	}
	return p, nil
}

// ruleOut is the reason opts leave seg out of the import, and for a unit
// that is not confirmed the status the file gives it; "" when seg becomes a
// TM entry. A segment OpenLoc approved automatically or through the AI
// assistant is not confirmed for this: no person reviewed it, and it would
// feed machine output back into the TM.
func ruleOut(seg parser.Segment, opts ImportOptions) (reason, status string) {
	if seg.NoTranslate && !opts.IncludeLocked {
		return SkipLocked, ""
	}
	if seg.Target == "" && seg.TargetRichText == "" {
		return SkipNoTranslation, ""
	}
	if opts.Units == ImportAll {
		return "", ""
	}
	if m := seg.Meta; m != nil && m.Confirmed && m.Approval != "auto" && m.Approval != "assistant" {
		return "", ""
	}
	return SkipNotConfirmed, fileStatus(seg.Meta)
}

// fileStatus is the status a file gives a unit that is not confirmed, in
// the CAT tool's own words where it has any.
func fileStatus(m *parser.SegmentMeta) string {
	const none = "No status"
	if m == nil {
		return none
	}
	if m.Confirmed {
		switch m.Approval {
		case "auto":
			return "Approved automatically"
		case "assistant":
			return "Confirmed by AI assistant"
		}
	}
	status := ""
	switch m.Raw["dialect"] {
	case "memoq":
		status = m.Raw["status"]
	case "sdlxliff":
		// An sdl:seg without conf is Not translated.
		status = cmp.Or(m.Raw["conf"], "Not translated")
	case "phrase":
		status = "Not confirmed"
	case "xliff", "xliff2":
		status = m.Raw["state"]
		if status == "" && m.Raw["approved"] == "no" {
			status = "Not approved"
		}
	}
	return cmp.Or(status, none)
}
