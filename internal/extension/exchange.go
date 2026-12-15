package extension

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"openloc/pkg/extsdk"
)

const (
	// exchangeStepTimeout bounds <name>_request and <name>_response: they do
	// no network work.
	exchangeStepTimeout = 10 * time.Second
	// maxExchangeTimeout is the most the vendor request of an exchange may
	// take, whatever the caller's deadline.
	maxExchangeTimeout = 5 * time.Minute
	// maxStateBytes caps the state <name>_request hands to <name>_response.
	maxStateBytes = 256 << 10
)

// errNoHTTPInExchange is what http_request answers inside an exchange
// function: the host sends the one vendor request itself.
const errNoHTTPInExchange = "http_request is not available in an exchange function"

// Exchange runs the exchange c.Function (translate, complete): the module's
// <name>_request builds the vendor request, the host sends it with every
// check of http_request, and <name>_response reads the answer into out. No
// sandbox is held while the vendor answers. Both steps run on a reused
// sandbox of c.TenantID's set for the integration. The vendor request runs
// under ctx's deadline, at most maxExchangeTimeout.
func (rt *Runtime) Exchange(ctx context.Context, c Call, out any) error {
	if c.TenantID == 0 {
		return errors.New("an exchange needs the calling organization")
	}
	if err := rt.mayRun(ctx, c); err != nil {
		return err
	}
	entry, err := rt.acquire(ctx, c)
	if err != nil {
		return err
	}
	defer rt.release(entry)
	env, err := newCallEnv(c, rt.client(c, true), rt.rec, rt.limiterFor(c))
	if err != nil {
		return err
	}
	if c.Manifest.Auth != nil {
		tok, err := rt.accessToken(ctx, c, env)
		if err != nil {
			return err
		}
		env.clientSecret, env.token = c.Token, tok
	}
	key := setKey{rt: rt, tenant: c.TenantID, extID: c.Manifest.ID}

	var req extsdk.ExchangeRequest
	if err := rt.step(ctx, key, entry, c, extsdk.RequestFunc(c.Function), c.Input, &req, env); err != nil {
		return err
	}
	if len(req.State) > maxStateBytes {
		return &CallError{hostText: true, Msg: fmt.Sprintf("%s returned a state larger than %d KB", extsdk.RequestFunc(c.Function), maxStateBytes>>10), Kind: extsdk.ErrorProvider}
	}

	vctx, cancel := context.WithTimeout(ctx, rt.exchangeTimeout)
	resp := env.do(vctx, req.Request)
	hostMaximum := vctx.Err() != nil
	cancel()
	if resp.Error != "" {
		if ctx.Err() != nil {
			return fmt.Errorf("extension %s: %s: %w", c.Manifest.ID, c.Function, ctx.Err())
		}
		// A vendor still silent at the host maximum is unreachable, like one
		// that refused the connection.
		ce := &CallError{hostText: true, Msg: resp.Error, VendorUnreachable: env.unreachable || hostMaximum}
		if !ce.VendorUnreachable {
			ce.Kind = extsdk.ErrorProvider // the host refused the request
		}
		return ce
	}
	err = rt.step(ctx, key, entry, c, extsdk.ResponseFunc(c.Function),
		extsdk.ExchangeResponse{State: req.State, Response: resp}, out, env)
	var ce *CallError
	if errors.As(err, &ce) && c.Manifest.Auth != nil && env.lastStatus == http.StatusUnauthorized {
		rt.forgetToken(c) // revoked before it expired: the next call asks for a new one
		ce.TokenRefused = true
	}
	return err
}

// step runs one exchange function on a sandbox of key's set. ctx carries no
// call state, so the function cannot reach http_request.
func (rt *Runtime) step(ctx context.Context, key setKey, entry *cacheEntry, c Call, fn string, in, out any, env *callEnv) error {
	input, err := json.Marshal(in)
	if err != nil {
		return fmt.Errorf("encode %s input: %w", fn, err)
	}
	sb, err := rt.sandboxes.acquire(ctx, key, entry)
	if err != nil {
		return fmt.Errorf("extension %s: wait for a sandbox: %w", c.Manifest.ID, err)
	}
	sctx, cancel := context.WithTimeout(ctx, rt.stepTimeout)
	defer cancel()
	healthy := false
	defer func() { rt.sandboxes.release(key, sb, healthy) }()
	if !sb.plugin.FunctionExists(fn) {
		healthy = true
		return fmt.Errorf("%w: %s", ErrNoFunction, fn)
	}
	rc, output, err := sb.plugin.CallWithContext(sctx, fn, input)
	if sctx.Err() != nil {
		return fmt.Errorf("extension %s: %s timed out: %w", c.Manifest.ID, fn, sctx.Err())
	}
	if err != nil || rc != 0 {
		// A function that returned an error is a normal answer; one that
		// crashed leaves the sandbox in an unknown state.
		healthy = err != nil && !isTrap(err)
		msg := "failed"
		if err != nil {
			msg = err.Error()
		}
		ce := moduleError(env.redact(msg), env.lastStatus)
		logModuleError(sctx, c, ce)
		return ce
	}
	healthy = true
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(output, out); err != nil {
		return &CallError{hostText: true, Msg: fmt.Sprintf("%s returned invalid JSON: %v", fn, err), Kind: extsdk.ErrorProvider}
	}
	return nil
}

// isTrap reports whether err is the module crashing (a panic, a wasm trap),
// not an error it returned.
func isTrap(err error) bool {
	var exit interface{ ExitCode() uint32 }
	return errors.As(err, &exit) || strings.HasPrefix(err.Error(), "wasm error")
}

// moduleError turns a module's error text into a CallError: its own kind
// when it returned an extsdk.Error, else the kind of the vendor's status.
func moduleError(msg string, status int) *CallError {
	if e, ok := extsdk.DecodeError(msg); ok {
		return &CallError{Msg: e.Message, Kind: e.Kind, Code: e.Code, VendorStatus: status,
			RetryAfter: time.Duration(e.RetryAfterSeconds) * time.Second}
	}
	return &CallError{Msg: msg, Kind: errorKind(status), VendorStatus: status}
}

// errorKind is the kind of a plain module error by the vendor's status.
func errorKind(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return extsdk.ErrorAuth
	case http.StatusTooManyRequests:
		return extsdk.ErrorRateLimit
	}
	return extsdk.ErrorProvider
}
