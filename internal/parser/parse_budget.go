package parser

import (
	"context"
	"net/http"
	"time"

	"openloc/internal/limiter"
)

// The XML and HTML parsers build a tree of the whole file and then its
// segments. A text-heavy XML file peaks at about 40 times its size in heap
// (a 43 MB file at 1.7 GB), so the bytes of these files being read at once
// are capped per process. A file larger than the budget takes all of it and
// runs alone.
const parseBudgetBytes = 24 << 20

// parseShareBytes is the most one tenant reads at once, unless it reads
// nothing else: a tenant's one file may be larger, and runs alone for that
// tenant, so its second large file waits behind other tenants' reads.
const parseShareBytes = parseBudgetBytes / 2

// parseBudget waits up to 20 s for room before ErrBusy.
var parseBudget = limiter.New(parseBudgetBytes, parseShareBytes, 20*time.Second, ErrBusy)

// busyError is ErrBusy. It carries its HTTP status and code, so a handler's
// error writer answers 503 with the message.
type busyError struct{}

func (busyError) Error() string {
	return "Too many large files are being read right now. Try again in a moment."
}
func (busyError) StatusCode() int   { return http.StatusServiceUnavailable }
func (busyError) ErrorCode() string { return "parser_busy" }

// ErrBusy is a read that found no room in the budget in time. Reading the
// file again later can work: an upload answers 503, a background task retries.
var ErrBusy error = busyError{}

// Admit waits for room for tenantID to read size bytes with p and returns the
// release. Parsers that do not build a tree of the whole file pass at once. A
// caller whose context ends while waiting gets its context's error. Tenant 0
// has no per-tenant share.
func Admit(ctx context.Context, p Parser, size int, tenantID int64) (release func(), err error) {
	if !buildsTree(p) {
		return func() {}, nil
	}
	return parseBudget.Acquire(ctx, tenantID, int64(size))
}

// ParseContext is p.Parse(content) once Admit lets tenantID in.
func ParseContext(ctx context.Context, p Parser, content []byte, tenantID int64) ([]Segment, error) {
	release, err := Admit(ctx, p, len(content), tenantID)
	if err != nil {
		return nil, err
	}
	defer release()
	return p.Parse(content)
}

// buildsTree reports whether p reads a whole-file tree: the XML and HTML
// parsers (SVG among them), bare, splitting sentences or reading tag
// patterns.
func buildsTree(p Parser) bool {
	switch v := p.(type) {
	case sentenceSegmenter:
		return buildsTree(v.inner)
	case patternTagger:
		return buildsTree(v.inner)
	case langPatternTagger:
		return buildsTree(v.inner)
	case XML, HTML, SVG, Flare:
		return true
	}
	return false
}
