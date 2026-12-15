package appstore

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The delete warning names what ended: a trial, or a paid plan.
func TestDeleteEmail_NamesWhatEnded(t *testing.T) {
	at := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		paid        bool
		want, never string
	}{
		{false, "The trial of", "license"},
		{true, "The license of", "trial"},
	} {
		body := fmt.Sprint(deleteEmail("Acme", at, c.paid).content.Body)
		if !strings.Contains(body, c.want) || strings.Contains(body, c.never) {
			t.Errorf("paid=%v: body = %q, want %q and no %q", c.paid, body, c.want, c.never)
		}
	}
}
