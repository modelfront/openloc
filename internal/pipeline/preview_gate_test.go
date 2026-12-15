package pipeline

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"sync"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/parser/pptxtest"
	"openloc/internal/preview"
)

// A server with more memory builds more large previews at once.
func TestBigPreviewSlots_GrowWithTheMemoryLimit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit int64
		want  int64
	}{
		{"the API pod's 1800 MiB", 1800 << 20, 2},
		{"a 16 GiB server", 16 << 30, 20},
		{"no limit set", math.MaxInt64, 2},
		{"a small limit still builds one", 100 << 20, 1},
	} {
		if got := bigPreviewSlotCount(tc.limit); got != tc.want {
			t.Errorf("%s: %d places, want %d", tc.name, got, tc.want)
		}
	}
}

// withPreviewGate lowers the size past which a preview needs a place to gate
// bytes, with places places and a short wait, for the test's length.
func withPreviewGate(t *testing.T, gate int, places int64) {
	t.Helper()
	oldGate, oldSlots := previewGateBytes, bigPreviewSlots
	previewGateBytes = gate
	bigPreviewSlots = newBigPreviewSlots(places)
	bigPreviewSlots.SetWait(50 * time.Millisecond)
	t.Cleanup(func() { previewGateBytes, bigPreviewSlots = oldGate, oldSlots })
}

// gateDeck is a deck larger than the 1 KB gate the tests set.
func gateDeck(t *testing.T) []byte {
	t.Helper()
	deck := pptxtest.Build(pptxtest.Deck{Slides: []pptxtest.Slide{{
		Shapes: pptxtest.TextBox(2, pptxtest.P(pptxtest.R(`lang="en-US"`, "Quarterly results"))),
		Notes:  pptxtest.P(pptxtest.R(`lang="en-US"`, "Thank the team.")),
	}}})
	if len(deck) <= 1024 {
		t.Fatalf("deck is %d bytes, want over the 1024-byte gate", len(deck))
	}
	return deck
}

// hold takes one place for tenant and gives it back at the test's end.
func hold(t *testing.T, tenant int64) func() {
	t.Helper()
	release, err := bigPreviewSlots.Acquire(context.Background(), tenant, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// placeIsFree reports a free place, taking and giving it back.
func placeIsFree(t *testing.T) {
	t.Helper()
	release, err := bigPreviewSlots.Acquire(context.Background(), previewTenant+1, 1)
	if err != nil {
		t.Fatalf("no place is free: %v", err)
	}
	release()
}

// A deck past the gate waits for a place and is told the server is busy
// when none frees up; with a place free it renders, and gives the place back.
func TestPreviewFile_LargeDeckWaitsForAPlace(t *testing.T) {
	withPreviewGate(t, 1024, 1)
	deck := gateDeck(t)
	svc, _ := previewService(t, db.FileFormatPptx, deck, upper)
	read := 0
	svc.storage = countingStorage{data: deck, read: &read}

	held := hold(t, previewTenant+1)
	if _, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, "fr", preview.SideTarget, ""); !errors.Is(err, parser.ErrBusy) {
		t.Fatalf("with every place taken: err = %v, want parser.ErrBusy", err)
	}
	if read > previewGateBytes+1 {
		t.Errorf("read %d bytes of a %d-byte deck before a place, want at most the gate", read, len(deck))
	}

	held()
	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindHTML {
		t.Fatalf("with a place free: kind = %q, want html", doc.Kind)
	}
	placeIsFree(t)
}

// trackingStorage counts downloads and the ones still open.
type trackingStorage struct {
	data            []byte
	mu              sync.Mutex
	open, downloads int
}

func (s *trackingStorage) Download(context.Context, string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.open++
	s.downloads++
	return trackedReader{Reader: bytes.NewReader(s.data), s: s}, nil
}

func (s *trackingStorage) counts() (open, downloads int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.open, s.downloads
}

type trackedReader struct {
	io.Reader
	s *trackingStorage
}

func (r trackedReader) Close() error {
	r.s.mu.Lock()
	defer r.s.mu.Unlock()
	r.s.open--
	return nil
}

// A deck waiting for a place holds no download open: the store may drop a
// stream nobody reads. It downloads the deck again once it has the place.
func TestPreviewFile_LargeDeckWaitsWithNoDownloadOpen(t *testing.T) {
	withPreviewGate(t, 1024, 1)
	bigPreviewSlots.SetWait(10 * time.Second)
	deck := gateDeck(t)
	svc, _ := previewService(t, db.FileFormatPptx, deck, upper)
	store := &trackingStorage{data: deck}
	svc.storage = store

	held := hold(t, previewTenant+1)
	type result struct {
		doc preview.Document
		err error
	}
	done := make(chan result, 1)
	go func() {
		doc, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, "fr", preview.SideTarget, "")
		done <- result{doc, err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		open, downloads := store.counts()
		if downloads == 1 && open == 0 {
			break
		}
		select {
		case r := <-done:
			t.Fatalf("the preview returned while every place was taken: %+v", r)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatalf("while waiting for a place: %d downloads, %d open; want 1 download, closed", downloads, open)
		}
		time.Sleep(5 * time.Millisecond)
	}

	held()
	r := <-done
	if r.err != nil || r.doc.Kind != preview.KindHTML {
		t.Fatalf("with the place free: %+v, want an html preview", r)
	}
	if open, downloads := store.counts(); downloads != 2 || open != 0 {
		t.Errorf("%d downloads, %d open; want the deck downloaded again and closed", downloads, open)
	}
}

// A tenant holds at most half the places, so another tenant's large preview
// still has one.
func TestPreviewFile_ATenantKeepsToItsShareOfPlaces(t *testing.T) {
	withPreviewGate(t, 1024, 2)
	svc, _ := previewService(t, db.FileFormatPptx, gateDeck(t), upper)

	ownRelease := hold(t, previewTenant)
	if _, err := svc.PreviewFile(context.Background(), previewTenant, previewFile, "fr", preview.SideTarget, ""); !errors.Is(err, parser.ErrBusy) {
		t.Fatalf("past the tenant's share: err = %v, want parser.ErrBusy", err)
	}
	ownRelease()

	hold(t, previewTenant+1)
	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindHTML {
		t.Fatalf("with another tenant holding its share: kind = %q, want html", doc.Kind)
	}
}

// A deck past the gate and past its own limit is too large, and gives back
// the place it took.
func TestPreviewFile_DeckPastItsLimitGivesItsPlaceBack(t *testing.T) {
	withPreviewGate(t, 1024, 1)
	deck := gateDeck(t)
	old := previewMaxBytes
	previewMaxBytes = func(string) int { return len(deck) - 1 }
	t.Cleanup(func() { previewMaxBytes = old })
	svc, _ := previewService(t, db.FileFormatPptx, deck, upper)

	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindUnavailable || doc.Reason != preview.TooLargeReason {
		t.Fatalf("doc = %+v, want too large", doc)
	}
	placeIsFree(t)
}

// A file within the gate never waits, even with every place taken.
func TestPreviewFile_SmallFileNeverWaits(t *testing.T) {
	withPreviewGate(t, 1024, 1)
	svc, _ := previewService(t, db.FileFormatTxt, []byte("Hello there.\n"), upper)
	hold(t, previewTenant+1)
	if doc := renderPreview(t, svc, preview.SideTarget); doc.Kind != preview.KindHTML {
		t.Fatalf("kind = %q, want html", doc.Kind)
	}
}
