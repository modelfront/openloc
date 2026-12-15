package promexport_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"

	"openloc/internal/promexport"
)

// Registered once per test binary, like every real metric: a second
// registration of a name panics, so `go test -count=N` must not repeat it.
var (
	testEvents = promexport.NewCounter("test_events_total", "Events counted by the test.")
	testDepth  = promexport.NewGaugeVec("test_depth", "A depth set by the test.", "queue")
)

// get fetches path from a metrics listener started for the test, and checks
// that the listener stops when its context ends.
func get(t *testing.T, path string) (int, string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- promexport.ServeListener(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-served:
			if err != nil {
				t.Errorf("serve after cancel = %v, want nil", err)
			}
		case <-time.After(2 * time.Second):
			t.Error("serve did not return after its context ended")
		}
	})

	res, err := http.Get("http://" + ln.Addr().String() + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return res.StatusCode, string(body)
}

// A metric is one line to add, and the listener serves it with the Go
// runtime's own numbers, under the openloc_ prefix.
func TestRegisteredMetricsAreServedOnTheListener(t *testing.T) {
	testEvents.Add(3)
	testDepth.WithLabelValues("critical").Set(7)
	// Read back, since -count=N runs this again on the same counter.
	events := testutil.ToFloat64(testEvents)

	status, body := get(t, "/metrics")
	if status != http.StatusOK {
		t.Fatalf("GET /metrics = %d, want 200", status)
	}
	for _, want := range []string{
		fmt.Sprintf("\nopenloc_test_events_total %g\n", events),
		`openloc_test_depth{queue="critical"} 7`,
		"go_goroutines ",
		"process_",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}
}

// The listener answers /metrics and nothing else: it is not a second way
// into the application.
func TestListenerServesOnlyMetrics(t *testing.T) {
	for _, path := range []string{"/", "/api/projects", "/health/complete"} {
		if status, _ := get(t, path); status != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, status)
		}
	}
}

// A taken address fails Serve at once, so the caller can report it.
func TestServeFailsAtOnceOnATakenAddress(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	done := make(chan error, 1)
	go func() { done <- promexport.Serve(context.Background(), ln.Addr().String()) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("Serve on a taken address returned nil")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Serve on a taken address did not return")
	}
}
