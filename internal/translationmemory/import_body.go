package translationmemory

import (
	"errors"
	"io"
	"net/http"
	"time"

	"openloc/internal/logging"
)

// An upload holds room while it arrives, so its client has uploadStepTime for
// every uploadStepBytes, about 70 KiB/s; one that stalls or is slower loses the
// connection. Variables so a test can lower them.
var (
	uploadStepBytes int64 = 8 << 20
	uploadStepTime        = 2 * time.Minute
)

// timedBody is a request body whose client has to keep sending. net/http ends
// the deadline once the body is read, so it does not cut off the work after it.
type timedBody struct {
	io.ReadCloser
	r    *http.Request
	conn *http.ResponseController
	step int64 // bytes read since the deadline was set
}

// newTimedBody is r's body under a read deadline that runs from now.
func newTimedBody(w http.ResponseWriter, r *http.Request) *timedBody {
	b := &timedBody{ReadCloser: r.Body, r: r, conn: http.NewResponseController(w)}
	b.setDeadline(time.Now().Add(uploadStepTime))
	return b
}

func (b *timedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if b.step += int64(n); err == nil && b.step >= uploadStepBytes {
		b.step = 0
		b.setDeadline(time.Now().Add(uploadStepTime))
	}
	return n, err
}

// setDeadline does nothing on a writer that cannot take a deadline (a test
// recorder).
func (b *timedBody) setDeadline(t time.Time) {
	if err := b.conn.SetReadDeadline(t); err != nil && !errors.Is(err, http.ErrNotSupported) {
		logging.Warn(b.r.Context(), err, "TM import upload deadline not set", "tm-import-deadline-failed")
	}
}
