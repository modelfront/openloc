package auth

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
)

// settleQuerier records whether the attempt was settled (given back, or the
// count reset) on a live context.
type settleQuerier struct {
	db.Querier
	claim                   db.ClaimTOTPAttemptRow
	released                db.ReleaseTOTPAttemptParams
	releasedLive, resetLive bool
}

func (q *settleQuerier) ClaimTOTPAttempt(context.Context, int64) (db.ClaimTOTPAttemptRow, error) {
	return q.claim, nil
}

func (q *settleQuerier) ReleaseTOTPAttempt(ctx context.Context, p db.ReleaseTOTPAttemptParams) error {
	q.released = p
	q.releasedLive = ctx.Err() == nil
	return nil
}

func (q *settleQuerier) ResetTOTPFailures(ctx context.Context, _ int64) error {
	q.resetLive = ctx.Err() == nil
	return nil
}

// A check that fails because the client went away gives the attempt back
// all the same: the release does not run on the ended request's context.
func TestCountCodeTry_ReleasesAfterCancel(t *testing.T) {
	before := pgtype.Timestamptz{Time: time.Now().Add(-time.Minute), Valid: true}
	q := &settleQuerier{claim: db.ClaimTOTPAttemptRow{Claimed: 6, PrevLockedUntil: before}}
	h := &Handler{queries: q}
	ctx, cancel := context.WithCancel(context.Background())
	err := h.countCodeTry(ctx, db.User{ID: 1}, func() (bool, error) {
		cancel()
		return false, ctx.Err()
	})
	if err == nil {
		t.Fatal("countCodeTry: want the check's error")
	}
	if !q.releasedLive {
		t.Error("the attempt was released on a canceled context")
	}
	// The release gets what the claim answered, so it can restore the lock.
	want := db.ReleaseTOTPAttemptParams{ID: 1, Claimed: 6, PrevLockedUntil: before}
	if q.released != want {
		t.Errorf("released %+v, want %+v", q.released, want)
	}
}

// A right code whose request ends before the count is reset still resets it.
func TestCountCodeTry_ResetsAfterCancel(t *testing.T) {
	q := &settleQuerier{}
	h := &Handler{queries: q}
	ctx, cancel := context.WithCancel(context.Background())
	err := h.countCodeTry(ctx, db.User{ID: 1}, func() (bool, error) {
		cancel()
		return true, nil
	})
	if err != nil {
		t.Fatalf("countCodeTry: %v", err)
	}
	if !q.resetLive {
		t.Error("the count was reset on a canceled context")
	}
}
