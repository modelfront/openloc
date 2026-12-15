package workflow_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/workflow"
)

// assigneeQuerier answers the two lookups CheckAssignee makes; any other call
// panics on the nil embedded interface.
type assigneeQuerier struct {
	db.Querier
	member    db.Membership
	memberErr error
	user      db.User
	userErr   error
}

func (q assigneeQuerier) GetMembership(context.Context, db.GetMembershipParams) (db.Membership, error) {
	return q.member, q.memberErr
}

func (q assigneeQuerier) GetUser(context.Context, int64) (db.User, error) {
	return q.user, q.userErr
}

// CheckAssignee answers a client error (400) for someone who may not hold the
// task, and passes a failed lookup on as a server error, never as a 400.
func TestCheckAssignee(t *testing.T) {
	active := db.User{ID: 5, IsActive: true}
	broken := errors.New("connection reset")
	for _, c := range []struct {
		name       string
		q          assigneeQuerier
		wantClient bool
		wantErr    bool
	}{
		{"an active, enabled member", assigneeQuerier{user: active}, false, false},
		{"no member of this org", assigneeQuerier{memberErr: pgx.ErrNoRows}, true, true},
		{"a disabled member", assigneeQuerier{member: db.Membership{DisabledAt: pgtype.Timestamptz{Valid: true}}, user: active}, true, true},
		{"a deactivated account", assigneeQuerier{user: db.User{ID: 5}}, true, true},
		{"the membership lookup fails", assigneeQuerier{memberErr: broken}, false, true},
		{"the user lookup fails", assigneeQuerier{userErr: broken}, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			u, err := workflow.CheckAssignee(context.Background(), c.q, 1, 5)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, want error %v", err, c.wantErr)
			}
			if _, client := httputil.AsClientError(err); client != c.wantClient {
				t.Errorf("err = %v: client error %v, want %v", err, client, c.wantClient)
			}
			if !c.wantErr && u.ID != active.ID {
				t.Errorf("user = %+v, want the assignee", u)
			}
		})
	}
}
