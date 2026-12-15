package main

import (
	"context"
	"net"
	"testing"
	"time"

	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/extension"
	"openloc/internal/promexport"
)

// A metrics port that is taken must not take the app down: serveMetrics
// reports it as one MetricsUnavailable notice and returns, and the server
// goes on serving.
func TestServeMetricsReportsATakenPortAndReturns(t *testing.T) {
	rec := errtracktest.Install(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	defer ln.Close()

	done := make(chan struct{})
	go func() {
		serveMetrics(context.Background(), ln.Addr().String())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("serveMetrics did not return on a taken port")
	}
	if got := rec.One(t).ErrorClass; got != errtrack.ClassMetricsUnavailable {
		t.Errorf("notice class = %q, want %q", got, errtrack.ClassMetricsUnavailable)
	}
}

func TestSandboxMetricsAreExported(t *testing.T) {
	registerSandboxMetrics(extension.NewSandboxes(4, 60))
	families, err := promexport.Registry().Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range families {
		for _, m := range f.GetMetric() {
			got[f.GetName()] = m.GetGauge().GetValue() + m.GetCounter().GetValue()
		}
	}
	for name, want := range map[string]float64{
		"openloc_extension_sandboxes": 0, "openloc_extension_sandboxes_limit": 60,
		"openloc_extension_sandbox_waits_total": 0, "openloc_extension_sandbox_wait_seconds_total": 0,
	} {
		if v, ok := got[name]; !ok || v != want {
			t.Errorf("%s = %v (exported %v), want %v", name, v, ok, want)
		}
	}
}
