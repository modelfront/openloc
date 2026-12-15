package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"openloc/internal/errtrack/errtracktest"
)

// Every 5xx a client receives counts in openloc_http_server_errors_total,
// by method and route pattern (never the concrete path, whose ids would make
// a series per job); a panic counts as the 500 it becomes. Other statuses, and
// a 500 nobody received because the client had gone, do not count.
func TestServerErrorsAreCountedByRoute(t *testing.T) {
	errtracktest.Install(t)
	captureLogs(t)
	r := testRouter(t, func(r chi.Router) {
		r.Get("/api/metrics-test/{id}", func(w http.ResponseWriter, r *http.Request) {
			switch chi.URLParam(r, "id") {
			case "fail":
				w.WriteHeader(http.StatusBadGateway)
			case "panic":
				panic("kaboom")
			case "missing":
				w.WriteHeader(http.StatusNotFound)
			default:
				w.WriteHeader(http.StatusOK)
			}
		})
	})
	counted := func() float64 {
		return testutil.ToFloat64(httpServerErrors.WithLabelValues(http.MethodGet, "/api/metrics-test/{id}"))
	}
	serve := func(ctx context.Context, id string) {
		req := httptest.NewRequest(http.MethodGet, "/api/metrics-test/"+id, nil).WithContext(ctx)
		r.ServeHTTP(httptest.NewRecorder(), req)
	}

	before := counted()
	serve(context.Background(), "fail")
	serve(context.Background(), "panic")
	if got := counted() - before; got != 2 {
		t.Fatalf("a 502 and a panic counted %v, want 2", got)
	}

	gone, cancel := context.WithCancel(context.Background())
	cancel()
	serve(context.Background(), "ok")
	serve(context.Background(), "missing")
	serve(gone, "fail")
	if got := counted() - before; got != 2 {
		t.Errorf("a 200, a 404 and a 502 to a gone client changed the count to %v, want it to stay 2", got)
	}
}
