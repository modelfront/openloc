package llmdebug_test

// Real-S3 check for the persisted LLM debug log. The
// unit tests in store_test.go use a fake objectStore, which proves the batching
// and key logic but not the half that actually talks S3: the aws-sdk client,
// pagination in ListKeys, and DeleteObjects' habit of reporting per-key failures
// inside a 200 response.
//
// OPT-IN: skipped unless LLMDEBUG_S3_ENDPOINT is set, because the Go suite
// otherwise uses ephemeral testcontainers and must not depend on the dev docker
// stack being up. Run it against the dev storage (SeaweedFS) with:
//
//	LLMDEBUG_S3_ENDPOINT=http://localhost:9004 \
//	  go test ./internal/llmdebug/ -run Integration_S3 -v
//
// (Port from instance.conf's S3_PORT; creds are the compose defaults.)

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"openloc/internal/file"
	"openloc/internal/llmdebug"
)

func s3Storage(t *testing.T) *file.Storage {
	t.Helper()
	endpoint := os.Getenv("LLMDEBUG_S3_ENDPOINT")
	if endpoint == "" {
		t.Skip("set LLMDEBUG_S3_ENDPOINT (e.g. http://localhost:9004) to run the real-S3 check")
	}
	key := envOrDefault("LLMDEBUG_S3_ACCESS_KEY", "changeme-s3-access-key")
	secret := envOrDefault("LLMDEBUG_S3_SECRET_KEY", "changeme-s3-secret-key")
	bucket := envOrDefault("LLMDEBUG_S3_BUCKET", "openloc")

	st := file.NewStorage(endpoint, key, secret, bucket)
	if err := st.EnsureBucket(context.Background()); err != nil {
		t.Fatalf("S3 storage at %s is not reachable: %v", endpoint, err)
	}
	return st
}

func envOrDefault(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

// TestIntegration_S3StoreWritesAndPrunes walks the whole lifecycle against a
// live S3 store: write batches into two orgs' folders, read one back by its id,
// then prune and confirm each org keeps its newest calls and a call link to a
// pruned object answers not found.
func TestIntegration_S3StoreWritesAndPrunes(t *testing.T) {
	st := s3Storage(t)
	ctx := context.Background()

	// A test-scoped prefix so a failed run can never delete real debug objects
	// (and so parallel runs don't fight).
	prefix := fmt.Sprintf("llm-debug-itest-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		keys, err := st.ListKeys(context.Background(), prefix+"/")
		if err != nil {
			t.Logf("cleanup list failed: %v", err)
			return
		}
		if len(keys) > 0 {
			if err := st.DeleteKeys(context.Background(), keys); err != nil {
				t.Logf("cleanup delete failed: %v", err)
			}
		}
	})

	start := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)

	// Writers on the same bucket, distinct pods — the prod shape.
	writeBatch := func(host string, tenant int64, when time.Time, entries ...llmdebug.Entry) {
		s := llmdebug.NewStore(st, llmdebug.StoreOpts{
			KeyPrefix: prefix,
			BatchSize: len(entries),
			// Long interval: the batch must flush on count, so the test never
			// races a timer.
			FlushInterval: time.Hour,
			Host:          host,
			Now:           func() time.Time { return when },
		})
		tctx := llmdebug.WithMeta(ctx, llmdebug.Meta{TenantID: tenant})
		for _, e := range entries {
			e.Time = when
			s.Record(tctx, e)
		}
		closeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := s.Close(closeCtx); err != nil {
			t.Fatalf("close store: %v", err)
		}
		if got := s.Stats(); got.Written != 1 || got.Failed != 0 || got.Dropped != 0 {
			t.Fatalf("stats after one batch = %+v, want Written=1 Failed=0 Dropped=0", got)
		}
	}

	// Org 1: the oldest batch holds two calls; quotes and newlines must
	// survive S3 byte-identical.
	writeBatch("pod-a", 1, start,
		llmdebug.Entry{Kind: llmdebug.KindMT, Provider: "claude", Status: 200,
			RequestBody: "{\"segments\":[{\"id\":\"1\",\"content\":\"He said \\\"stop\\\".\"}]}",
			User:        "line one\nline two",
		},
		llmdebug.Entry{Kind: llmdebug.KindExtension, Provider: "ext:mockqe", Status: 500, Error: "boom"},
	)
	writeBatch("pod-b", 1, start.Add(time.Minute), llmdebug.Entry{Kind: llmdebug.KindAPE, Provider: "claude", Status: 200})
	writeBatch("pod-a", 1, start.Add(2*time.Minute), llmdebug.Entry{Kind: llmdebug.KindQE, Provider: "claude", Status: 200})
	// Org 2: one quiet call, older than all of org 1's.
	writeBatch("pod-a", 2, start.Add(-time.Hour), llmdebug.Entry{Kind: llmdebug.KindMT, Provider: "openai", Status: 200})
	// An object of the date-prefixed layout.
	legacy := prefix + "/2026-08-20/pod-a-1-1.ndjson"
	if err := st.Put(ctx, legacy, strings.NewReader("{}\n")); err != nil {
		t.Fatalf("put legacy object: %v", err)
	}

	keys, err := st.ListKeys(ctx, prefix+"/")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(keys) != 9 {
		t.Fatalf("want 9 objects (3 of org 1, 1 of org 2, a feed marker each, 1 legacy), got %d: %v", len(keys), keys)
	}

	// Org 1 reads its own four calls; the round trip is exact.
	reader := llmdebug.NewReader(st, prefix, 10)
	own, complete := reader.TenantSnapshot(ctx, 1)
	if !complete || len(own) != 4 {
		t.Fatalf("org 1 reads %d calls (complete %v), want 4", len(own), complete)
	}
	oldest := own[len(own)-1]
	byID, err := llmdebug.NewReader(st, prefix, 10).Call(ctx, oldest.ID)
	if err != nil {
		t.Fatalf("call by id on a cold reader: %v", err)
	}
	if byID.Kind != oldest.Kind || byID.TenantID != 1 {
		t.Errorf("call by id = %+v, want %+v", byID, oldest)
	}
	var first llmdebug.Entry
	for _, e := range own {
		if e.Kind == llmdebug.KindMT {
			first = e
		}
	}
	if want := "{\"segments\":[{\"id\":\"1\",\"content\":\"He said \\\"stop\\\".\"}]}"; first.RequestBody != want {
		t.Errorf("request body round-trip:\n got %q\nwant %q", first.RequestBody, want)
	}
	if first.User != "line one\nline two" {
		t.Errorf("embedded newline did not survive: %q", first.User)
	}

	// Keep 2: org 1's oldest batch goes, org 2's only call and the newer
	// batches stay, the legacy object goes.
	pruner := llmdebug.NewPruner(st, llmdebug.PrunerOpts{KeyPrefix: prefix, Keep: 2, Now: func() time.Time { return start.Add(time.Hour) }})
	deleted, err := pruner.Prune(ctx)
	if err != nil {
		t.Fatalf("prune: %v", err)
	}
	if deleted != 3 {
		t.Errorf("pruned %d objects, want 3 (org 1's oldest batch, its feed marker and the legacy object)", deleted)
	}
	after, err := st.ListKeys(ctx, prefix+"/")
	if err != nil {
		t.Fatalf("list after prune: %v", err)
	}
	if len(after) != 6 {
		t.Errorf("after prune: %d objects remain, want 6 (3 objects and their markers): %v", len(after), after)
	}
	if feed, _ := llmdebug.NewReader(st, prefix, 10).Snapshot(ctx); len(feed) != 3 {
		t.Errorf("the cross-org feed reads %d calls after the prune, want the 3 kept", len(feed))
	}
	if got, _ := llmdebug.NewReader(st, prefix, 10).TenantSnapshot(ctx, 2); len(got) != 1 {
		t.Errorf("org 2 keeps %d calls, want its 1", len(got))
	}

	// The link to a pruned call answers not found, not a storage error.
	if _, err := llmdebug.NewReader(st, prefix, 10).Call(ctx, oldest.ID); !errors.Is(err, llmdebug.ErrCallNotFound) {
		t.Errorf("pruned call by id: err %v, want ErrCallNotFound", err)
	}

	// A second prune is a no-op rather than an error.
	if n, err := pruner.Prune(ctx); err != nil || n != 0 {
		t.Errorf("second prune = (%d, %v), want (0, nil)", n, err)
	}
}

// TestIntegration_S3ReaderServesWhatTheStoreWrote closes the loop against a
// live S3 store: the Reader must read back exactly what the Store wrote, in time
// order across both pods, with a cursor that advances. The unit tests fake the
// storage client, so this is the only place the real list/get path is exercised.
func TestIntegration_S3ReaderServesWhatTheStoreWrote(t *testing.T) {
	st := s3Storage(t)
	ctx := context.Background()

	prefix := fmt.Sprintf("llm-debug-itest-reader-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		keys, err := st.ListKeys(context.Background(), prefix+"/")
		if err == nil && len(keys) > 0 {
			if err := st.DeleteKeys(context.Background(), keys); err != nil {
				t.Logf("cleanup delete failed: %v", err)
			}
		}
	})

	when := time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC)
	write := func(host string, entries ...llmdebug.Entry) {
		// The store's clock is the newest call's time, so a later batch's key
		// sorts after an earlier one's.
		at := when
		for _, e := range entries {
			if e.Time.After(at) {
				at = e.Time
			}
		}
		s := llmdebug.NewStore(st, llmdebug.StoreOpts{
			KeyPrefix: prefix, BatchSize: len(entries), FlushInterval: time.Hour,
			Host: host, Now: func() time.Time { return at },
		})
		for _, e := range entries {
			s.Record(ctx, e)
		}
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		if err := s.Close(c); err != nil {
			t.Fatalf("close: %v", err)
		}
	}

	// Two pods, interleaved in time — what the viewer has to linearise.
	write("pod-a",
		llmdebug.Entry{Kind: llmdebug.KindMT, Provider: "claude", Time: when.Add(1 * time.Second)},
		llmdebug.Entry{Kind: llmdebug.KindMT, Provider: "claude", Time: when.Add(3 * time.Second)},
	)
	write("pod-b",
		llmdebug.Entry{Kind: llmdebug.KindExtension, Provider: "ext:mockqe", Time: when.Add(2 * time.Second),
			RequestBody: "{\"rows\":[{\"original\":\"He said \\\"stop\\\".\"}]}"},
	)

	reader := llmdebug.NewReader(st, prefix, 0)
	got, cursor := reader.Since(0)
	if len(got) != 3 {
		t.Fatalf("reader returned %d entries, want 3", len(got))
	}
	wantKinds := []string{llmdebug.KindMT, llmdebug.KindExtension, llmdebug.KindMT}
	for i, want := range wantKinds {
		if got[i].Kind != want {
			t.Errorf("entry %d kind = %s, want %s — both pods' objects must merge by time",
				i, got[i].Kind, want)
		}
	}
	if got[1].RequestBody == "" || !strings.Contains(got[1].RequestBody, `He said \"stop\".`) {
		t.Errorf("escaped body did not survive the S3 round trip: %q", got[1].RequestBody)
	}
	if cursor == 0 {
		t.Error("cursor did not advance")
	}

	// Polling with that cursor returns nothing new...
	if fresh, c2 := reader.Since(cursor); len(fresh) != 0 || c2 != cursor {
		t.Errorf("re-poll returned %d entries (cursor %d → %d), want none", len(fresh), cursor, c2)
	}

	// ...and a brand-new Reader (i.e. the other replica) agrees on the cursor,
	// which is the property that makes a pod-local sequence unusable.
	if fresh, _ := llmdebug.NewReader(st, prefix, 0).Since(cursor); len(fresh) != 0 {
		t.Errorf("a second replica re-served %d entries for the same cursor", len(fresh))
	}

	// A later call shows up for both; the same reader finds it through a
	// start-after listing of the real store.
	markers, err := st.ListKeys(ctx, prefix+"/feed/")
	if err != nil || len(markers) != 2 {
		t.Fatalf("feed markers before the new batch: %v, %v", markers, err)
	}
	write("pod-a", llmdebug.Entry{Kind: llmdebug.KindAPE, Time: when.Add(30 * time.Second)})
	fresh, _ := reader.Since(cursor)
	if len(fresh) != 1 || fresh[0].Kind != llmdebug.KindAPE {
		t.Errorf("after a new batch got %+v, want just the APE entry", fresh)
	}
	slices.Sort(markers)
	after, err := st.ListKeysAfter(ctx, prefix+"/feed/", markers[len(markers)-1])
	if err != nil || len(after) != 1 || slices.Contains(markers, after[0]) {
		t.Errorf("ListKeysAfter the newest old marker = %v, %v; want just the new marker", after, err)
	}
}
