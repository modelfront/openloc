package worker_test

import (
	"context"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/worker"
)

// A task of the built-in issue tracker still queued by an older version is
// dropped quietly, never failed.
func TestRegisterRetired_OldTasksEndWithoutError(t *testing.T) {
	mux := asynq.NewServeMux()
	worker.RegisterRetired(mux)
	for _, typ := range []string{
		"issue:operator-email", "issue:slack-post", "issue:slack-dm",
		"scheduler:issue-slack-blank-sweep", "scheduler:issue-attachment-purge",
	} {
		if err := mux.ProcessTask(context.Background(), asynq.NewTask(typ, []byte(`{}`))); err != nil {
			t.Errorf("%s: %v", typ, err)
		}
	}
}
