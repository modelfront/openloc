package invite_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
)

// inviteRouter is the app's router sending its email through sender.
func inviteRouter(pool *pgxpool.Pool, sender notification.Sender) chi.Router {
	return api.NewRouter(api.Deps{
		Queries:     db.New(pool),
		DB:          pool,
		JWTSecret:   testutil.TestJWTSecret,
		BaseURL:     "http://localhost:5173",
		EmailSender: sender,
	})
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func pendingInviteFor(t *testing.T, q db.Querier, tenantID int64, email string) (db.Invite, bool) {
	t.Helper()
	inv, err := q.GetPendingInviteByEmailAndTenant(context.Background(), db.GetPendingInviteByEmailAndTenantParams{Email: email, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Invite{}, false
	}
	if err != nil {
		t.Fatalf("get pending invite: %v", err)
	}
	return inv, true
}

// TestIntegrationInviteRefusedWithoutEmail: on a server with no email set up
// (the console sender only logs), an invite and a resend are refused with
// email_unavailable, and nothing is saved, so nobody waits for an email that
// never comes. Adding a customer of the organization to the team needs no
// email and still works.
func TestIntegrationInviteRefusedWithoutEmail(t *testing.T) {
	for name, sender := range map[string]notification.Sender{
		"console sender": &notification.ConsoleSender{},
		"no sender":      nil,
	} {
		t.Run(name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			router := inviteRouter(pool, sender)
			tenant := testutil.SeedTenant(t, q, "NoMailCorp")
			owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")

			rec := testutil.DoRequestWithRole(t, router, "POST", "/api/invites",
				map[string]string{"email": "new@test.com", "role": "linguist"}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
			var body errorBody
			testutil.DecodeJSON(t, rec, &body)
			if body.Error.Code != "email_unavailable" || !strings.Contains(body.Error.Message, "self-hosting guide") {
				t.Errorf("error = %+v, want email_unavailable pointing to the self-hosting guide", body.Error)
			}
			if _, ok := pendingInviteFor(t, q, tenant.ID, "new@test.com"); ok {
				t.Error("an invite was saved although no email can go out")
			}

			seeded := seedInvite(t, q, tenant.ID, owner.ID, "old@test.com", "linguist")
			rec = testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/invites/%d/resend", seeded.ID), nil, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
			testutil.DecodeJSON(t, rec, &body)
			if body.Error.Code != "email_unavailable" {
				t.Errorf("resend error code = %q, want email_unavailable", body.Error.Code)
			}
			if got := getInvite(t, q, tenant.ID, seeded.ID); got.Token != seeded.Token {
				t.Error("a refused resend changed the invite's link")
			}

			customer := testutil.SeedUserWithRole(t, q, tenant.ID, "customer@test.com", "pass", "customer")
			rec = testutil.DoRequestWithRole(t, router, "POST", "/api/invites",
				map[string]string{"email": "customer@test.com", "role": "linguist"}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusOK)
			var moved struct {
				Data struct {
					Moved  bool  `json:"moved"`
					UserID int64 `json:"user_id"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &moved)
			if !moved.Data.Moved || moved.Data.UserID != customer.ID {
				t.Errorf("answer = %+v, want the customer moved to the team", moved.Data)
			}
		})
	}
}

// TestIntegrationInviteEmailFailedIsReported: when the email server fails,
// the invite stays saved but the caller is told with invite_email_failed and
// the address, instead of a success; a failed resend says the same and keeps
// the old link.
func TestIntegrationInviteEmailFailedIsReported(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := inviteRouter(pool, &fakeSender{fail: errors.New("535 authentication failed")})
	tenant := testutil.SeedTenant(t, q, "BadMailCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/invites",
		map[string]string{"email": "new@test.com", "role": "linguist"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadGateway)
	var body errorBody
	testutil.DecodeJSON(t, rec, &body)
	if body.Error.Code != "invite_email_failed" || !strings.Contains(body.Error.Message, "new@test.com") || !strings.Contains(body.Error.Message, "saved") {
		t.Errorf("error = %+v, want invite_email_failed saying the invite to new@test.com is saved", body.Error)
	}
	inv, ok := pendingInviteFor(t, q, tenant.ID, "new@test.com")
	if !ok {
		t.Fatal("the invite was not saved")
	}

	rec = testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/invites/%d/resend", inv.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadGateway)
	testutil.DecodeJSON(t, rec, &body)
	if body.Error.Code != "invite_email_failed" || !strings.Contains(body.Error.Message, "new@test.com") {
		t.Errorf("resend error = %+v, want invite_email_failed naming new@test.com", body.Error)
	}
	if got := getInvite(t, q, tenant.ID, inv.ID); got.Token != inv.Token {
		t.Error("a failed resend changed the invite's link")
	}
}
