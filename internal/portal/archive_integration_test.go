package portal_test

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// Download all gives one zip with every finished language of the requests
// asked for, the owner's only.
func TestIntegrationPortalArchive(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("First.", []string{"fr", "de"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	first := decodeRequest(t, rec).ID
	rec = f.upload("Second.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	second := decodeRequest(t, rec).ID

	rec = f.asReq("GET", path("/api/portal/requests/archive?ids=%d", first), nil)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := errorCode(t, rec); code != "not_ready" {
		t.Fatalf("before the run: code %q, want not_ready", code)
	}

	f.run()
	rec = f.asReq("GET", path("/api/portal/requests/archive?ids=%d,%d", first, second), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := unzip(t, rec.Body.Bytes())
	want := map[string]string{"[FR] First.": "", "[DE] First.": "", "[FR] Second.": ""}
	if len(got) != len(want) {
		t.Fatalf("zip has %d entries %v, want 3", len(got), got)
	}
	for name, body := range got {
		if _, ok := want[strings.TrimSpace(body)]; !ok {
			t.Errorf("entry %s = %q, not one of the translations", name, body)
		}
	}

	// Another customer, in this org or another, asking for the owner's
	// request gets 404.
	if rec := f.as(f.req2, "requester", "GET", path("/api/portal/requests/archive?ids=%d", first), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("another customer: %d, want 404", rec.Code)
	}
	if rec := f.as(f.otherReq, "requester", "GET", path("/api/portal/requests/archive?ids=%d", first), nil); rec.Code != http.StatusNotFound {
		t.Fatalf("a customer of another org: %d, want 404", rec.Code)
	}
	for _, q := range []string{"", "ids=", "ids=x", "ids=0"} {
		if rec := f.asReq("GET", "/api/portal/requests/archive?"+q, nil); rec.Code != http.StatusBadRequest {
			t.Errorf("?%s: %d, want 400", q, rec.Code)
		}
	}
	many := make([]string, 21)
	for i := range many {
		many[i] = itoa(first)
	}
	if rec := f.asReq("GET", "/api/portal/requests/archive?ids="+strings.Join(many, ","), nil); rec.Code != http.StatusOK {
		t.Errorf("the same id 21 times counts once: %d", rec.Code)
	}

	// The API twin serves it too.
	rec = f.withKey(f.key(f.req), "GET", path("/api/v1/portal/requests/archive?ids=%d", second), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if len(unzip(t, rec.Body.Bytes())) != 1 {
		t.Fatal("API archive should hold the one translation")
	}
}

func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	out := map[string]string{}
	for _, zf := range zr.File {
		rc, err := zf.Open()
		if err != nil {
			t.Fatalf("open %s: %v", zf.Name, err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", zf.Name, err)
		}
		out[zf.Name] = string(b)
	}
	return out
}

// Download all is limited per user apart from requests: past the burst it
// answers 429, while the user can still send requests.
func TestIntegrationPortalArchiveRateLimit(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	rec := f.upload("Limited.", []string{"fr"}, 0)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()

	for i := range 5 {
		if rec := f.asReq("GET", path("/api/portal/requests/archive?ids=%d", id), nil); rec.Code != http.StatusOK {
			t.Fatalf("download %d: %d, want 200", i+1, rec.Code)
		}
	}
	rec = f.asReq("GET", path("/api/portal/requests/archive?ids=%d", id), nil)
	testutil.AssertStatus(t, rec, http.StatusTooManyRequests)
	testutil.AssertStatus(t, f.upload("Still allowed.", []string{"fr"}, 0), http.StatusCreated)
}
