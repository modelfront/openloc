package parser

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

// holdBudget takes n bytes of the parse budget and shortens the wait for
// room, until the test ends.
func holdBudget(t *testing.T, n int64) {
	t.Helper()
	release, err := parseBudget.Acquire(context.Background(), 0, n)
	if err != nil {
		t.Fatal(err)
	}
	old := parseBudget.SetWait(50 * time.Millisecond)
	t.Cleanup(func() {
		parseBudget.SetWait(old)
		release()
	})
}

func TestParseContext_BusyWhenTheBudgetIsTaken(t *testing.T) {
	holdBudget(t, parseBudgetBytes)
	xml := []byte("<r><p>Hello world.</p></r>")

	_, err := ParseContext(context.Background(), XML{}, xml, 0)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("XML while the budget is taken: err = %v, want ErrBusy", err)
	}
	if _, err := ParseContext(context.Background(), sentenceSegmenter{inner: HTML{}}, []byte("<p>Hi.</p>"), 0); !errors.Is(err, ErrBusy) {
		t.Errorf("HTML while the budget is taken: err = %v, want ErrBusy", err)
	}
	// A parser that reads the file as a stream needs no room.
	if _, err := ParseContext(context.Background(), AndroidXML{}, []byte(`<resources><string name="a">Hi</string></resources>`), 0); err != nil {
		t.Errorf("Android strings while the budget is taken: %v", err)
	}
	var coded interface{ StatusCode() int }
	if !errors.As(err, &coded) || coded.StatusCode() != http.StatusServiceUnavailable {
		t.Errorf("ErrBusy status = %v, want 503", coded)
	}
}

func TestParseContext_WaitEndsWithTheRequest(t *testing.T) {
	holdBudget(t, parseBudgetBytes)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ParseContext(ctx, XML{}, []byte("<r/>"), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

// A file bigger than the budget needs all of it, so it waits for every other
// read to end, and then runs.
func TestAdmit_FileOverTheBudgetRunsAlone(t *testing.T) {
	holdBudget(t, 1)
	if _, err := Admit(context.Background(), XML{}, 2*parseBudgetBytes, 0); !errors.Is(err, ErrBusy) {
		t.Fatalf("a big file beside another read: err = %v, want ErrBusy", err)
	}
	release, err := Admit(context.Background(), XML{}, parseBudgetBytes-1, 0)
	if err != nil {
		t.Fatalf("a file that fits beside it: %v", err)
	}
	release()
}

// A tenant at its share waits, while another tenant still gets in.
func TestAdmit_TenantAtItsShareWaitsOthersGetIn(t *testing.T) {
	old := parseBudget.SetWait(50 * time.Millisecond)
	t.Cleanup(func() { parseBudget.SetWait(old) })
	for range 2 {
		release, err := Admit(context.Background(), XML{}, parseShareBytes/2, 1)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
	}
	if _, err := Admit(context.Background(), XML{}, 1, 1); !errors.Is(err, ErrBusy) {
		t.Fatalf("tenant 1 over its share: err = %v, want ErrBusy", err)
	}
	release, err := Admit(context.Background(), XML{}, parseShareBytes/2, 2)
	if err != nil {
		t.Fatalf("tenant 2 beside tenant 1 at its share: %v", err)
	}
	release()
}

// A tenant's one file larger than its share runs. While it does, the tenant's
// next file is refused even though it fits the free room, and another
// tenant's read is admitted beside the large file. The limiter's own tests
// pin the order among waiters.
func TestAdmit_LargeFileRunsAloneForItsTenant(t *testing.T) {
	old := parseBudget.SetWait(200 * time.Millisecond)
	t.Cleanup(func() { parseBudget.SetWait(old) })
	big, err := Admit(context.Background(), XML{}, parseShareBytes+1, 1)
	if err != nil {
		t.Fatalf("one file over the share: %v", err)
	}
	defer big()

	const small = 1 << 20 // fits the free room; only the share refuses it
	second := make(chan error, 1)
	go func() {
		release, err := Admit(context.Background(), XML{}, small, 1)
		if err == nil {
			release()
		}
		second <- err
	}()
	release, err := Admit(context.Background(), XML{}, small, 2)
	if err != nil {
		t.Fatalf("tenant 2 beside tenant 1's large file: %v", err)
	}
	release()
	if err := <-second; !errors.Is(err, ErrBusy) {
		t.Fatalf("tenant 1's second file: err = %v, want ErrBusy", err)
	}
}
