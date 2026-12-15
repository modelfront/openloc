package planlimit_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/httputil"
	"openloc/internal/planlimit"
)

// A refusal answers 403 with the code and its own message, also when wrapped.
func TestErrorIsACodedRefusal(t *testing.T) {
	err := fmt.Errorf("add file: %w", &planlimit.Error{Message: "The storage is full."})
	if msg, ok := planlimit.Message(err); !ok || msg != "The storage is full." {
		t.Fatalf("Message = %q, %v", msg, ok)
	}
	if _, ok := planlimit.Message(errors.New("database down")); ok {
		t.Fatal("another error reads as a refusal")
	}
	rec := httptest.NewRecorder()
	if !httputil.ServiceError(rec, err, "upload", "file") {
		t.Fatal("ServiceError did not write")
	}
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), `"code":"plan_limit_reached"`) || !strings.Contains(rec.Body.String(), "The storage is full.") {
		t.Fatalf("answer = %d %s", rec.Code, rec.Body)
	}
}

// Without a checker nothing is limited.
func TestNoCheckerLimitsNothing(t *testing.T) {
	if err := planlimit.NewFile(context.Background(), nil, 1, 1<<40); err != nil {
		t.Fatal(err)
	}
}
