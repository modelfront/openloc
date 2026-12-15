// Package enginegolden replays the case files of integrations on the host
// (internal/extension). A case file holds one call: the function, its input
// (pkg/extsdk), the vendor requests the module sends with the fake vendor's
// answers, and the result. The module must send the same requests and give
// the same result. Tests only: the integrations and their case files live in
// the Store repository, whose `make test` runs the replay here (see
// replay_test.go).
package enginegolden

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"openloc/pkg/extsdk"
)

// Update rewrites the recorded parts of each case (the vendor requests and
// the result) from the module: go test ./internal/enginegolden -args -update.
// The input, the vendor's answers and an error's message are hand-written and
// never rewritten.
var Update = flag.Bool("update", false, "rewrite the case files from the modules")

// Case is one case file.
type Case struct {
	// Name is <integration id>/<file name without .json>.
	Name string `json:"-"`
	path string

	Function string `json:"function"`
	// Note says what the case pins, for a reader.
	Note      string          `json:"note,omitempty"`
	Input     json.RawMessage `json:"input"`
	Exchanges []Exchange      `json:"exchanges"`
	// Output is the neutral output (extsdk.TranslateResponse, …); Error is
	// set instead when the function fails.
	Output json.RawMessage `json:"output,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

// Exchange is one vendor request and the fake vendor's answer to it.
type Exchange struct {
	Request  Request  `json:"request"`
	Response Response `json:"response"`
}

// Request is a vendor request as a module writes it: the key is
// extsdk.SecretPlaceholder, header names are lowercase, and the body is JSON
// when it is JSON (BodyText otherwise).
type Request struct {
	Method   string            `json:"method"`
	URL      string            `json:"url"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     json.RawMessage   `json:"body,omitempty"`
	BodyText string            `json:"body_text,omitempty"`
}

// Response is the fake vendor's answer.
type Response struct {
	Status   int               `json:"status"`
	Headers  map[string]string `json:"headers,omitempty"`
	Body     json.RawMessage   `json:"body,omitempty"`
	BodyText string            `json:"body_text,omitempty"`
}

// Error is a failed call: the extsdk error kind and the Retry-After the
// caller gets. Message, when set, is a text the error must contain.
type Error struct {
	Kind              string `json:"kind"`
	RetryAfterSeconds int    `json:"retry_after_seconds,omitempty"`
	Message           string `json:"message,omitempty"`
}

// Load reads every case file in dir (an integration's cases/ folder), sorted
// by name; name is the integration's id. A file that is not complete fails:
// it needs exactly one of output and error, and every exchange a recorded
// request and an answer with a status.
func Load(dir, name string) ([]*Case, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no case files in %s", dir)
	}
	sort.Strings(paths)
	out := make([]*Case, 0, len(paths))
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		c := &Case{path: p, Name: name + "/" + strings.TrimSuffix(filepath.Base(p), ".json")}
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(c); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		if err := c.complete(raw); err != nil {
			return nil, fmt.Errorf("%s: %w", p, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (c *Case) complete(raw []byte) error {
	if c.Function == "" {
		return fmt.Errorf("no function")
	}
	if strings.Contains(string(raw), FakeKey("")) {
		return fmt.Errorf("carries the fake key instead of %s", extsdk.SecretPlaceholder)
	}
	if (len(c.Output) == 0) == (c.Error == nil) {
		return fmt.Errorf("needs exactly one of output and error")
	}
	for i, ex := range c.Exchanges {
		if ex.Request.Method == "" || ex.Request.URL == "" {
			return fmt.Errorf("request %d is not recorded", i+1)
		}
		if ex.Response.Status == 0 {
			return fmt.Errorf("response %d has no status", i+1)
		}
	}
	return nil
}

// SendsKey checks that the recorded requests carry the key placeholder, for
// an integration with a key setting: every request, or with an auth block
// only the first, the token request (the vendor requests carry the access
// token the host got).
func (c *Case) SendsKey(auth bool) error {
	for i, ex := range c.Exchanges {
		if auth && i > 0 {
			break
		}
		raw, err := json.Marshal(ex.Request)
		if err != nil {
			return err
		}
		if !strings.Contains(string(raw), extsdk.SecretPlaceholder) {
			return fmt.Errorf("request %d sends no key", i+1)
		}
	}
	return nil
}

// Save writes the case back to its file.
func (c *Case) Save() error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(c); err != nil {
		return err
	}
	return os.WriteFile(c.path, buf.Bytes(), 0o644)
}

// DecodeInput reads the input into v, refusing unknown fields.
func (c *Case) DecodeInput(v any) error {
	dec := json.NewDecoder(bytes.NewReader(c.Input))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// SetOutput records a successful result and clears any error.
func (c *Case) SetOutput(v any) error {
	raw, err := marshal(v)
	if err != nil {
		return err
	}
	c.Output, c.Error = raw, nil
	return nil
}

// SetError records a failed call and clears any output. The message of the
// recorded error stays: it is hand-written.
func (c *Case) SetError(e Error) {
	e.Message = ""
	if c.Error != nil {
		e.Message = c.Error.Message
	}
	c.Output, c.Error = nil, &e
}

// CheckResult compares a result with the recorded one: got is the output, or
// nil with gotErr set (its Message the whole error text). For complete, the
// text of a reply that did not finish with "stop" is not compared: the text
// of a cut-off or blocked reply is never used, so modules may differ there.
func (c *Case) CheckResult(got any, gotErr *Error) error {
	if gotErr != nil || c.Error != nil {
		if gotErr == nil || c.Error == nil || gotErr.Kind != c.Error.Kind ||
			gotErr.RetryAfterSeconds != c.Error.RetryAfterSeconds ||
			!strings.Contains(gotErr.Message, c.Error.Message) {
			return fmt.Errorf("error: got %s, want %s", show(gotErr), show(c.Error))
		}
		return nil
	}
	raw, err := marshal(got)
	if err != nil {
		return err
	}
	want, have := decodeAny(c.Output), decodeAny(raw)
	if c.Function == extsdk.FuncComplete {
		dropCutText(want)
		dropCutText(have)
	}
	if !reflect.DeepEqual(want, have) {
		return fmt.Errorf("output:\n got %s\nwant %s", raw, c.Output)
	}
	return nil
}

func dropCutText(v any) {
	m, ok := v.(map[string]any)
	if ok && m["finish"] != extsdk.FinishStop {
		delete(m, "text")
	}
}

func show(e *Error) string {
	if e == nil {
		return "none"
	}
	return fmt.Sprintf("%+v", *e)
}

// marshal is JSON without HTML escaping, so tags in texts stay readable.
func marshal(v any) (json.RawMessage, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

// decodeAny decodes JSON for a semantic comparison; numbers stay exact.
func decodeAny(raw []byte) any {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return string(raw)
	}
	return v
}

// JSONEqual reports whether a and b are the same JSON value.
func JSONEqual(a, b []byte) bool {
	if len(bytes.TrimSpace(a)) == 0 || len(bytes.TrimSpace(b)) == 0 {
		return len(bytes.TrimSpace(a)) == len(bytes.TrimSpace(b))
	}
	return reflect.DeepEqual(decodeAny(a), decodeAny(b))
}
