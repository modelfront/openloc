package mcp_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// operatorEmail is the platform operator's address, the one the servers of
// the operator tests name with WireOperators.
const operatorEmail = "ops@test.com"

// operatorWorld is two customer orgs and the operator's own org, for tests of
// tools that only the platform operators may use.
type operatorWorld struct {
	q         db.Querier
	pool      *pgxpool.Pool
	tenantA   db.Tenant
	ownerA    db.User
	linguistA db.User
	bTenant   db.Tenant
	ownerB    db.User
	opsOrg    db.Tenant // the operator's own org
	op        db.User   // the platform operator, an owner of opsOrg
}

func newOperatorWorld(t *testing.T) *operatorWorld {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	w := &operatorWorld{q: q, pool: pool}
	w.tenantA = testutil.SeedTenant(t, q, "McpTenantA")
	w.ownerA = testutil.SeedUserWithRole(t, q, w.tenantA.ID, "mcp-a@test.com", "pass", "owner")
	w.linguistA = testutil.SeedUserWithRole(t, q, w.tenantA.ID, "mcp-l@test.com", "pass", "linguist")
	w.bTenant = testutil.SeedTenant(t, q, "McpOperatorB")
	w.ownerB = testutil.SeedUserWithRole(t, q, w.bTenant.ID, "mcp-ib@test.com", "pass", "owner")
	w.opsOrg = testutil.SeedTenant(t, q, "McpOps")
	w.op = testutil.SeedUserWithRole(t, q, w.opsOrg.ID, operatorEmail, "pass", "owner")
	return w
}

// refused reports whether a call fails, as a tool error or, for a tool the
// caller's server does not list, a protocol error.
func refused(t *testing.T, s *sdk.ClientSession, name string, args map[string]any) bool {
	t.Helper()
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	return err != nil || res.IsError
}
