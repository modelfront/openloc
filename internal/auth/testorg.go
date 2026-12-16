package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// A test organization is made on first use, by any member of its
// organization, for trying OpenLoc. Its people are its organization's, with
// the same roles (the memberships_mirror_test trigger); its status, its
// read-only state and its Store access are its organization's.

// ErrNoTestOrg: the organization cannot have a test organization (a vendor
// org, the Playground, a test organization, or one not approved).
var ErrNoTestOrg = errors.New("this organization has no test organization")

// EnsureTestOrg returns the test organization of tenantID, made now when it
// has none, with the defaults of a new organization and its organization's
// people.
func EnsureTestOrg(ctx context.Context, pool *pgxpool.Pool, tenantID int64) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	q := db.New(tx)
	parent, err := q.LockTestOrgParent(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNoTestOrg
	}
	if err != nil {
		return 0, fmt.Errorf("lock organization: %w", err)
	}
	id, err := q.GetTestTenantID(ctx, tenantID)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("find test organization: %w", err)
	}
	tenant, err := createTenantWithSlugRetry(ctx, parent.Name+" test", func(slug string) (db.Tenant, error) {
		return q.CreateTestTenant(ctx, db.CreateTestTenantParams{Name: parent.Name, Slug: slug, TestOf: &tenantID})
	})
	if err != nil {
		return 0, fmt.Errorf("create test organization: %w", err)
	}
	if err := provisionDefaults(ctx, q, tenant.ID); err != nil {
		return 0, fmt.Errorf("provision test organization: %w", err)
	}
	if err := q.CopyTestMemberships(ctx, db.CopyTestMembershipsParams{TestTenantID: tenant.ID, TenantID: tenantID}); err != nil {
		return 0, fmt.Errorf("copy members: %w", err)
	}
	return tenant.ID, tx.Commit(ctx)
}

// HandleSelectTestOrg is HandleSelectOrg for the test organization of
// {tenantID}, made on first use. Any member of the organization may enter
// it. 404 when the caller is no member or the organization has none.
func (h *Handler) HandleSelectTestOrg(w http.ResponseWriter, r *http.Request) {
	userID := UserIDFromContext(r.Context())
	tenantID, err := httputil.ParseID(r, "tenantID")
	if err != nil {
		httputil.BadRequest(w, "invalid organization ID")
		return
	}
	if _, ok := h.memberOf(w, r, userID, tenantID); !ok {
		return
	}
	testID, err := EnsureTestOrg(r.Context(), h.pool, tenantID)
	if errors.Is(err, ErrNoTestOrg) {
		httputil.NotFound(w, "test organization")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "test organization not made", "test-org-create-failed", logging.TenantID(tenantID))
		httputil.ServerError(w, "create", "test organization")
		return
	}
	h.selectOrg(w, r, userID, testID)
}

// releaseMemberWork releases a member who leaves or is disabled from the
// org and from its test organization, if it has one: their segment holds
// end and releaseOrgWork runs in each. Returns how many tasks went back.
func releaseMemberWork(ctx context.Context, q db.Querier, tenantID, userID int64) (int64, error) {
	orgs := []int64{tenantID}
	testID, err := q.GetTestTenantID(ctx, tenantID)
	if err == nil {
		orgs = append(orgs, testID)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return 0, fmt.Errorf("find test organization: %w", err)
	}
	var n int64
	for _, org := range orgs {
		if err := q.DeleteUserHoldsInTenant(ctx, db.DeleteUserHoldsInTenantParams{TenantID: org, UserID: userID}); err != nil {
			return 0, fmt.Errorf("release segment holds: %w", err)
		}
		tasks, err := releaseOrgWork(ctx, q, org, userID)
		if err != nil {
			return 0, err
		}
		n += tasks
	}
	return n, nil
}

type testOrgKey struct{}

// InTestOrg is true when the tenant gate let the request into a test
// organization; the MCP server reads it to refuse its people tools.
func InTestOrg(ctx context.Context) bool {
	v, _ := ctx.Value(testOrgKey{}).(bool)
	return v
}

// testOrgPeoplePath are the routes that change who is in an organization
// and with which role: in a test organization they only read, as its people
// come from its organization. The /api/v1 twins are matched too.
var testOrgPeoplePath = regexp.MustCompile(`^/api/(v1/)?(invites(/.*)?|members/\d+(/(role|portal-rights|enable|disable|two-step/reset))?)$`)

// testOrgRequestAllowed refuses, in a test organization, a change of its
// people and its own delete: it goes when its organization goes.
func testOrgRequestAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	return !testOrgPeoplePath.MatchString(r.URL.Path) && !(r.Method == http.MethodDelete && r.URL.Path == "/api/tenants/current")
}

// MsgTestOrgPeople is the refusal of a change of people in a test
// organization, over REST and MCP.
const MsgTestOrgPeople = "This is a test organization: its people and their roles come from its organization. Change them there."

func writeTestOrgPeople(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusForbidden, "test_org_people", MsgTestOrgPeople)
}
