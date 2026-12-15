package tracker

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"openloc/internal/logging"
	"openloc/pkg/trackerapi"
)

// A failed call names the method and the path only: never the instance key,
// a user's search text from the query, or the body of the tracker's answer.
func TestClient_ErrorsCarryNoSecretOrUserText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":{"code":"boom","message":"echo: secret customer text"}}`)) //nolint:errcheck // test server
	}))
	c := NewClient(srv.URL)
	req := request{method: http.MethodGet, path: trackerapi.PathIssues, key: "the-instance-key",
		query: url.Values{trackerapi.QueryText: {"secret customer text"}}}
	err := c.do(context.Background(), req, nil)
	if err == nil {
		t.Fatal("no error")
	}
	if msg := logging.SafeErrorMessage(err); strings.Contains(msg, "the-instance-key") || strings.Contains(msg, "secret customer text") {
		t.Errorf("logged error = %q", msg)
	}

	srv.Close()
	err = c.do(context.Background(), req, nil)
	if !errors.Is(err, errUnreachable) {
		t.Fatalf("closed tracker: %v, want unreachable", err)
	}
	if msg := logging.SafeErrorMessage(err); strings.Contains(msg, "the-instance-key") || strings.Contains(msg, "secret customer text") {
		t.Errorf("logged error = %q", msg)
	}
}

// Only a call that is safe to repeat is tried again, and only when the tracker
// did not answer or was busy; its refusals are final.
func TestClient_RetriesOnlySafeCalls(t *testing.T) {
	old := retryDelays
	retryDelays = []time.Duration{0, 0}
	t.Cleanup(func() { retryDelays = old })
	var hits atomic.Int32
	status := http.StatusServiceUnavailable
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":{"code":"x","message":"busy"}}`)) //nolint:errcheck // test server
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL)
	for _, tc := range []struct {
		name   string
		retry  bool
		status int
		want   int32
	}{
		{"safe call, busy tracker", true, http.StatusServiceUnavailable, 3},
		{"upload, busy tracker", false, http.StatusServiceUnavailable, 1},
		{"safe call, refusal", true, http.StatusBadRequest, 1},
	} {
		hits.Store(0)
		status = tc.status
		_ = c.do(context.Background(), request{method: http.MethodGet, path: "/x", retry: tc.retry}, nil) //nolint:errcheck // counting tries
		if got := hits.Load(); got != tc.want {
			t.Errorf("%s: %d tries, want %d", tc.name, got, tc.want)
		}
	}
}

// The key and the actor ride in their headers as the contract says.
func TestClient_SendsKeyAndActor(t *testing.T) {
	var auth, actor string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, actor = r.Header.Get("Authorization"), r.Header.Get(trackerapi.ActorHeader)
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	a := &trackerapi.Actor{Org: trackerapi.ActorOrg{ID: 1, Name: "Acme"}, User: trackerapi.ActorUser{ID: 2, Role: "owner"}}
	if err := NewClient(srv.URL).do(context.Background(), request{method: http.MethodGet, path: "/x", key: "k", actor: a}, nil); err != nil {
		t.Fatal(err)
	}
	want, _ := a.Encode() //nolint:errcheck // a plain struct
	if auth != "Bearer k" || actor != want {
		t.Errorf("headers = %q %q", auth, actor)
	}
}
