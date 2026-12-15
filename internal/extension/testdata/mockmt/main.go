//go:build wasip1

// Command mockmt is a test machine translation extension. It sends the texts
// to {base_url}/translate with the bearer token and returns the server's
// answer. The first text of a translate_request can trigger a test hook:
//
//	LEAK?    the request body carries "seen", the first text of the previous
//	         translate_request in this sandbox (empty on a fresh one)
//	GROW:<n> keeps n MiB allocated in a package global, then builds the request
//	CRASH    panics
//	SPIN     loops forever
//	HTTP     calls extsdk.HTTP and returns its error text as a plain error
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"openloc/pkg/extsdk"
)

func main() {}

// lastFirst is the first text of the previous translate_request; kept is
// memory GROW holds on to.
var (
	lastFirst string
	kept      [][]byte
)

//go:wasmexport translate_request
func translateRequest() int32 { return extsdk.HandleRequest(buildTranslate) }

//go:wasmexport translate_response
func translateResponse() int32 { return extsdk.HandleResponse(readTranslate) }

//go:wasmexport languages
func languages() int32 { return extsdk.Handle(listLanguages) }

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

type translateBody struct {
	Texts   []string       `json:"texts"`
	Source  string         `json:"source"`
	Target  string         `json:"target"`
	Format  string         `json:"format"`
	Options map[string]any `json:"options,omitempty"`
	Seen    *string        `json:"seen,omitempty"`
}

type translateState struct {
	N int `json:"n"`
}

func buildTranslate(in extsdk.TranslateRequest) (extsdk.HTTPRequest, translateState, error) {
	first := ""
	if len(in.Texts) > 0 {
		first = in.Texts[0]
	}
	prev := lastFirst
	lastFirst = first
	body := translateBody{
		Texts: in.Texts, Source: in.Context.SourceLang, Target: in.Context.TargetLang,
		Format: in.Format, Options: in.Context.Options,
	}
	switch {
	case first == "LEAK?":
		body.Seen = &prev
	case strings.HasPrefix(first, "GROW:"):
		n, err := strconv.Atoi(strings.TrimPrefix(first, "GROW:"))
		if err != nil || n < 0 {
			return extsdk.HTTPRequest{}, translateState{}, errors.New("bad GROW")
		}
		for i := 0; i < n; i++ {
			b := make([]byte, 1<<20)
			for j := range b {
				b[j] = 1 // touch every page so the memory really grows
			}
			kept = append(kept, b)
		}
	case first == "CRASH":
		panic("mockmt crash")
	case first == "SPIN":
		for {
		}
	case first == "HTTP":
		_, err := extsdk.HTTP(extsdk.HTTPRequest{Method: "GET", URL: in.Context.Settings[extsdk.SettingBaseURL] + "/x"})
		if err == nil {
			return extsdk.HTTPRequest{}, translateState{}, errors.New("http call was allowed")
		}
		return extsdk.HTTPRequest{}, translateState{}, err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return extsdk.HTTPRequest{}, translateState{}, err
	}
	return extsdk.HTTPRequest{
		Method:  "POST",
		URL:     in.Context.Settings[extsdk.SettingBaseURL] + "/translate",
		Headers: map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + extsdk.SecretPlaceholder},
		Body:    raw,
	}, translateState{N: len(in.Texts)}, nil
}

func readTranslate(_ translateState, resp extsdk.HTTPResponse) (extsdk.TranslateResponse, error) {
	var out extsdk.TranslateResponse
	switch resp.Status {
	case 200:
		return out, json.Unmarshal(resp.Body, &out)
	case 401, 403:
		return out, &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "the key was rejected"}
	case 429:
		secs, _ := strconv.Atoi(header(resp.Headers, "Retry-After"))
		return out, &extsdk.Error{Kind: extsdk.ErrorRateLimit, Message: "rate limited", RetryAfterSeconds: secs}
	case 418:
		return out, errors.New("teapot")
	}
	return out, fmt.Errorf("status %d", resp.Status)
}

// header reads a response header, ignoring case.
func header(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

func listLanguages(in extsdk.LanguagesRequest) (extsdk.LanguagesResponse, error) {
	var out extsdk.LanguagesResponse
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method:  "GET",
		URL:     in.Context.Settings[extsdk.SettingBaseURL] + "/languages",
		Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder, "X-Key-Hint": in.Context.KeyHint},
	})
	if err != nil {
		return out, err
	}
	if resp.Status != 200 {
		return out, fmt.Errorf("languages: status %d", resp.Status)
	}
	return out, json.Unmarshal(resp.Body, &out)
}

func runCheckKey(in extsdk.CheckKeyRequest) (struct{}, error) {
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method:  "GET",
		URL:     in.Context.Settings[extsdk.SettingBaseURL] + "/check",
		Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder, "X-Key-Hint": in.Context.KeyHint},
	})
	if err != nil {
		return struct{}{}, err
	}
	if resp.Status != 200 {
		return struct{}{}, &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "the key was rejected"}
	}
	return struct{}{}, nil
}
