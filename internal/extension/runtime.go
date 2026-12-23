package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero"
	"golang.org/x/time/rate"

	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/netguard"
	"openloc/pkg/extsdk"
)

const (
	// callTimeout bounds one exported-function call, HTTP included.
	callTimeout = 2 * time.Minute
	// memoryPages caps guest memory (64 KiB pages → 256 MiB).
	memoryPages = 4096
	// cacheSize is how many compiled modules stay in memory.
	cacheSize = 32
)

// testCompilationCache, when set, holds machine code compiled from module
// bytes for every Runtime in the process (ShareCompiledCodeInTests).
var testCompilationCache wazero.CompilationCache

// ShareCompiledCodeInTests makes every Runtime in this process reuse the
// machine code already compiled from the same module bytes, so a test that
// builds its own Runtime does not compile the module again. Test binaries
// only, called from TestMain before any test runs: code in that cache stays
// in memory until the process exits, so cacheSize no longer frees anything,
// which a server must not do. The server never calls it and compiles per
// Runtime.
func ShareCompiledCodeInTests() {
	testCompilationCache = wazero.NewCompilationCache()
}

// CallError is an error the extension itself returned, as opposed to a
// failure of the host. Its message is the extension's own text.
type CallError struct {
	Msg string
	// VendorStatus is the HTTP status of the last vendor response before the
	// error, 0 when the vendor did not answer.
	VendorStatus int
	// VendorUnreachable is a vendor request that got no answer at all, which
	// tells an outage from the extension refusing before it asked the vendor.
	VendorUnreachable bool
	// TokenRefused is a vendor 401 on a manifest with auth: the access token
	// was dropped, so a retry gets a new one.
	TokenRefused bool
	// WrongAddress is a token request to the address the user set that
	// found no token server there (a 404 or 405, a redirect, an answer with
	// no token): the address is wrong, not the client ID or secret.
	WrongAddress bool
	// Kind is one of extsdk's error kinds: the module's own, or else taken
	// from VendorStatus (errorKind). Empty when the vendor was unreachable or
	// the host failed before the module answered.
	Kind string
	// RetryAfter is the wait the module passed on from the vendor, 0 if none.
	RetryAfter time.Duration
	// Code is the vendor's error code the module passed on, "" if none.
	Code string
	// cachedToken says the refused token came from the cache, so a new one
	// may work: Invoke tries once more.
	cachedToken bool
	// hostText says Msg is the host's own wording (a refusal, a trap, a
	// broken answer), which logs keep; a module's text can quote the vendor.
	hostText bool
}

func (e *CallError) Error() string { return e.Msg }

var _ logging.LogSafe = (*CallError)(nil)

// LogMessage implements logging.LogSafe. A module's Msg can quote the
// vendor's answer, which can echo the request, so a log gets only the
// classification; the host's own Msg is kept.
func (e *CallError) LogMessage() string {
	msg := fmt.Sprintf("integration error (kind %q, vendor status %d", e.Kind, e.VendorStatus)
	if e.Code != "" {
		msg += ", code " + e.Code
	}
	if e.VendorUnreachable {
		msg += ", vendor unreachable"
	}
	msg += ")"
	if e.hostText {
		msg += ": " + e.Msg
	}
	return msg
}

// ErrNoFunction means the module does not export the called function.
var ErrNoFunction = errors.New("the integration does not export this function")

// Runtime compiles and runs extension modules. Safe for concurrent use.
type Runtime struct {
	httpClient *http.Client
	rec        llmdebug.Recorder

	mu    sync.Mutex
	cache map[moduleKey]*cacheEntry
	tick  uint64
	// limiters pace vendor requests per extension, key and rate, so calls
	// running at once share the manifest's requests_per_second.
	limiters map[string]*rate.Limiter
	// tokens are access tokens of extensions with manifest auth, by tokenKey.
	tokens TokenCache[string]

	// sandboxes holds the reused sandboxes and the process-wide limit.
	sandboxes *Sandboxes
	// exchangeClient sends the vendor request of an exchange: httpClient
	// without its 30s limit, since the caller's deadline holds.
	exchangeClient *http.Client
	// deploymentClient and deploymentExchangeClient are the same for a call
	// to a deployment address (Call.Deployment): they reach internal
	// addresses, since the server's operator, not an admin, set the address.
	deploymentClient, deploymentExchangeClient *http.Client
	// stepTimeout bounds <name>_request and <name>_response; exchangeTimeout
	// is the most the vendor request of an exchange may take.
	stepTimeout, exchangeTimeout time.Duration
	// storeGate lets integrations from the Store run (WithStoreGate).
	storeGate StoreGate
}

// moduleKey names one compiled module: its digest, and whether its output
// goes to the log.
type moduleKey struct {
	sha     string
	capture bool
}

type cacheEntry struct {
	// extID names the module in the log of its output.
	extID string
	// capture sends the module's stdout and stderr to the log.
	capture  bool
	once     sync.Once
	compiled *extism.CompiledPlugin
	err      error
	used     uint64
	// refs counts running calls; an evicted entry is closed when it reaches 0.
	refs    int
	evicted bool
}

// NewRuntime returns a runtime. httpClient may be nil: the default client
// has a 30s timeout and refuses non-public addresses, since an admin sets the
// endpoint; a deployment address gets the same client without that guard. A
// given httpClient serves every call. rec may be nil (no debug capture).
func NewRuntime(httpClient *http.Client, rec llmdebug.Recorder) *Runtime {
	deploymentClient := httpClient
	if httpClient == nil {
		httpClient = &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{DialContext: netguard.DialContext(10 * time.Second), ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second},
		}
		deploymentClient = &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{ForceAttemptHTTP2: true, TLSHandshakeTimeout: 10 * time.Second},
		}
	}
	return &Runtime{httpClient: httpClient, rec: rec, cache: map[moduleKey]*cacheEntry{}, limiters: map[string]*rate.Limiter{},
		sandboxes: DefaultSandboxes, exchangeClient: withoutTimeout(httpClient), stepTimeout: exchangeStepTimeout, exchangeTimeout: maxExchangeTimeout,
		deploymentClient: deploymentClient, deploymentExchangeClient: withoutTimeout(deploymentClient)}
}

// withoutTimeout is c with no overall time limit, for an exchange: the
// caller's deadline holds.
func withoutTimeout(c *http.Client) *http.Client {
	out := *c
	out.Timeout = 0
	return &out
}

// client is the client for c's vendor requests: exchange picks the one
// without a time limit. A custom integration in dev mode may reach internal
// addresses, like a deployment address.
func (rt *Runtime) client(c Call, exchange bool) *http.Client {
	internal := c.Deployment || c.devMode()
	switch {
	case internal && exchange:
		return rt.deploymentExchangeClient
	case internal:
		return rt.deploymentClient
	case exchange:
		return rt.exchangeClient
	}
	return rt.httpClient
}

// WithSandboxes makes rt use limits of its own in place of DefaultSandboxes.
// Returns rt for chaining.
func (rt *Runtime) WithSandboxes(s *Sandboxes) *Runtime {
	rt.sandboxes = s
	return rt
}

// Call is one invocation of an extension function.
type Call struct {
	// TenantID is the calling organization. An exchange runs on that
	// organization's sandboxes only.
	TenantID int64
	// Store: the integration came from the Store (Installed.Store), so the
	// runtime's StoreGate must let it run.
	Store bool
	// Custom: an uploaded integration (Installed.Custom), which dev mode
	// applies to (CustomSettings).
	Custom   bool
	Manifest extsdk.Manifest
	// Wasm loads the module; it is called only when the module with this
	// SHA256 is not compiled yet.
	Wasm     func(context.Context) ([]byte, error)
	SHA256   string
	Function string
	// Token fills extsdk.SecretPlaceholder. It never enters guest memory.
	Token string
	// LicenseKey fills extsdk.LicenseKeyPlaceholder ("" when none is saved).
	// It never enters guest memory either.
	LicenseKey string
	// ClientID goes with Token to the token server when the manifest has
	// auth; it is the connection's config value for auth.client_id_field.
	ClientID string
	// Tokens, when set, gives the access token for {{secret.token}} in place
	// of manifest auth: the connection was made by signing in.
	Tokens  TokenSource
	BaseURL string
	// Deployment marks BaseURL as the deployment's address
	// (extsdk.SourceDeployment): it may be http and internal. Only a
	// pre-installed integration's call sets it.
	Deployment bool
	Input      any
	// Log is what the caller knows for the LLM log entry of each vendor
	// request: kind, provider, model, prompt parts, segments, retry. The host
	// adds the request and the answer. A zero Log logs an extension call.
	Log llmdebug.Entry
}

// Invoke runs c and decodes the JSON output into out (nil to ignore it).
// A cached access token the vendor refuses (a session that expired before
// the cache said) is dropped and the call runs once more with a new one;
// a new token the vendor refuses is a real refusal.
func (rt *Runtime) Invoke(ctx context.Context, c Call, out any) error {
	err := rt.invoke(ctx, c, out, false)
	var ce *CallError
	if errors.As(err, &ce) && ce.TokenRefused && ce.cachedToken {
		return rt.invoke(ctx, c, out, true)
	}
	return err
}

func (rt *Runtime) invoke(ctx context.Context, c Call, out any, renew bool) error {
	if err := rt.mayRun(ctx, c); err != nil {
		return err
	}
	entry, err := rt.acquire(ctx, c)
	if err != nil {
		return err
	}
	defer rt.release(entry)
	input, err := json.Marshal(c.Input)
	if err != nil {
		return fmt.Errorf("encode %s input: %w", c.Function, err)
	}
	env, err := newCallEnv(c, rt.client(c, false), rt.rec, rt.limiterFor(c))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	cached := false
	switch {
	case c.Tokens != nil:
		tok, err := c.Tokens.Token(ctx, renew)
		if err != nil {
			return err
		}
		env.token, cached = tok, !renew
	case c.Manifest.Auth != nil:
		tok, fromCache, err := rt.accessTokenCached(ctx, c, env)
		if err != nil {
			return err
		}
		env.clientSecret, env.token, cached = c.Token, tok, fromCache
	}
	ctx = withCallEnv(ctx, env)

	if err := rt.sandboxes.acquireOne(ctx); err != nil {
		return fmt.Errorf("extension %s: wait for a sandbox: %w", c.Manifest.ID, err)
	}
	defer rt.sandboxes.releaseOne()
	sb, err := rt.newSandbox(ctx, entry)
	if err != nil {
		return fmt.Errorf("start integration %s: %w", c.Manifest.ID, err)
	}
	defer sb.close()
	plugin := sb.plugin
	if !plugin.FunctionExists(c.Function) {
		return fmt.Errorf("%w: %s", ErrNoFunction, c.Function)
	}
	rc, output, err := plugin.CallWithContext(ctx, c.Function, input)
	if ctx.Err() != nil {
		return fmt.Errorf("integration %s: %s timed out: %w", c.Manifest.ID, c.Function, ctx.Err())
	}
	if err != nil || rc != 0 {
		msg := "failed"
		if err != nil {
			msg = err.Error()
		}
		tokenRefused := (c.Manifest.Auth != nil || c.Tokens != nil) && env.lastStatus == http.StatusUnauthorized
		if tokenRefused && c.Tokens == nil {
			rt.forgetToken(c) // revoked before it expired: the next call asks for a new one
		}
		ce := moduleError(env.redact(msg), env.lastStatus)
		ce.VendorUnreachable, ce.TokenRefused, ce.cachedToken = env.unreachable, tokenRefused, tokenRefused && cached
		ce.hostText = err != nil && isTrap(err)
		logModuleError(ctx, c, ce)
		if ce.VendorUnreachable {
			ce.Kind = ""
		}
		return ce
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(output, out); err != nil {
		return &CallError{hostText: true, Msg: fmt.Sprintf("%s returned invalid JSON: %v", c.Function, err)}
	}
	return nil
}

// limiterFor returns the limiter shared by every call of c's extension with
// c's key, or of its signed-in connection, at the manifest's
// requests_per_second; nil when it sets none. The key is held only as a hash.
func (rt *Runtime) limiterFor(c Call) *rate.Limiter {
	rps := c.Manifest.Limits.RequestsPerSecond
	if rps <= 0 {
		return nil
	}
	owner := "key\x00" + c.Token
	if c.Tokens != nil {
		owner = "sign-in\x00" + c.Tokens.LimitKey()
	}
	sum := sha256.Sum256([]byte(owner))
	key := c.Manifest.ID + "\x00" + hex.EncodeToString(sum[:]) + "\x00" + strconv.Itoa(rps)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	l, ok := rt.limiters[key]
	if !ok {
		l = rate.NewLimiter(rate.Limit(rps), 1)
		rt.limiters[key] = l
	}
	return l
}

// acquire returns c's compiled module, compiling it once, and holds it until
// release.
func (rt *Runtime) acquire(ctx context.Context, c Call) (*cacheEntry, error) {
	if c.SHA256 == "" {
		return nil, errors.New("integration module has no digest")
	}
	key := moduleKey{sha: c.SHA256, capture: c.devMode()}
	load := c.Wasm
	rt.mu.Lock()
	rt.tick++
	e, ok := rt.cache[key]
	if !ok {
		e = &cacheEntry{used: rt.tick, extID: c.Manifest.ID, capture: key.capture}
		rt.cache[key] = e
		rt.evictLocked()
	}
	e.used = rt.tick
	e.refs++
	rt.mu.Unlock()

	e.once.Do(func() {
		wasm, err := load(ctx)
		if err != nil {
			e.err = err
			return
		}
		manifest := extism.Manifest{
			Wasm:    []extism.Wasm{extism.WasmData{Data: wasm, Hash: key.sha}},
			Memory:  &extism.ManifestMemory{MaxPages: memoryPages, MaxHttpResponseBytes: 0, MaxVarBytes: 1 << 20},
			Timeout: uint64(callTimeout.Milliseconds()),
		}
		// Compilation is detached from the request: the result is shared.
		config := extism.PluginConfig{EnableWasi: true}
		if testCompilationCache != nil {
			config.RuntimeConfig = wazero.NewRuntimeConfig().WithCompilationCache(testCompilationCache)
		}
		e.compiled, e.err = extism.NewCompiledPlugin(context.Background(), manifest,
			config, []extism.HostFunction{httpHostFunction()})
	})
	if e.err != nil {
		rt.mu.Lock()
		if rt.cache[key] == e {
			delete(rt.cache, key)
		}
		e.refs--
		rt.mu.Unlock()
		return nil, fmt.Errorf("load integration module: %w", e.err)
	}
	return e, nil
}

// hold takes one more reference on e, for a sandbox started from it.
func (rt *Runtime) hold(e *cacheEntry) {
	rt.mu.Lock()
	e.refs++
	rt.mu.Unlock()
}

func (rt *Runtime) release(e *cacheEntry) {
	rt.mu.Lock()
	e.refs--
	closeNow := e.evicted && e.refs == 0
	rt.mu.Unlock()
	if closeNow && e.compiled != nil {
		_ = e.compiled.Close(context.Background()) // best effort: frees compiled code
	}
}

// evictLocked drops the least recently used module past cacheSize. A module
// in use is closed by the last release.
func (rt *Runtime) evictLocked() {
	if len(rt.cache) <= cacheSize {
		return
	}
	var oldest moduleKey
	var min uint64
	found := false
	for k, e := range rt.cache {
		if !found || e.used < min {
			oldest, min, found = k, e.used, true
		}
	}
	e := rt.cache[oldest]
	delete(rt.cache, oldest)
	e.evicted = true
	if e.refs == 0 && e.compiled != nil {
		_ = e.compiled.Close(context.Background()) // best effort: frees compiled code
	}
}
