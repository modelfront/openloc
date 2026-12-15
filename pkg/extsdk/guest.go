//go:build wasip1

package extsdk

import (
	"encoding/json"
	"errors"

	"github.com/extism/go-pdk"
)

//go:wasmimport extism:host/user http_request
func hostHTTPRequest(offset uint64) uint64

// HTTP sends req through the host. Put SecretPlaceholder where the API token
// belongs; the host fills it in.
func HTTP(req HTTPRequest) (HTTPResponse, error) {
	var resp HTTPResponse
	mem, err := pdk.AllocateJSON(req)
	if err != nil {
		return resp, err
	}
	defer mem.Free()
	out := pdk.FindMemory(hostHTTPRequest(mem.Offset()))
	defer out.Free()
	if err := json.Unmarshal(out.ReadBytes(), &resp); err != nil {
		return resp, err
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

// Handle reads the JSON input into In, runs fn and writes its result as the
// JSON output. It returns the status code for a //go:wasmexport function. An
// *Error from fn reaches the host with its kind.
func Handle[In, Out any](fn func(In) (Out, error)) int32 {
	var in In
	if err := pdk.InputJSON(&in); err != nil {
		pdk.SetError(err)
		return 1
	}
	out, err := fn(in)
	if err != nil {
		setError(err)
		return 1
	}
	if err := pdk.OutputJSON(out); err != nil {
		pdk.SetError(err)
		return 1
	}
	return 0
}

// HandleRequest is Handle for <name>_request: fn returns the vendor request
// and a state, which the host passes to <name>_response.
func HandleRequest[In, State any](fn func(In) (HTTPRequest, State, error)) int32 {
	return Handle(func(in In) (ExchangeRequest, error) {
		req, state, err := fn(in)
		if err != nil {
			return ExchangeRequest{}, err
		}
		raw, err := json.Marshal(state)
		if err != nil {
			return ExchangeRequest{}, err
		}
		return ExchangeRequest{Request: req, State: raw}, nil
	})
}

// HandleResponse is Handle for <name>_response: fn gets the state
// <name>_request returned and the vendor's answer.
func HandleResponse[State, Out any](fn func(State, HTTPResponse) (Out, error)) int32 {
	return Handle(func(in ExchangeResponse) (Out, error) {
		var state State
		if len(in.State) > 0 {
			if err := json.Unmarshal(in.State, &state); err != nil {
				var zero Out
				return zero, err
			}
		}
		return fn(state, in.Response)
	})
}

func setError(err error) {
	var e *Error
	if errors.As(err, &e) {
		pdk.SetErrorString(EncodeError(e))
		return
	}
	pdk.SetError(err)
}
