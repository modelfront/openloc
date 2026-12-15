package tmsearch

import (
	"errors"
	"net/http"

	"openloc/internal/logging"
)

// UnavailableMessage is what a user sees when a fuzzy TM lookup cannot run.
const UnavailableMessage = "Translation memory search is unavailable. Try again later."

// UnavailableError is a fuzzy TM lookup that could not run: Elasticsearch is
// unreachable, the index is still being built, or the queue of TM changes did
// not drain in time. It is never answered as "no matches". A 503 for the API;
// the pipeline fails the job with Error's text.
type UnavailableError struct {
	Cause error // nil: no search is configured
}

func (e *UnavailableError) Error() string     { return UnavailableMessage }
func (e *UnavailableError) Unwrap() error     { return e.Cause }
func (e *UnavailableError) StatusCode() int   { return http.StatusServiceUnavailable }
func (e *UnavailableError) ErrorCode() string { return "tm_search_unavailable" }

// LogMessage implements logging.LogSafe: the cause, rendered safely.
func (e *UnavailableError) LogMessage() string {
	if e.Cause == nil {
		return "tm search unavailable: not configured"
	}
	return "tm search unavailable: " + logging.SafeErrorMessage(e.Cause)
}

// Unavailable wraps cause as an UnavailableError, once.
func Unavailable(cause error) error {
	var ue *UnavailableError
	if errors.As(cause, &ue) {
		return cause
	}
	return &UnavailableError{Cause: cause}
}

// IsUnavailable reports whether err is, or wraps, an UnavailableError.
func IsUnavailable(err error) bool {
	var ue *UnavailableError
	return errors.As(err, &ue)
}

// errNotReady: the alias names no index yet, because the first backfill is
// still running.
var errNotReady = errors.New("the index is being built")
