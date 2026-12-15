package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	methodListen = "subscriptions/listen"
	// listenProtocol is the first protocol version with subscriptions/listen.
	listenProtocol = "2026-07-28"
	// maxBody is the SDK's own body limit (Handler sets no other), so every
	// body the SDK would serve is one GuardListen reads whole.
	maxBody = sdk.DefaultMaxRequestBodyBytes
)

// IsListenRequest reports whether r opens a subscriptions/listen stream, which
// the SDK holds open until the request context ends. Behind GuardListen the
// header is enough: the SDK rejects a 2026-07-28 request whose Mcp-Method
// header does not match its body.
func IsListenRequest(r *http.Request) bool {
	return r.Header.Get("Mcp-Method") == methodListen
}

// GuardListen refuses a subscriptions/listen call sent in a batch or without
// Mcp-Protocol-Version 2026-07-28 or later. The SDK serves those too, but
// checks their Mcp-Method header or ties their stream to the request only for
// a lone 2026-07-28 call, so the stream would stay open through shutdown.
func GuardListen(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.Body != nil {
			body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			if err != nil {
				http.Error(w, "could not read the request body", http.StatusBadRequest)
				return
			}
			if len(body) > maxBody {
				http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			listen, batch, ok := listenCall(body)
			if !ok {
				http.Error(w, unreadableBody, http.StatusBadRequest)
				return
			}
			if listen && (batch || r.Header.Get("Mcp-Protocol-Version") < listenProtocol) {
				http.Error(w, "subscriptions/listen must be sent alone, with Mcp-Protocol-Version "+listenProtocol+" or later", http.StatusBadRequest)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		next.ServeHTTP(w, r)
	})
}

// unreadableBody answers a body GuardListen cannot decode. The SDK's decoder
// reads some bodies Go's does not (nesting past 10000 levels), so the guard
// refuses them rather than pass on a listen call it could not see.
const unreadableBody = "the request body is not JSON this server reads"

// listenCall reports whether a JSON-RPC body, one call or a batch, calls
// subscriptions/listen, whether it is a batch, and whether it decoded. It
// reads the body as the SDK does: only the first JSON value, and the "method"
// key by its exact case.
func listenCall(body []byte) (listen, batch, ok bool) {
	var first json.RawMessage
	if json.NewDecoder(bytes.NewReader(body)).Decode(&first) != nil {
		return false, false, false
	}
	if len(first) > 0 && first[0] == '[' {
		var calls []json.RawMessage
		if json.Unmarshal(first, &calls) != nil {
			return false, true, false
		}
		for _, c := range calls {
			if callsListen(c) {
				return true, true, true
			}
		}
		return false, true, true
	}
	return callsListen(first), false, true
}

func callsListen(call json.RawMessage) bool {
	var fields map[string]json.RawMessage
	var method string
	return json.Unmarshal(call, &fields) == nil &&
		json.Unmarshal(fields["method"], &method) == nil && method == methodListen
}
