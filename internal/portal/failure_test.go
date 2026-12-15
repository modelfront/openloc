package portal

import (
	"context"
	"errors"
	"strings"
	"testing"

	"openloc/internal/httputil"
	"openloc/internal/pipeline"
)

func TestFailureText(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, tc := range []struct {
		name string
		job  jobRow
		want string
	}{
		{"no engine", jobRow{MtSkipReason: str("no_route")}, "no machine translation engine"},
		{"engine reason shown", jobRow{ErrorMessage: str("Machine translation failed: the mock engine does not translate en → it.")}, "does not translate en → it"},
		{"not queued", jobRow{ErrorMessage: &notQueuedMessage}, "Send the request again"},
		{"internal error hidden", jobRow{ErrorMessage: str("pq: connection reset by peer at 10.0.0.3")}, "Machine translation failed for this language."},
	} {
		got := failureText(tc.job)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q does not contain %q", tc.name, got, tc.want)
		}
		if strings.Contains(got, "10.0.0.3") {
			t.Errorf("%s: an internal error reached the user: %q", tc.name, got)
		}
	}
}

// A text's failed language says why in words people can act on, and never
// passes on an internal error.
func TestTextFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"no engine", pipeline.ErrNoTextEngine, "no machine translation engine"},
		{"reason shown", httputil.NewClientError("The engine is switched off."), "The engine is switched off. Try another portal setup"},
		{"outage", &pipeline.VendorOutageError{Message: "The provider is down."}, "The provider is down. Try again later."},
		{"internal error hidden", errors.New("pq: connection reset by peer at 10.0.0.3"), "Machine translation failed for this language."},
	} {
		got := textFailure(context.Background(), tc.err, "de")
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q does not contain %q", tc.name, got, tc.want)
		}
		if strings.Contains(got, "10.0.0.3") {
			t.Errorf("%s: an internal error reached the user: %q", tc.name, got)
		}
	}
}
