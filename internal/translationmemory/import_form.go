package translationmemory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"

	"openloc/internal/tempfile"
)

// maxImportFields bounds the bytes of an import form's fields next to its
// file, which are held in memory.
const maxImportFields = 10 << 20

// maxImportParts is how many parts an import form may have, its file included.
const maxImportParts = 1000

// importFields are the fields an import form keeps; any other is ignored.
var importFields = []string{"units", "include_locked", "on_conflict", "mapping"}

// errBadImportForm is a request body that is too large, stopped early or is not
// a multipart form.
var errBadImportForm = errors.New("bad import form")

// importForm is an import request: its fields and its file on disk.
type importForm struct {
	fields   url.Values
	fileName string
	upload   *importSpool // nil when the form has no file
}

// readImportForm reads the multipart body as it arrives and writes its first
// `file` part straight to the import spool, so the upload is on disk once.
// Fields may come before or after the file; the first value of each counts, one
// in the URL's query before the form's. The room is taken from the
// request's length (the file's and a few hundred bytes), at most maxFileRoom. On
// an error nothing is left on disk.
func readImportForm(r *http.Request, tenantID int64) (_ importForm, err error) {
	form := importForm{fields: url.Values{}}
	for _, name := range importFields {
		if query := r.URL.Query(); query.Has(name) {
			form.fields.Set(name, query.Get(name))
		}
	}
	defer func() {
		if err != nil {
			form.discard(r.Context())
		}
	}()
	parts, err := r.MultipartReader()
	if err != nil {
		return form, fmt.Errorf("%w: %w", errBadImportForm, err)
	}
	left := int64(maxImportFields)
	for n := 0; ; n++ {
		part, err := parts.NextPart()
		if err == io.EOF {
			return form, nil
		}
		if err != nil {
			return form, fmt.Errorf("%w: %w", errBadImportForm, err)
		}
		if n == maxImportParts {
			return form, fmt.Errorf("%w: it has more than %d parts", errBadImportForm, maxImportParts)
		}
		name := part.FormName()
		switch {
		case part.FileName() == "" && slices.Contains(importFields, name) && !form.fields.Has(name):
			value, err := io.ReadAll(io.LimitReader(part, left+1))
			left -= int64(len(value))
			if err != nil {
				return form, fmt.Errorf("%w: %w", errBadImportForm, err)
			}
			if left < 0 {
				return form, fmt.Errorf("%w: its fields are too large", errBadImportForm)
			}
			form.fields.Set(name, string(value))
		case part.FileName() != "" && name == "file" && form.upload == nil:
			form.fileName = part.FileName()
			form.upload, err = spoolUpload(r.Context(), tenantID, part, r.ContentLength)
			if errors.Is(err, tempfile.ErrSourceRead) {
				return form, fmt.Errorf("%w: %w", errBadImportForm, err)
			}
			if err != nil {
				return form, err
			}
		}
	}
}

func (f importForm) options() (ImportOptions, error) {
	opts, err := ParseImportOptions(f.fields.Get("units"), f.fields.Get("include_locked"), f.fields.Get("on_conflict"))
	if err != nil {
		return ImportOptions{}, err
	}
	opts.Sheet, err = parseSheetMapping(f.fields.Get("mapping"))
	return opts, err
}

func (f importForm) discard(ctx context.Context) {
	if f.upload != nil {
		f.upload.remove(ctx)
	}
}
