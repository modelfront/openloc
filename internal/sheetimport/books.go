package sheetimport

import (
	"context"
	"time"

	"openloc/internal/limiter"
	"openloc/internal/parser"
)

// maxRequestBooks is how many workbooks the server unpacks at once for the
// short reads inside requests: the TM and glossary previews and the check of
// a TM upload. An unpacked 50 MB workbook can take several times its size in
// memory. Imports, which write while they read, take no place (see
// WithImportRows), so a long import never holds one a preview waits for.
const maxRequestBooks = 2

// requestBooks waits 20 s for a place, as a parse does for its budget, then
// gives parser.ErrBusy, which the handlers answer with 503.
var requestBooks = limiter.New(maxRequestBooks, 0, 20*time.Second, parser.ErrBusy)

// withBook runs fn on the workbook in content. A short request read
// (limited) first takes a place in requestBooks; an import takes none.
func withBook(ctx context.Context, limited bool, content []byte, op string, fn func(parser.XLSXBook) error) error {
	if limited {
		release, err := requestBooks.Acquire(ctx, 0, 1)
		if err != nil {
			return err
		}
		defer release()
	}
	return parser.WithXLSXBook(ctx, content, op, fn)
}
