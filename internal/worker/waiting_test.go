package worker

import (
	"errors"
	"fmt"
	"testing"
)

// Only a task that waits for a resource is retried without using an attempt.
func TestIsFailure(t *testing.T) {
	if IsFailure(nil) {
		t.Error("nil counts as a failure")
	}
	if IsFailure(fmt.Errorf("slot taken: %w", ErrWaiting)) {
		t.Error("a wrapped ErrWaiting counts as a failure")
	}
	if !IsFailure(errors.New("boom")) {
		t.Error("an ordinary error does not count as a failure")
	}
}
