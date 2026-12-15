package mcp_test

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// newListenBody is a subscriptions/listen request: an MCP client's "tell me
// when the tool list changes" stream. The SDK holds it open until the request
// context ends, and clients keep one open for minutes.
const newListenBody = `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","params":{` +
	`"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
	`"io.modelcontextprotocol/clientInfo":{"name":"openloc-test","version":"1"},` +
	`"io.modelcontextprotocol/clientCapabilities":{}},` +
	`"notifications":{"toolsListChanged":true}}}`

// bareListenBody is the same call with no protocol version.
const bareListenBody = `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen",` +
	`"params":{"notifications":{"toolsListChanged":true}}}`

// An open listen stream ends when the server starts shutting down, so
// http.Server.Shutdown does not wait for it until its deadline. This test has
// no request timeout of its own: the stream ends only if the server ends it.
func TestIntegrationMCPListenStreamClosesOnDrain(t *testing.T) {
	assertListenClosesOnDrain(t, newListenBody, map[string]string{
		"Mcp-Protocol-Version": "2026-07-28", "Mcp-Method": "subscriptions/listen",
	})
}

// The SDK also serves a listen call in a batch or before protocol 2026-07-28,
// but never ends its stream, not even when the client leaves, so /mcp
// refuses those.
func TestIntegrationMCPListenOutsideItsProtocolRefused(t *testing.T) {
	const listenRefused = "subscriptions/listen must be sent alone"
	cases := []struct {
		name string
		body string
		want string
	}{
		{"no protocol version", bareListenBody, listenRefused},
		{"batch", "[" + bareListenBody + "]", listenRefused},
		{"padded past what a listen call needs", strings.Repeat(" ", 100<<10) + bareListenBody, listenRefused},
		// The SDK matches the "method" key by its exact case and reads only
		// the first JSON value, so the guard must too.
		{"second method key in other case", `{"jsonrpc":"2.0","id":1,"method":"subscriptions/listen","Method":"tools/list",` +
			`"params":{"notifications":{"toolsListChanged":true}}}`, listenRefused},
		{"text after the call", bareListenBody + " x", listenRefused},
		{"text after the batch", "[" + bareListenBody + "] x", listenRefused},
		// Go's decoder stops at 10000 levels of nesting, the SDK's does not,
		// so a body the guard cannot read is refused too.
		{"nested deeper than the guard reads", strings.TrimSuffix(bareListenBody, "}") +
			`,"x":` + strings.Repeat("[", 10001) + strings.Repeat("]", 10001) + "}", "not JSON this server reads"},
	}
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	srv := newDrainServer(t, pool, make(chan struct{}))
	tenant := testutil.SeedTenant(t, q, "McpListenRefused")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "mcp-listen-refused@test.com", "pass", "owner")
	token := testutil.SeedAPIToken(t, q, tenant.ID, owner.ID, auth.CapabilityRead, time.Hour)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			res := postMCP(t, ctx, srv.URL, token, tc.body, nil)
			defer func() { _ = res.Body.Close() }()
			// The SDK answers 400 to some malformed calls itself; the message
			// shows the guard refused this one.
			b, _ := io.ReadAll(res.Body)
			if res.StatusCode != http.StatusBadRequest || !strings.Contains(string(b), tc.want) {
				t.Fatalf("status = %d, body %q: want the guard's 400", res.StatusCode, b)
			}
		})
	}
}

// newDrainServer serves the app with draining wired in. A listen stream the
// server failed to end holds srv.Close forever, so a failing test stops
// waiting for it.
func newDrainServer(t *testing.T, pool *pgxpool.Pool, draining chan struct{}) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(apptest.NewTestRouterWith(pool, func(d *api.Deps) { d.Draining = draining }))
	t.Cleanup(func() {
		closed := make(chan struct{})
		go func() { srv.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Error("test server still holds a request 5s after the test")
		}
	})
	return srv
}

func postMCP(t *testing.T, ctx context.Context, url, token, body string, headers map[string]string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /mcp: %v", err)
	}
	return res
}

func assertListenClosesOnDrain(t *testing.T, body string, headers map[string]string) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	draining := make(chan struct{})
	srv := newDrainServer(t, pool, draining)

	tenant := testutil.SeedTenant(t, q, "McpDrain")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "mcp-drain@test.com", "pass", "owner")
	token := testutil.SeedAPIToken(t, q, tenant.ID, owner.ID, auth.CapabilityRead, time.Hour)

	res := postMCP(t, context.Background(), srv.URL, token, body, headers)
	t.Cleanup(func() { _ = res.Body.Close() })
	if res.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(res.Body)
		t.Fatalf("POST /mcp status = %d, want 200: %s", res.StatusCode, b)
	}

	// The acknowledgement means the listen handler is running and holding
	// the stream open.
	lines := make(chan string)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	waitForLine(t, lines, ended, "notifications/subscriptions/acknowledged")

	close(draining)
	deadline := time.After(3 * time.Second)
	for {
		select {
		case <-lines:
		case <-ended:
			return
		case <-deadline:
			t.Fatal("listen stream still open 3s after draining")
		}
	}
}

// Only listen streams end at shutdown. The listener stays open while the
// workers drain, so a tool call that arrives after draining closed still gets
// its answer.
func TestIntegrationMCPToolCallAnswersWhileDraining(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	draining := make(chan struct{})
	srv := newDrainServer(t, pool, draining)

	tenant := testutil.SeedTenant(t, q, "McpDrainCall")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "mcp-drain-call@test.com", "pass", "owner")
	token := testutil.SeedAPIToken(t, q, tenant.ID, owner.ID, auth.CapabilityRead, time.Hour)
	session := connect(t, srv.URL, token)

	close(draining)
	if names := listToolNames(t, session); len(names) == 0 {
		t.Fatal("tools/list answered with no tools while draining")
	}
}

func waitForLine(t *testing.T, lines <-chan string, ended <-chan struct{}, want string) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case l := <-lines:
			if strings.Contains(l, want) {
				return
			}
		case <-ended:
			t.Fatalf("stream ended before %q", want)
		case <-deadline:
			t.Fatalf("no %q within 5s", want)
		}
	}
}
