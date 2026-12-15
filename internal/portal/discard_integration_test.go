package portal_test

import (
	"context"
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/portal"
)

// cancellingIngester stands for a client that goes away mid-upload: it
// cancels the request context, then fails.
type cancellingIngester struct{ cancel context.CancelFunc }

func (c cancellingIngester) Ingest(context.Context, db.Project, string, []byte, file.IngestOptions) (file.IngestResult, error) {
	c.cancel()
	return file.IngestResult{}, context.Canceled
}

// A request whose upload was cancelled leaves no live project behind, though
// its own context is gone by the time it cleans up.
func TestIntegrationPortalCancelledUploadIsDiscarded(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := svc.Create(ctx, cancellingIngester{cancel}, f.tenant, f.req, portal.CreateInput{
		Source: "en", Targets: []string{"fr"}, Files: []portal.InFile{bytesFile("gone.txt", []byte("Gone mid-upload."))},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Create = %v, want context.Canceled", err)
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE created_via = 'portal' AND deleted_at IS NULL`); n != 0 {
		t.Fatalf("%d live portal projects left behind", n)
	}
}
