// Package tracker makes this server a client of the issue tracker, a
// separate service: the report form, the embedded issue pages, the
// assistant's issue tools, the reporter's notifications and the membership
// changes the tracker must know. Every call carries the Store instance
// key; a server without store access has no tracker. The wire contract is
// pkg/trackerapi.
package tracker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"openloc/pkg/trackerapi"
)

// Error is the tracker's refusal of a call. Message is the tracker's own text,
// safe to show; it never echoes the request.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return fmt.Sprintf("tracker: %s (%d)", e.Code, e.Status) }

// LogMessage keeps the code and status only.
func (e *Error) LogMessage() string { return e.Error() }

// Refused reports a refusal of the instance key: the store no longer allows
// this server, or the key ran out.
func (e *Error) Refused() bool {
	switch e.Code {
	case trackerapi.ErrKeyMissing, trackerapi.ErrKeyInvalid, trackerapi.ErrKeyExpired, trackerapi.ErrRevoked:
		return e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden
	case trackerapi.ErrNotConfigured:
		// The tracker takes no instance call yet: off until a sync succeeds.
		return e.Status == http.StatusServiceUnavailable
	}
	return false
}

// Timeouts of one call: an upload carries up to 10 files of 25 MB.
const (
	callTimeout   = 15 * time.Second
	uploadTimeout = 3 * time.Minute
	// maxResponse caps a JSON answer; an issue with its conversation is far
	// smaller.
	maxResponse = 8 << 20
)

// errUnreachable marks a call the tracker never answered.
var errUnreachable = errors.New("no answer")

// retryDelays are the waits before the second and third try of a call that
// is safe to repeat.
var retryDelays = []time.Duration{200 * time.Millisecond, time.Second}

// Client calls the tracker's instance API.
type Client struct {
	baseURL string
	http    *http.Client
}

// NewClient returns a client for the tracker at baseURL ("" for none).
func NewClient(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{}}
}

// request is one call. body, when set, is re-created for each try by
// newBody; a multipart upload passes a single-use body and retry false.
type request struct {
	method, path string
	query        url.Values
	key          string
	actor        *trackerapi.Actor
	contentType  string
	newBody      func() (io.Reader, error)
	timeout      time.Duration
	retry        bool
}

// do sends req and decodes a 2xx JSON answer into out (nil: none). A non-2xx
// answer is an *Error.
func (c *Client) do(ctx context.Context, req request, out any) error {
	var err error
	for attempt := 0; ; attempt++ {
		err = c.once(ctx, req, out)
		if !req.retry || attempt == len(retryDelays) || !retryable(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(retryDelays[attempt]):
		}
	}
}

// retryable: the tracker did not answer, or answered that it is busy.
func retryable(err error) bool {
	var te *Error
	if errors.As(err, &te) {
		return te.Status == http.StatusBadGateway || te.Status == http.StatusServiceUnavailable ||
			te.Status == http.StatusGatewayTimeout
	}
	return errors.Is(err, errUnreachable) && !errors.Is(err, context.Canceled)
}

func (c *Client) once(ctx context.Context, req request, out any) error {
	timeout := req.timeout
	if timeout == 0 {
		timeout = callTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var body io.Reader
	if req.newBody != nil {
		b, err := req.newBody()
		if err != nil {
			return err
		}
		body = b
	}
	u := c.baseURL + trackerapi.Prefix + req.path
	if len(req.query) > 0 {
		u += "?" + req.query.Encode()
	}
	hr, err := http.NewRequestWithContext(ctx, req.method, u, body)
	if err != nil {
		return fmt.Errorf("tracker %s %s: build request", req.method, req.path)
	}
	hr.Header.Set("Authorization", "Bearer "+req.key)
	hr.Header.Set("Accept", "application/json")
	if req.contentType != "" {
		hr.Header.Set("Content-Type", req.contentType)
	}
	if req.actor != nil {
		enc, err := req.actor.Encode()
		if err != nil {
			return fmt.Errorf("tracker actor: %w", err)
		}
		hr.Header.Set(trackerapi.ActorHeader, enc)
	}
	resp, err := c.http.Do(hr)
	if err != nil {
		// The URL's query may carry a user's search text: name the path only.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("tracker %s %s: %w: %w", req.method, req.path, errUnreachable, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return fmt.Errorf("tracker %s %s: read: %w: %w", req.method, req.path, errUnreachable, err)
	}
	if resp.StatusCode/100 != 2 {
		var eb trackerapi.ErrorBody
		if json.Unmarshal(data, &eb) != nil || eb.Error.Message == "" {
			eb.Error.Code, eb.Error.Message = "unexpected", "The issue tracker could not take this request. Try again later."
		}
		return &Error{Status: resp.StatusCode, Code: eb.Error.Code, Message: eb.Error.Message}
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("tracker %s %s: decode: %w", req.method, req.path, err)
	}
	return nil
}

// jsonBody is a request body of v, the same bytes on every try.
func jsonBody(v any) (func() (io.Reader, error), error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return func() (io.Reader, error) { return bytes.NewReader(b), nil }, nil
}
