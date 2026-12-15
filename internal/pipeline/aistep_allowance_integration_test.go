package pipeline_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
)

// dayLeft is a day's allowance with room for takes more batches.
type dayLeft struct{ takes int }

func (d *dayLeft) Take(context.Context, int64) (bool, error) {
	if d.takes == 0 {
		return false, nil
	}
	d.takes--
	return true, nil
}

func (d *dayLeft) HasRoom(context.Context) (bool, error) { return d.takes > 0, nil }

func (*dayLeft) GiveBack(context.Context, int64) {}

type oneDay struct{ day planlimit.DayWords }

func (o oneDay) BulkWords(context.Context, int64) (planlimit.DayWords, error) { return o.day, nil }

// commentJob is a comment-only step's job with three segments that have
// text, at positions 0, 1 and 2; the model reads them as 1, 2 and 3.
func commentJob(t *testing.T) (*commentEnv, []db.Translation) {
	t.Helper()
	c := newCommentEnv(t)
	ctx := context.Background()
	if _, err := c.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour le monde', origin = 'mt' WHERE id = $1`, c.tr.ID); err != nil {
		t.Fatal(err)
	}
	rows := []db.Translation{c.tr}
	for i, source := range []string{"Save the file", "Open the file"} {
		tr := testutil.SeedTranslation(t, c.q, testutil.SeedSegment(t, c.q, c.file.ID, source, int32(i+1)).ID, "fr", db.TranslationStatusApproved)
		if _, err := c.pool.Exec(ctx, `UPDATE translations SET active_text = 'Texte' WHERE id = $1`, tr.ID); err != nil {
			t.Fatal(err)
		}
		rows = append(rows, tr)
	}
	return c, rows
}

// A comment-only step leaves nothing on a segment it reviewed, so a run that
// waits says how far it got, and the run that goes on starts after that
// segment. With the day's allowance used, nothing is sent and the run waits.
func TestIntegrationRunAIStep_CommentOnlyGoesOnAfterAWait(t *testing.T) {
	c, rows := commentJob(t)
	ctx := context.Background()

	c.svc.SetAllowance(oneDay{&dayLeft{}})
	res, err := c.svc.RunAIStep(ctx, c.tenant.ID, c.jobID, nil)
	if !errors.Is(err, planlimit.ErrWaits) {
		t.Fatalf("with the day's allowance used: err = %v, want planlimit.ErrWaits", err)
	}
	if len(c.sent) != 0 || res.Reviewed != (pipeline.Reviewed{}) {
		t.Fatalf("sent %v, reviewed %+v; want nothing sent and nothing reviewed", c.sent, res.Reviewed)
	}

	// A run that goes on and finds the day used again waits again, at the
	// same place.
	second := pipeline.Reviewed{TranslationID: rows[1].ID, Position: 1}
	res, err = c.svc.RunAIStep(pipeline.WithReviewed(ctx, second), c.tenant.ID, c.jobID, nil)
	if !errors.Is(err, planlimit.ErrWaits) || len(c.sent) != 0 || res.Reviewed != second {
		t.Fatalf("going on with the day still used: err %v, sent %v, reviewed %+v; want planlimit.ErrWaits, nothing sent, the same place", err, c.sent, res.Reviewed)
	}

	c.svc.SetAllowance(oneDay{&dayLeft{takes: 1}})
	res, err = c.svc.RunAIStep(pipeline.WithReviewed(ctx, second), c.tenant.ID, c.jobID, nil)
	if err != nil {
		t.Fatalf("the run that goes on: %v", err)
	}
	third := pipeline.Reviewed{TranslationID: rows[2].ID, Position: 2}
	if got := strings.Join(c.sent, ","); got != "3" || res.Total != 1 || res.Reviewed != third {
		t.Fatalf("sent %q, total %d, reviewed %+v; want only segment 3, total 1, reviewed %+v", got, res.Total, res.Reviewed, third)
	}
	// The run's summary says why it left the first two out.
	want := []pipeline.AIStepSkip{{Reason: pipeline.AISkipReviewedEarlier, Count: 2}}
	if !reflect.DeepEqual(res.Skipped, want) {
		t.Errorf("Skipped = %+v, want %+v", res.Skipped, want)
	}
}

// People work in a job while it waits, so the list is not the same the next
// day. The run still goes on after the segment it reviewed last: a segment
// before it that lost its text moves nothing, and when the reviewed segment
// itself lost its text the run goes on from its place.
func TestIntegrationRunAIStep_CommentOnlyGoesOnAfterTheListChanged(t *testing.T) {
	for name, cleared := range map[string]int{"a segment before the reviewed one lost its text": 0, "the reviewed segment lost its text": 1} {
		t.Run(name, func(t *testing.T) {
			c, rows := commentJob(t)
			ctx := context.Background()
			if _, err := c.pool.Exec(ctx, `UPDATE translations SET active_text = NULL WHERE id = $1`, rows[cleared].ID); err != nil {
				t.Fatal(err)
			}
			second := pipeline.Reviewed{TranslationID: rows[1].ID, Position: 1}
			res, err := c.svc.RunAIStep(pipeline.WithReviewed(ctx, second), c.tenant.ID, c.jobID, nil)
			if err != nil {
				t.Fatalf("the run that goes on: %v", err)
			}
			if got := strings.Join(c.sent, ","); got != "3" || res.Total != 1 {
				t.Fatalf("sent %q, total %d; want only segment 3", got, res.Total)
			}
		})
	}
}
