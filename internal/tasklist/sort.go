package tasklist

import (
	"strconv"

	"openloc/internal/listsort"
)

type part = listsort.Part[Row]

// progressScale is the fixed-point scale of a task's progress: translated
// segments per million, integer division in both SQL and Go, so a cursor
// value matches the column exactly.
const progressScale = 1_000_000

// deadlineValue is the deadline as Unix microseconds, nil when there is none.
func deadlineValue(r Row) any {
	if !r.Deadline.Valid {
		return nil
	}
	return r.Deadline.Time.UnixMicro()
}

// progressValue is the share of translated segments, scaled by
// progressScale; nil when the job has no segment count yet.
func progressValue(r Row) any {
	if r.TotalCount == nil || *r.TotalCount == 0 {
		return nil
	}
	var done int64
	if r.TranslatedCount != nil {
		done = int64(*r.TranslatedCount)
	}
	return done * progressScale / int64(*r.TotalCount)
}

var (
	idPart = part{Expr: "%s", Column: "t.id", Cast: "bigint", Value: func(r Row) any { return r.ID }}
	// viewTaskPart tells apart the rows of a filtered view's tasks, whose id
	// is 0.
	viewTaskPart = part{Expr: "%s", Column: "t.view_task_id", Cast: "bigint", Value: func(r Row) any { return r.ViewTaskID }}
	// sortKeys: tasks without a deadline stay last in both directions; tasks
	// without a segment count sort as below 0 %.
	sortKeys = map[string][]part{
		"deadline": {
			{Expr: "(%s IS NULL)", Column: "t.deadline", Cast: "timestamptz", Value: deadlineValue, Nullable: true, Fixed: true},
			{Expr: "COALESCE(%s, 'infinity'::timestamptz)", Column: "t.deadline", Cast: "timestamptz", Value: deadlineValue, Nullable: true},
		},
		"project": {{Expr: "lower(%s)", Column: "t.project_name", Cast: "text", Value: func(r Row) any { return r.ProjectName }}},
		"words":   {{Expr: "%s", Column: "t.word_count", Cast: "bigint", Value: func(r Row) any { return int64(r.WordCount) }}},
		"progress": {{
			Expr:     "COALESCE(%s, -1)",
			Column:   "(COALESCE(t.translated_count, 0)::bigint * " + strconv.Itoa(progressScale) + " / NULLIF(t.total_count, 0))",
			Cast:     "bigint",
			Value:    progressValue,
			Nullable: true,
		}},
		"job": {idPart},
	}
	// defaultSort is the order without a sort parameter: the nearest deadline
	// first.
	defaultSort = []listsort.Level{{Key: "deadline"}}
)

// ParseSort reads the Tasks list's sort parameter: one key (deadline,
// project, words, progress or job), ascending or, with a leading "-",
// descending. Empty is the default order. Errors are client errors.
func ParseSort(raw string) ([]listsort.Level, error) {
	return listsort.Parse(raw, 1, func(key string) bool { _, ok := sortKeys[key]; return ok })
}

// fullOrder is the order of levels, then the newest job first and the newest
// filtered view task first, so each row has one place.
func fullOrder(levels []listsort.Level) []listsort.Ordered[Row] {
	if len(levels) == 0 {
		levels = defaultSort
	}
	return listsort.Order(levels, func(key string) []part { return sortKeys[key] },
		listsort.Ordered[Row]{Part: idPart, Desc: true}, listsort.Ordered[Row]{Part: viewTaskPart, Desc: true})
}

func signature(levels []listsort.Level) string {
	if len(levels) == 0 {
		levels = defaultSort
	}
	return listsort.Signature("t", levels)
}
