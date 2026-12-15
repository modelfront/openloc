package extension

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	extism "github.com/extism/go-sdk"
	"golang.org/x/time/rate"

	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/netguard"
	"openloc/pkg/extsdk"
)

const (
	maxRequestBody  = 8 << 20
	maxResponseBody = 8 << 20
	// maxRequestsPerCall stops a looping extension.
	maxRequestsPerCall = 1000
	maxRedirects       = 5
)

// secretPrefix starts every placeholder; none may appear in a host.
const secretPrefix = "{{secret."

// callEnv is the per-call state the http_request host function reads from
// the call context.
type callEnv struct {
	extID string
	token string
	// license fills extsdk.LicenseKeyPlaceholder; "" when none is saved.
	license string
	// clientSecret is the saved secret when the manifest has auth: token is
	// then the access token, and the secret is only ever redacted.
	clientSecret string
	hosts        map[string]bool
	// deploymentHost is the host of a deployment address
	// (extsdk.SourceDeployment), which may also be reached over http.
	deploymentHost string
	// dev allows plain http to every listed host (CustomSettings.DevMode).
	dev      bool
	client   *http.Client
	rec      llmdebug.Recorder
	limiter  *rate.Limiter
	requests int
	// lastStatus is the status of the last vendor response, 0 before one
	// and after a request that got no answer.
	lastStatus int
	// unreachable is a vendor request that got no answer since the last one
	// that did.
	unreachable bool
	// log is the caller's part of each LLM log entry (Call.Log).
	log llmdebug.Entry
}

type callEnvKey struct{}

func withCallEnv(ctx context.Context, env *callEnv) context.Context {
	return context.WithValue(ctx, callEnvKey{}, env)
}

// newCallEnv builds the call state. limiter paces the vendor requests (nil:
// no limit); the Runtime shares it between calls of one extension and key.
func newCallEnv(c Call, client *http.Client, rec llmdebug.Recorder, limiter *rate.Limiter) (*callEnv, error) {
	env := &callEnv{extID: c.Manifest.ID, token: c.Token, license: c.LicenseKey, hosts: map[string]bool{}, client: client, rec: rec, limiter: limiter, log: c.Log,
		dev: c.devMode()}
	for _, h := range c.Manifest.AllowedHosts {
		if h != BaseURLHost {
			env.hosts[h] = true
			continue
		}
		if c.BaseURL == "" {
			continue
		}
		if c.Deployment {
			u, err := deploymentURL(c.BaseURL)
			if err != nil {
				return nil, fmt.Errorf("deployment address: %w", err)
			}
			env.deploymentHost = strings.ToLower(u.Host)
			continue
		}
		u, err := endpointURL(c.BaseURL, env.dev)
		if err != nil {
			return nil, fmt.Errorf("endpoint: %w", err)
		}
		env.hosts[strings.ToLower(u.Host)] = true
	}
	return env, nil
}

// deploymentURL parses a deployment address: absolute http or https.
func deploymentURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, errors.New("must be an absolute http or https URL")
	}
	return u, nil
}

// endpointURL parses a connection's endpoint: https, or http too in dev
// mode.
func endpointURL(raw string, dev bool) (*url.URL, error) {
	if dev {
		u, err := deploymentURL(raw)
		if err != nil {
			return nil, fmt.Errorf("%q %w", raw, err)
		}
		return u, nil
	}
	return httpsURL(raw)
}

// allowed reports whether u may be called: https (or http in dev mode), and
// its host (with port when the entry has one) is listed; or the deployment
// address's host, over http or https.
func (env *callEnv) allowed(u *url.URL) bool {
	if u.User != nil {
		return false
	}
	host := strings.ToLower(u.Host)
	if env.deploymentHost != "" && host == env.deploymentHost && (u.Scheme == "http" || u.Scheme == "https") {
		return true
	}
	if u.Scheme != "https" && !(env.dev && u.Scheme == "http") {
		return false
	}
	return env.hosts[host] || env.hosts[strings.ToLower(u.Hostname())] && u.Port() == ""
}

// secret is one placeholder and the value the host puts in its place.
type secret struct{ placeholder, value string }

// secrets are the values the host fills in; the module only ever sees the
// placeholders.
func (env *callEnv) secrets() []secret {
	return []secret{
		{extsdk.SecretPlaceholder, env.token},
		{extsdk.LicenseKeyPlaceholder, env.license},
	}
}

// fill replaces every placeholder in s; escape URL-encodes the values.
func (env *callEnv) fill(s string, escape bool) string {
	for _, sec := range env.secrets() {
		v := sec.value
		if escape {
			v = url.QueryEscape(v)
		}
		s = strings.ReplaceAll(s, sec.placeholder, v)
	}
	return s
}

// hidden are the values no text leaving the host may contain.
func (env *callEnv) hidden() []string {
	out := []string{env.clientSecret}
	for _, sec := range env.secrets() {
		out = append(out, sec.value)
	}
	return out
}

// redactBytes is redact for a response body.
func (env *callEnv) redactBytes(b []byte) []byte {
	if len(b) == 0 {
		return b
	}
	for _, v := range env.hidden() {
		if v == "" {
			continue
		}
		b = bytes.ReplaceAll(b, []byte(v), []byte("REDACTED"))
		b = bytes.ReplaceAll(b, []byte(url.QueryEscape(v)), []byte("REDACTED"))
	}
	return b
}

// redact removes the secrets from text that leaves the host function.
func (env *callEnv) redact(s string) string {
	for _, v := range env.hidden() {
		if v == "" {
			continue
		}
		s = strings.ReplaceAll(s, v, "REDACTED")
		s = strings.ReplaceAll(s, url.QueryEscape(v), "REDACTED")
	}
	return s
}

func httpHostFunction() extism.HostFunction {
	return extism.NewHostFunctionWithStack(extsdk.HostFunction,
		func(ctx context.Context, p *extism.CurrentPlugin, stack []uint64) {
			resp := handleHTTP(ctx, p, stack[0])
			out, err := json.Marshal(resp)
			if err != nil {
				out = []byte(`{"error":"encode response"}`)
			}
			offset, err := p.WriteBytes(out)
			if err != nil {
				panic(err) // guest memory is exhausted; aborts the call
			}
			stack[0] = offset
		},
		[]extism.ValueType{extism.ValueTypePTR}, []extism.ValueType{extism.ValueTypePTR})
}

func handleHTTP(ctx context.Context, p *extism.CurrentPlugin, offset uint64) extsdk.HTTPResponse {
	env, ok := ctx.Value(callEnvKey{}).(*callEnv)
	if !ok {
		return extsdk.HTTPResponse{Error: errNoHTTPInExchange}
	}
	raw, err := p.ReadBytes(offset)
	if err != nil {
		return extsdk.HTTPResponse{Error: "read request"}
	}
	var req extsdk.HTTPRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return extsdk.HTTPResponse{Error: "invalid request: " + err.Error()}
	}
	return env.do(ctx, req)
}

// do sends req and returns the response with the secrets removed from every
// field, so a vendor that echoes a key cannot hand it to the module.
func (env *callEnv) do(ctx context.Context, req extsdk.HTTPRequest) extsdk.HTTPResponse {
	resp := env.send(ctx, req)
	resp.Error = env.redact(resp.Error)
	resp.Body = env.redactBytes(resp.Body)
	for k, v := range resp.Headers {
		resp.Headers[k] = env.redact(v)
	}
	return resp
}

// send checks the host on the URL as the module wrote it, then fills in the
// token and the license key. A placeholder may only sit in the path, query,
// headers or body: in the host or user info it would turn the host check
// into a way to read the key. The debug record keeps the placeholders, so no
// secret is ever captured.
func (env *callEnv) send(ctx context.Context, req extsdk.HTTPRequest) extsdk.HTTPResponse {
	env.requests++
	if env.requests > maxRequestsPerCall {
		return extsdk.HTTPResponse{Error: "too many requests in one call"}
	}
	if len(req.Body) > maxRequestBody {
		return extsdk.HTTPResponse{Error: "request body is too large"}
	}
	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodPut &&
		method != http.MethodPatch && method != http.MethodDelete {
		return extsdk.HTTPResponse{Error: "method " + method + " is not allowed"}
	}
	written, err := url.Parse(req.URL)
	if err != nil {
		return extsdk.HTTPResponse{Error: "invalid url"}
	}
	if strings.Contains(written.Host, secretPrefix) || written.User != nil {
		return extsdk.HTTPResponse{Error: "the token may only be used in the url path or query"}
	}
	if !env.allowed(written) {
		return extsdk.HTTPResponse{Error: fmt.Sprintf("host %s is not in allowed_hosts", written.Host)}
	}
	u, err := url.Parse(env.fill(req.URL, true))
	if err != nil || u.Host != written.Host {
		return extsdk.HTTPResponse{Error: "invalid url"}
	}
	if env.limiter != nil {
		if err := env.limiter.Wait(ctx); err != nil {
			return extsdk.HTTPResponse{Error: "cancelled"}
		}
	}
	body := []byte(env.fill(string(req.Body), false))
	hreq, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return extsdk.HTTPResponse{Error: "invalid request"}
	}
	for k, v := range req.Headers {
		hreq.Header.Set(k, env.fill(v, false))
	}

	start := time.Now()
	resp, err := env.httpClient().Do(hreq)
	if err != nil {
		env.lastStatus, env.unreachable = 0, ctx.Err() == nil
		msg := env.connectionError(ctx, err)
		env.record(ctx, method, req, 0, nil, msg, time.Since(start))
		return extsdk.HTTPResponse{Error: msg}
	}
	defer resp.Body.Close()
	env.lastStatus, env.unreachable = resp.StatusCode, false
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBody+1))
	if err != nil {
		msg := env.connectionError(ctx, err)
		env.record(ctx, method, req, resp.StatusCode, nil, msg, time.Since(start))
		return extsdk.HTTPResponse{Error: msg}
	}
	if len(respBody) > maxResponseBody {
		return extsdk.HTTPResponse{Error: "response is too large"}
	}
	env.record(ctx, method, req, resp.StatusCode, respBody, "", time.Since(start))
	headers := make(map[string]string, len(resp.Header))
	for k := range resp.Header {
		headers[k] = resp.Header.Get(k)
	}
	return extsdk.HTTPResponse{Status: resp.StatusCode, Headers: headers, Body: respBody}
}

// connectionError is the text a module gets for a failed request. A
// network error names the addresses the host resolved and its own, which a
// module must not learn: it gets fixed text, and the server log keeps the
// real error.
func (env *callEnv) connectionError(ctx context.Context, err error) string {
	hidden := hideAddress(err)
	if hidden != err {
		logging.Warn(ctx, errors.New(env.redact(err.Error())), "integration vendor connection failed", "extension-connection-failed",
			logging.Label("extension_id", env.extID))
	}
	return env.redact(hidden.Error())
}

// hideAddress replaces a network error's text with fixed text.
func hideAddress(err error) error {
	var op *net.OpError
	if !errors.As(err, &op) {
		return err
	}
	text := "connection failed"
	switch {
	case errors.Is(err, netguard.ErrNotAllowed):
		text = "address not allowed"
	case op.Op == "dial":
		text = "could not connect"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return &url.Error{Op: ue.Op, URL: ue.URL, Err: errors.New(text)}
	}
	return errors.New(text)
}

// httpClient is the runtime's client with redirects held to allowed_hosts,
// so an allowed host cannot forward the call anywhere else.
func (env *callEnv) httpClient() *http.Client {
	c := *env.client
	c.CheckRedirect = func(r *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if !env.allowed(r.URL) {
			return fmt.Errorf("redirect to host %s is not in allowed_hosts", r.URL.Host)
		}
		return nil
	}
	return &c
}

func (env *callEnv) record(ctx context.Context, method string, req extsdk.HTTPRequest, status int, respBody []byte, errMsg string, d time.Duration) {
	if env.rec == nil {
		return
	}
	e := env.log
	if e.Kind == "" {
		e.Kind, e.Provider = llmdebug.KindExtension, Provider(env.extID)
	}
	e.URL, e.Status, e.DurationMs, e.Error = method+" "+req.URL, status, d.Milliseconds(), errMsg
	e.RequestBody, e.ResponseBody = string(req.Body), env.redact(string(respBody))
	env.rec.Record(ctx, e)
}
