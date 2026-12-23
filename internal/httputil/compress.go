package httputil

import (
	"fmt"
	"net/http"
	"time"

	"github.com/CAFxX/httpcompression"
	"github.com/CAFxX/httpcompression/contrib/klauspost/gzip"
	"github.com/CAFxX/httpcompression/contrib/klauspost/zstd"
	kzstd "github.com/klauspost/compress/zstd"
)

// compressMinSize is the smallest body worth compressing; below it the
// encoding overhead outweighs the saving.
const compressMinSize = 1024

// compressTypes are the only content types compressed. Event streams are not
// in the list, so live updates are never held back by a compressor; already
// compressed downloads (DOCX, ZIP, images) are not either. WebAssembly is: the
// word segmenter's module is mostly dictionary data and shrinks by over a quarter.
var compressTypes = []string{
	"application/json",
	"application/javascript",
	"application/wasm",
	"application/xml",
	"image/svg+xml",
	"text/css",
	"text/csv",
	"text/html",
	"text/javascript",
	"text/markdown",
	"text/plain",
	"text/xml",
}

// Compress returns middleware that compresses text responses with zstd or
// gzip, whichever the client accepts, preferring zstd. Its settings are
// constants, so an error is a programming mistake and panics at startup.
func Compress() func(http.Handler) http.Handler {
	mw, err := newCompress()
	if err != nil {
		panic(err)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(conn http.ResponseWriter, r *http.Request) {
			mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				next.ServeHTTP(&compressedWriter{ResponseWriter: w, conn: http.NewResponseController(conn)}, r)
			})).ServeHTTP(conn, r)
		})
	}
}

// compressedWriter is the writer the compressor hands on, with the read deadline
// of the connection under it. The compressor's own writer hides the one it
// wraps, so without this http.ResponseController cannot set it. It takes no
// write deadline either, so the send limit of project downloads does not apply
// to a client that accepts compressed answers.
type compressedWriter struct {
	http.ResponseWriter
	conn *http.ResponseController
}

func (w *compressedWriter) SetReadDeadline(t time.Time) error { return w.conn.SetReadDeadline(t) }

// Unwrap gives http.ResponseController the rest of what the writer under it can
// do.
func (w *compressedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressedWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func newCompress() (func(http.Handler) http.Handler, error) {
	gz, err := gzip.New(gzip.Options{Level: gzip.DefaultCompression})
	if err != nil {
		return nil, fmt.Errorf("gzip compressor: %w", err)
	}
	// Browsers refuse zstd frames whose window is larger than 8 MB.
	zs, err := zstd.New(kzstd.WithEncoderLevel(kzstd.SpeedDefault), kzstd.WithWindowSize(8<<20))
	if err != nil {
		return nil, fmt.Errorf("zstd compressor: %w", err)
	}
	return httpcompression.Adapter(
		httpcompression.Compressor(zstd.Encoding, 1, zs),
		httpcompression.Compressor(gzip.Encoding, 0, gz),
		httpcompression.Prefer(httpcompression.PreferServer),
		httpcompression.MinSize(compressMinSize),
		httpcompression.ContentTypes(compressTypes, false),
	)
}
