package enginegolden

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"

	"openloc/pkg/extsdk"
)

// FakeKey is the key a replay gives the engine; it reaches the golden files
// as extsdk.SecretPlaceholder. hint is the input's context.key_hint: the
// fake key ends with it, as a real key does.
func FakeKey(hint string) string {
	return "golden-test-key" + hint
}

// droppedHeaders carry no meaning for the vendor contract.
var droppedHeaders = map[string]bool{
	"user-agent": true, "content-length": true, "accept-encoding": true,
}

// Vendor is a fake vendor as an http.RoundTripper: it answers each request
// with the case's exchange for that request (pick). Without -update it checks each request against the
// golden one; with -update it records the requests instead. The request's
// host is never dialled, so the URL keeps the real vendor host.
type Vendor struct {
	c   *Case
	key string

	mu   sync.Mutex
	next int    // requests seen
	used []bool // exchanges answered, by index
	errs []string
}

// NewVendor returns the fake vendor of c; key is the key the engine was given.
func NewVendor(c *Case, key string) *Vendor {
	return &Vendor{c: c, key: key}
}

// Client is an http.Client that reaches only v.
func (v *Vendor) Client() *http.Client {
	return &http.Client{Transport: v}
}

func (v *Vendor) RoundTrip(r *http.Request) (*http.Response, error) {
	got, err := v.capture(r)
	if err != nil {
		return nil, err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	n := v.next
	v.next++
	i := v.pick(got)
	if i < 0 {
		v.errs = append(v.errs, fmt.Sprintf("request %d is not in the golden file: %s %s", n+1, got.Method, got.URL))
		return nil, fmt.Errorf("golden vendor: unexpected request %d", n+1)
	}
	v.used[i] = true
	ex := &v.c.Exchanges[i]
	if *Update {
		ex.Request = got
	} else if diff := diffRequest(ex.Request, got); diff != "" {
		v.errs = append(v.errs, fmt.Sprintf("request %d differs: %s", i+1, diff))
	}
	return response(r, ex.Response), nil
}

// pick is the exchange that answers got, so requests an engine sends at the
// same time may arrive in any order: the first unused one with the same
// method and URL; else with the same method and URL without its query; else
// the first unused one. A request that is not an exact match has its
// differences reported (or, with -update, recorded). -1 when every exchange
// is used. A parallel case whose path changes needs its request URLs fixed
// by hand before -update, or a request may record next to another's answer.
func (v *Vendor) pick(got Request) int {
	if v.used == nil {
		v.used = make([]bool, len(v.c.Exchanges))
	}
	path := func(u string) string { p, _, _ := strings.Cut(u, "?"); return p }
	exact, samePath, first := -1, -1, -1
	for i, ex := range v.c.Exchanges {
		if v.used[i] {
			continue
		}
		if first < 0 {
			first = i
		}
		if ex.Request.Method != got.Method {
			continue
		}
		if NormalizeURL(ex.Request.URL) == got.URL {
			exact = i
			break
		}
		if samePath < 0 && path(ex.Request.URL) == path(got.URL) {
			samePath = i
		}
	}
	switch {
	case exact >= 0:
		return exact
	case samePath >= 0:
		return samePath
	}
	return first
}

// Check reports every difference seen, and exchanges the engine never asked
// for. With -update it drops those exchanges instead.
func (v *Vendor) Check() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.next < len(v.c.Exchanges) {
		if *Update {
			kept := v.c.Exchanges[:0]
			for i, ex := range v.c.Exchanges {
				if i < len(v.used) && v.used[i] {
					kept = append(kept, ex)
				}
			}
			v.c.Exchanges = kept
		} else {
			v.errs = append(v.errs, fmt.Sprintf("sent %d requests, the golden file has %d", v.next, len(v.c.Exchanges)))
		}
	}
	if len(v.errs) == 0 {
		return nil
	}
	return fmt.Errorf("%s", strings.Join(v.errs, "\n"))
}

// capture turns a request into its golden form.
func (v *Vendor) capture(r *http.Request) (Request, error) {
	out := Request{Method: r.Method, URL: v.secret(NormalizeURL(r.URL.String()))}
	for name, vals := range r.Header {
		name = strings.ToLower(name)
		if droppedHeaders[name] || len(vals) == 0 {
			continue
		}
		if out.Headers == nil {
			out.Headers = map[string]string{}
		}
		out.Headers[name] = v.secret(strings.Join(vals, ", "))
	}
	if r.Body != nil {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return Request{}, err
		}
		body := v.secret(string(raw))
		if json.Valid([]byte(body)) {
			out.Body = compact([]byte(body))
		} else {
			out.BodyText = body
		}
	}
	return out, nil
}

func (v *Vendor) secret(s string) string {
	return strings.ReplaceAll(s, v.key, extsdk.SecretPlaceholder)
}

// compact stores a captured body as one JSON value; Save indents it.
func compact(raw []byte) json.RawMessage {
	var buf bytes.Buffer
	if err := json.Compact(&buf, raw); err != nil {
		return raw
	}
	return buf.Bytes()
}

func diffRequest(want, got Request) string {
	var d []string
	if want.Method != got.Method {
		d = append(d, fmt.Sprintf("method %s, want %s", got.Method, want.Method))
	}
	if NormalizeURL(want.URL) != got.URL {
		d = append(d, fmt.Sprintf("url %s, want %s", got.URL, want.URL))
	}
	if !equalHeaders(want.Headers, got.Headers) {
		d = append(d, fmt.Sprintf("headers %v, want %v", got.Headers, want.Headers))
	}
	if want.BodyText != got.BodyText || !JSONEqual(want.Body, got.Body) {
		d = append(d, fmt.Sprintf("body %s%s, want %s%s", got.Body, got.BodyText, want.Body, want.BodyText))
	}
	return strings.Join(d, "; ")
}

func equalHeaders(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// NormalizeURL sorts the query parameters, leaving each one as written.
func NormalizeURL(u string) string {
	base, query, ok := strings.Cut(u, "?")
	if !ok || query == "" {
		return base
	}
	parts := strings.Split(query, "&")
	sort.Strings(parts)
	return base + "?" + strings.Join(parts, "&")
}

func response(r *http.Request, g Response) *http.Response {
	body := []byte(g.BodyText)
	if len(g.Body) > 0 {
		body = g.Body
	}
	h := http.Header{}
	for k, v := range g.Headers {
		h.Set(k, v)
	}
	return &http.Response{
		Status:        fmt.Sprintf("%d %s", g.Status, http.StatusText(g.Status)),
		StatusCode:    g.Status,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        h,
		Body:          io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       r,
	}
}
