package worker

import (
	"context"

	"github.com/hibiken/asynq"

	"openloc/internal/logging"
)

// retiredTasks are task types no handler serves: the built-in issue
// tracker's Slack posts, direct messages, assignee email, Slack blank sweep
// and attachment file purge.
var retiredTasks = []string{
	"issue:operator-email", "issue:slack-post", "issue:slack-dm",
	"scheduler:issue-slack-blank-sweep", "scheduler:issue-attachment-purge",
}

// RegisterRetired ends those tasks without error. One still queued by an
// older version finds no handler otherwise, and is retried for years.
func RegisterRetired(mux *asynq.ServeMux) {
	for _, typ := range retiredTasks {
		mux.HandleFunc(typ, func(ctx context.Context, t *asynq.Task) error {
			logging.Info(ctx, "dropped a built-in issue tracker task", "issue-task-dropped", logging.TaskType(t.Type()))
			return nil
		})
	}
}
