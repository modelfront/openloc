package pipeline_test

import (
	"fmt"
	"os"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"openloc/internal/pipeline"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

// The package's tests share one fuzzy TM index. Sharing is safe because every
// test wipes the tables and never reuses a TM id, and every search is scoped
// to the test's own TMs, so a document another test left in the index never
// matches. Entries reach the index through the outbox a drain reads, never
// through the one backfill at the start.
var shared struct {
	once         sync.Once
	pool         *pgxpool.Pool
	tms          apptest.TMSearch
	ok           bool
	cleanups     []func()
	cleanupError bool
}

// tmSearch returns the package's fuzzy TM index, built on first use from pool.
func tmSearch(t *testing.T, pool *pgxpool.Pool) apptest.TMSearch {
	t.Helper()
	shared.once.Do(func() {
		shared.pool = pool
		shared.tms = apptest.SetupTMSearch(packageScope{t}, pool)
		shared.ok = true
	})
	if !shared.ok {
		t.Fatal("the shared TM search index failed to build in an earlier test")
	}
	if pool != shared.pool {
		t.Fatal("the shared TM search index reads another pool")
	}
	return shared.tms
}

// tmSearchForPipeline is tmSearch in the form pipeline.Service.SetTMSearch takes.
func tmSearchForPipeline(t *testing.T, pool *pgxpool.Pool) (translationmemory.CandidateFinder, pipeline.IndexWaiter) {
	t.Helper()
	return tmSearch(t, pool).ForPipeline()
}

// packageScope is the first caller's test with its cleanups moved to the end
// of the package's run, where TestMain runs them.
type packageScope struct{ testing.TB }

func (packageScope) Cleanup(f func()) { shared.cleanups = append(shared.cleanups, f) }

func (packageScope) Errorf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
	shared.cleanupError = true
}

func TestMain(m *testing.M) {
	code := m.Run()
	for i := len(shared.cleanups) - 1; i >= 0; i-- {
		shared.cleanups[i]()
	}
	if shared.cleanupError && code == 0 {
		code = 1
	}
	os.Exit(code)
}
