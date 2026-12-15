package api

import (
	"openloc/internal/pipeline"
	"openloc/internal/translationmemory"
)

// tmFinder is the TM search the panel and the pipeline use; nil when none is
// wired.
func (d Deps) tmFinder() translationmemory.CandidateFinder { return d.TMSearch }

// tmWaiter is the TM indexer as the pipeline's wait, nil when none is wired.
func (d Deps) tmWaiter() pipeline.IndexWaiter {
	if d.TMIndex == nil {
		return nil
	}
	return d.TMIndex
}
