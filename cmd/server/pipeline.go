package main

import (
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/qa"
)

// newWorkerPipeline is the pipeline of the worker's runs. Past its processed
// words a plan's machine pre-translation and AI steps run on the allowance of
// words a day; uses counts the runs in the organizations' feature use.
func newWorkerPipeline(queries *db.Queries, pool *pgxpool.Pool, storage pipeline.FileStorage, allowance planlimit.Allowance, uses *featureuse.Counter) *pipeline.Service {
	return pipeline.NewService(queries, pipeline.NewPgxTxRunner(pool), storage).
		SetQAFindings(qa.NewService(queries)).
		SetAllowance(allowance).
		SetFeatureUse(uses)
}
