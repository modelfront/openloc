package pipeline

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/planlimit"
)

// fakeDay is a day's allowance of allowed words: a take passes while the
// count is under it, as the real one does.
type fakeDay struct {
	mu                       sync.Mutex
	allowed, used, givenBack int64
}

func (d *fakeDay) Take(_ context.Context, words int64) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.used >= d.allowed {
		return false, nil
	}
	d.used += words
	return true, nil
}

func (d *fakeDay) HasRoom(context.Context) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.used < d.allowed, nil
}

func (d *fakeDay) GiveBack(_ context.Context, words int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.used -= words
	d.givenBack += words
}

// fakeAllowance gives every organization the same day; nil is a plan within
// its processed words.
type fakeAllowance struct{ day *fakeDay }

func (a fakeAllowance) BulkWords(context.Context, int64) (planlimit.DayWords, error) {
	if a.day == nil {
		return nil, nil
	}
	return a.day, nil
}

// hundredSegments is a file of 100 untranslated segments of 2 words each:
// four chunks, 60 words in each of the first three.
func hundredSegments(mq *mockQuerier) {
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	rows := make([]db.ListUntranslatedByFileRow, 100)
	for i := range rows {
		rows[i] = db.ListUntranslatedByFileRow{
			ID: int64(100 + i), SegmentID: int64(i + 1), TargetLanguage: "de",
			SourceText: fmt.Sprintf("Sentence %d", i), WordCount: 2,
		}
	}
	mq.untranslated[1] = rows
}

// Past the plan's processed words, machine translation sends chunks while
// the day's count is under the allowance. The chunks sent are saved, the
// rest is left, and the run ends as waiting, not as a failure of the engine.
func TestTranslateFile_DayAllowanceUsed_SavesWhatFitsAndWaits(t *testing.T) {
	mq := newMockQuerier()
	hundredSegments(mq)
	engine := &callCountEngine{inner: prefixEngine{}}
	day := &fakeDay{allowed: 100}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil).SetAllowance(fakeAllowance{day})

	outcome, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true})
	if !errors.Is(err, planlimit.ErrWaits) {
		t.Fatalf("err = %v, want planlimit.ErrWaits", err)
	}
	// 0 and 60 are under 100, 120 is not: two chunks of 30 segments.
	if engine.callCount != 2 || len(mq.updateMTCalls) != 60 || outcome.MTTranslated != 60 {
		t.Fatalf("engine calls = %d, saved = %d, outcome = %d; want 2, 60, 60", engine.callCount, len(mq.updateMTCalls), outcome.MTTranslated)
	}
	if day.used != 120 || day.givenBack != 0 {
		t.Fatalf("day count = %d (given back %d), want 120 and 0", day.used, day.givenBack)
	}
}

// A run that starts with the day's allowance used sends nothing and reads
// one row, enough to know it has work that waits.
func TestTranslateFile_DayAllowanceUsedAtTheStart_WaitsWithoutReadingTheFile(t *testing.T) {
	mq := newMockQuerier()
	hundredSegments(mq)
	engine := &callCountEngine{inner: prefixEngine{}}
	day := &fakeDay{allowed: 100, used: 100}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil).SetAllowance(fakeAllowance{day})

	_, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true})
	if !errors.Is(err, planlimit.ErrWaits) || !IsMTFailure(err) {
		t.Fatalf("err = %v, want planlimit.ErrWaits from the MT phase", err)
	}
	if engine.callCount != 0 || day.used != 100 {
		t.Fatalf("engine calls = %d, day count = %d; want nothing sent and nothing counted", engine.callCount, day.used)
	}
	if len(mq.untranslatedListed) != 1 || mq.untranslatedListed[0] != 1 {
		t.Fatalf("rows read per list = %v, want one list of one row", mq.untranslatedListed)
	}
}

// The one row read on a used day can be a segment another person has open.
// The run still waits: the rest of the file was not read.
func TestTranslateFile_DayAllowanceUsed_WaitsWhenTheFirstSegmentIsHeld(t *testing.T) {
	mq := newMockQuerier()
	hundredSegments(mq)
	mq.untranslated[1][0].HeldByOther = true
	engine := &callCountEngine{inner: prefixEngine{}}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil).
		SetAllowance(fakeAllowance{&fakeDay{allowed: 100, used: 100}})

	_, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true})
	if !errors.Is(err, planlimit.ErrWaits) {
		t.Fatalf("err = %v, want planlimit.ErrWaits", err)
	}
	if engine.callCount != 0 {
		t.Fatalf("engine calls = %d, want nothing sent", engine.callCount)
	}
}

// With the day's allowance used, a file with nothing left to translate does
// not wait: there is nothing to go on with.
func TestTranslateFile_DayAllowanceUsed_NothingToTranslateDoesNotWait(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	day := &fakeDay{allowed: 100, used: 100}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(prefixEngine{})).SetTMSearch(mq, nil).SetAllowance(fakeAllowance{day})

	outcome, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true})
	if err != nil || outcome.MTSkipReason != PhaseSkipNoSegments {
		t.Fatalf("err = %v, skip reason = %q; want no error and %q", err, outcome.MTSkipReason, PhaseSkipNoSegments)
	}
}

// A plan within its processed words has no allowance: the whole file runs.
func TestTranslateFile_NoDayAllowance_RunsEverything(t *testing.T) {
	mq := newMockQuerier()
	hundredSegments(mq)
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(prefixEngine{})).SetTMSearch(mq, nil).SetAllowance(fakeAllowance{})
	if _, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if len(mq.updateMTCalls) != 100 {
		t.Fatalf("saved = %d, want 100", len(mq.updateMTCalls))
	}
}

// A chunk the engine fails gives its words back: only work that was done
// counts against the day.
func TestTranslateFile_FailedChunkGivesItsWordsBack(t *testing.T) {
	mq := newMockQuerier()
	hundredSegments(mq)
	engine := &failAfterNEngine{inner: prefixEngine{}, failAfterN: 1}
	day := &fakeDay{allowed: 1_000_000}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil).SetAllowance(fakeAllowance{day})

	_, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, TranslatePhases{UseMT: true})
	if err == nil || errors.Is(err, planlimit.ErrWaits) {
		t.Fatalf("err = %v, want the engine's failure", err)
	}
	if day.used != 60 || day.givenBack != 60 {
		t.Fatalf("day count = %d (given back %d), want the one saved chunk: 60 and 60", day.used, day.givenBack)
	}
}

func predictRows(n int) []db.ListPreTranslatedByFileRow {
	rows := make([]db.ListPreTranslatedByFileRow, n)
	for i := range rows {
		rows[i] = db.ListPreTranslatedByFileRow{ID: int64(i + 1), WordCount: 1}
	}
	return rows
}

// An AI step sends batches while the day's count is under the allowance; the
// first batch past it answers that the run waits, and no later one is sent.
func TestPredictConcurrently_DayAllowanceUsed(t *testing.T) {
	var mu sync.Mutex
	sent := 0
	run := func(context.Context, []db.ListPreTranslatedByFileRow, int, int) ([]aiPredictResult, error) {
		mu.Lock()
		defer mu.Unlock()
		sent++
		return nil, nil
	}
	day := &fakeDay{allowed: 40}
	p := predictConcurrently(context.Background(), run, predictRows(90), day, 30, 4, "test", nil)
	defer p.stop()
	for i := range 2 {
		if _, err := p.wait(i); err != nil {
			t.Fatalf("batch %d: %v", i, err)
		}
	}
	if _, err := p.wait(2); !errors.Is(err, planlimit.ErrWaits) {
		t.Fatalf("batch 2: err = %v, want planlimit.ErrWaits", err)
	}
	p.halt()
	if sent != 2 || day.used != 60 {
		t.Fatalf("batches sent = %d, day count = %d; want 2 and 60", sent, day.used)
	}
}

// A batch the provider fails gives its words back.
func TestPredictConcurrently_FailedBatchGivesItsWordsBack(t *testing.T) {
	run := func(_ context.Context, _ []db.ListPreTranslatedByFileRow, i, _ int) ([]aiPredictResult, error) {
		if i == 1 {
			return nil, errors.New("provider 503")
		}
		return nil, nil
	}
	day := &fakeDay{allowed: 1_000_000}
	p := predictConcurrently(context.Background(), run, predictRows(60), day, 30, 1, "test", nil)
	defer p.stop()
	if _, err := p.wait(0); err != nil {
		t.Fatalf("batch 0: %v", err)
	}
	if _, err := p.wait(1); err == nil {
		t.Fatal("batch 1: no error, want the provider's")
	}
	p.halt()
	if day.used != 30 || day.givenBack != 30 {
		t.Fatalf("day count = %d (given back %d), want 30 and 30", day.used, day.givenBack)
	}
}
