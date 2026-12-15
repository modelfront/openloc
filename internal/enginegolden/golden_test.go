package enginegolden

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

// The fake vendor catches a request that differs from the golden one, and
// one more request than the file holds.
func TestVendor_ChecksRequests(t *testing.T) {
	defer func(u bool) { *Update = u }(*Update)
	*Update = false
	c := &Case{Exchanges: []Exchange{{
		Request: Request{Method: "POST", URL: "https://api.example.com/v1/x?b=2&a=1",
			Headers: map[string]string{"authorization": "Bearer " + extsdk.SecretPlaceholder},
			Body:    []byte(`{"a": 1, "b": [1, 2]}`)},
		Response: Response{Status: 200, Body: []byte(`{}`)},
	}}}
	send := func(v *Vendor, url, body string) {
		t.Helper()
		req, err := http.NewRequest("POST", url, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+FakeKey(""))
		req.Header.Set("User-Agent", "dropped")
		resp, err := v.Client().Do(req)
		if err == nil {
			resp.Body.Close()
		}
	}

	same := NewVendor(c, FakeKey(""))
	send(same, "https://api.example.com/v1/x?a=1&b=2", `{"b":[1,2],"a":1}`)
	if err := same.Check(); err != nil {
		t.Errorf("an equal request (query and keys reordered) failed: %v", err)
	}

	other := NewVendor(c, FakeKey(""))
	send(other, "https://api.example.com/v1/x?a=1&b=2", `{"a":1,"b":[2,1]}`)
	send(other, "https://api.example.com/v1/x", `{}`)
	err := other.Check()
	if err == nil || !strings.Contains(err.Error(), "request 1 differs") || !strings.Contains(err.Error(), "request 2 is not in the golden file") {
		t.Errorf("Check() = %v, want both differences", err)
	}
}

// Requests an engine sends at the same time arrive in any order: each one
// gets the exchange with its own URL, and its own answer.
func TestVendor_AnswersByURL(t *testing.T) {
	defer func(u bool) { *Update = u }(*Update)
	*Update = false
	c := &Case{Exchanges: []Exchange{
		{Request: Request{Method: "GET", URL: "https://api.example.com/a"}, Response: Response{Status: 200, BodyText: "a"}},
		{Request: Request{Method: "GET", URL: "https://api.example.com/b"}, Response: Response{Status: 200, BodyText: "b"}},
	}}
	v := NewVendor(c, FakeKey(""))
	for _, path := range []string{"b", "a"} {
		resp, err := v.Client().Get("https://api.example.com/" + path)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != path {
			t.Errorf("GET /%s answered %q, want %q", path, body, path)
		}
	}
	if err := v.Check(); err != nil {
		t.Errorf("requests in the other order failed: %v", err)
	}

	// A changed query still gets the answer of its own path, and is reported.
	changed := NewVendor(c, FakeKey(""))
	resp, err := changed.Client().Get("https://api.example.com/b?page=2")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "b" {
		t.Errorf("GET /b?page=2 answered %q, want the answer of /b", body)
	}
	if err := changed.Check(); err == nil || !strings.Contains(err.Error(), "request 2 differs") {
		t.Errorf("Check() = %v, want the changed query reported against exchange 2", err)
	}
}

// A complete reply cut off or blocked compares without its text; a stopped
// one with it.
func TestCheckResult_CompleteText(t *testing.T) {
	c := &Case{Function: extsdk.FuncComplete, Output: []byte(`{"text":"","finish":"length","usage":{"input":1,"output":2}}`)}
	if err := c.CheckResult(extsdk.CompleteResponse{Text: "cut", Finish: "length", Usage: extsdk.Usage{Input: 1, Output: 2}}, nil); err != nil {
		t.Errorf("cut-off text compared: %v", err)
	}
	c.Output = []byte(`{"text":"Hallo","finish":"stop","usage":{"input":1,"output":2}}`)
	if err := c.CheckResult(extsdk.CompleteResponse{Text: "Hello", Finish: "stop", Usage: extsdk.Usage{Input: 1, Output: 2}}, nil); err == nil {
		t.Error("a different answer text passed")
	}
}

// Load refuses a case file that is not complete.
func TestLoad_RefusesIncomplete(t *testing.T) {
	req := `{"method":"GET","url":"https://api.example.com/x","headers":{"authorization":"Bearer {{secret.token}}"}}`
	for name, body := range map[string]string{
		"no function":         `{"input":{},"exchanges":[],"output":{}}`,
		"the fake key":        `{"function":"languages","input":{"key":"` + FakeKey("") + `"},"exchanges":[],"output":{}}`,
		"no output, no error": `{"function":"languages","input":{},"exchanges":[]}`,
		"output and error":    `{"function":"languages","input":{},"exchanges":[],"output":{},"error":{"kind":"refused"}}`,
		"unrecorded request":  `{"function":"languages","input":{},"exchanges":[{"request":{},"response":{"status":200}}],"output":{}}`,
		"response, no status": `{"function":"languages","input":{},"exchanges":[{"request":` + req + `,"response":{}}],"output":{}}`,
		"an unknown field":    `{"function":"languages","input":{},"exchanges":[],"output":{},"extra":1}`,
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "c.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(dir, "x"); err == nil {
			t.Errorf("%s: loaded", name)
		}
	}
	dir := t.TempDir()
	good := `{"function":"languages","input":{},"exchanges":[{"request":` + req + `,"response":{"status":200}}],"output":{}}`
	if err := os.WriteFile(filepath.Join(dir, "c.json"), []byte(good), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir, "x"); err != nil {
		t.Errorf("a complete file: %v", err)
	}
}

// An error must contain the recorded message; -update keeps the
// hand-written one.
func TestCheckResult_ErrorMessage(t *testing.T) {
	c := &Case{Error: &Error{Kind: "refused", Message: "the key was rejected"}}
	if err := c.CheckResult(nil, &Error{Kind: "refused", Message: "vendor: the key was rejected (401)"}); err != nil {
		t.Errorf("a message that contains the recorded one: %v", err)
	}
	if err := c.CheckResult(nil, &Error{Kind: "refused", Message: "quota used up"}); err == nil {
		t.Error("another message passed")
	}
	c.SetError(Error{Kind: "refused", Message: "vendor: something else"})
	if c.Error.Message != "the key was rejected" {
		t.Errorf("SetError message = %q, want the recorded one", c.Error.Message)
	}
}

// With a key setting, every request carries the key; with an auth block,
// the token request does.
func TestSendsKey(t *testing.T) {
	keyed := Exchange{Request: Request{Method: "GET", URL: "https://api.example.com/x", Headers: map[string]string{"authorization": "Bearer " + extsdk.SecretPlaceholder}}}
	bare := Exchange{Request: Request{Method: "GET", URL: "https://api.example.com/y"}}
	if err := (&Case{Exchanges: []Exchange{keyed, bare}}).SendsKey(false); err == nil || !strings.Contains(err.Error(), "request 2 sends no key") {
		t.Errorf("a request without the key: %v", err)
	}
	if err := (&Case{Exchanges: []Exchange{keyed, bare}}).SendsKey(true); err != nil {
		t.Errorf("with auth, the token request carries it: %v", err)
	}
	if err := (&Case{Exchanges: []Exchange{bare}}).SendsKey(true); err == nil {
		t.Error("with auth, a token request without the key passed")
	}
}
