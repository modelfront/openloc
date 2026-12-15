package promexport

import (
	"context"
	"errors"
	"net"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus/promhttp"

	"openloc/internal/logging"
)

// scrapeTimeout ends a scrape that takes too long with a 503, so Prometheus
// records the target as failing instead of waiting past its own timeout
// (10s by default). The state collector gives up on a slow read well before.
const scrapeTimeout = 8 * time.Second

// Serve answers GET /metrics on addr (METRICS_ADDR) until ctx ends, then
// returns nil. It is a listener of its own, never the public HTTP server:
// the numbers are for the operators' Prometheus, not the internet, and the
// handler is reachable only through here, so no router can mount it. A taken
// or invalid address is returned at once.
func Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return serve(ctx, ln)
}

func serve(ctx context.Context, ln net.Listener) error {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{
		// A failed gather is a 500, so the scrape fails and Prometheus marks
		// the target down, rather than serving part of the numbers silently.
		ErrorHandling:       promhttp.HTTPErrorOnError,
		MaxRequestsInFlight: 3,
		Timeout:             scrapeTimeout,
	}))
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}

	// A pod on its way out has nothing left to report, and its pool is about
	// to close under the probes: stop at once rather than drain.
	stop := context.AfterFunc(ctx, func() { srv.Close() })
	defer stop()

	logging.Info(ctx, "serving Prometheus metrics on "+ln.Addr().String()+"/metrics", "startup-metrics-on")
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
