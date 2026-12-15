package mcp_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Configuration tools (register_config.go) over the real protocol: MT engines,
// AI routers and engines, MT routers, the step and workflow library, and the
// prompt preview. Previews change nothing and name their impact, confirms
// execute, and the owner/admin and write-access gates refuse. Another tenant's
// id is checked only where a test makes that tool call from asOwnerB.

// configFixture is the standard two-tenant setup plus the pool (to read
// deleted_at, which no live query returns) and a session per role, each
// opened on its first use.
type configFixture struct {
	*fixture
	t            *testing.T
	pool         *pgxpool.Pool
	pm           db.User
	sessOwner    *sdk.ClientSession
	sessManager  *sdk.ClientSession
	sessOwnerB   *sdk.ClientSession
	sessReadOnly *sdk.ClientSession
}

func newConfigFixture(t *testing.T) *configFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	srv := httptest.NewServer(apptest.NewTestRouter(pool))
	t.Cleanup(srv.Close)

	f := &fixture{q: q, url: srv.URL}
	f.tenantA = testutil.SeedTenant(t, q, "CfgTenantA")
	f.tenantB = testutil.SeedTenant(t, q, "CfgTenantB")
	f.ownerA = testutil.SeedUserWithRole(t, q, f.tenantA.ID, "cfg-a@test.com", "pass", "owner")
	f.linguistA = testutil.SeedUserWithRole(t, q, f.tenantA.ID, "cfg-l@test.com", "pass", "linguist")
	f.ownerB = testutil.SeedUserWithRole(t, q, f.tenantB.ID, "cfg-b@test.com", "pass", "owner")
	f.projectA = testutil.SeedProject(t, q, f.tenantA.ID, "Cfg Project", "en", []string{"de"})

	c := &configFixture{fixture: f, t: t, pool: pool}
	c.pm = testutil.SeedUserWithRole(t, q, f.tenantA.ID, "cfg-pm@test.com", "pass", "project_manager")
	return c
}

// session returns *s, first connecting it with a new token when it is nil.
// The session lives until the whole test ends, so a subtest may open one that
// a later subtest uses.
func (c *configFixture) session(t *testing.T, s **sdk.ClientSession, tenantID, userID int64, capability string) *sdk.ClientSession {
	t.Helper()
	if *s == nil {
		sess, err := dial(c.url, testutil.SeedAPIToken(t, c.q, tenantID, userID, capability, time.Hour))
		if err != nil {
			t.Fatalf("connect to /mcp: %v", err)
		}
		c.t.Cleanup(func() { _ = sess.Close() })
		*s = sess
	}
	return *s
}

func (c *configFixture) asOwner(t *testing.T) *sdk.ClientSession {
	t.Helper()
	return c.session(t, &c.sessOwner, c.tenantA.ID, c.ownerA.ID, auth.CapabilityWrite)
}

func (c *configFixture) asManager(t *testing.T) *sdk.ClientSession {
	t.Helper()
	return c.session(t, &c.sessManager, c.tenantA.ID, c.pm.ID, auth.CapabilityWrite)
}

func (c *configFixture) asOwnerB(t *testing.T) *sdk.ClientSession {
	t.Helper()
	return c.session(t, &c.sessOwnerB, c.tenantB.ID, c.ownerB.ID, auth.CapabilityWrite)
}

func (c *configFixture) asReadOnly(t *testing.T) *sdk.ClientSession {
	t.Helper()
	return c.session(t, &c.sessReadOnly, c.tenantA.ID, c.ownerA.ID, auth.CapabilityRead)
}

// refresh gives each write role a new token on its next use. The MCP
// endpoint rate-limits per token (burst 20), so a long scenario starts a new
// phase with fresh sessions.
func (c *configFixture) refresh(t *testing.T) {
	t.Helper()
	c.sessOwner, c.sessManager, c.sessOwnerB = nil, nil, nil
}

// softDeleted reports whether a row still exists and carries deleted_at.
func (c *configFixture) softDeleted(t *testing.T, table string, id int64) bool {
	t.Helper()
	var deleted bool
	err := c.pool.QueryRow(context.Background(),
		"SELECT deleted_at IS NOT NULL FROM "+table+" WHERE id = $1", id).Scan(&deleted)
	if err != nil {
		t.Fatalf("read %s %d: %v", table, id, err)
	}
	return deleted
}

// cfgPreviewOnly runs the first call of a guarded tool and returns its preview.
func cfgPreviewOnly(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) guardedOut {
	t.Helper()
	var g guardedOut
	if isErr, text := callTool(t, s, tool, args, &g); isErr {
		t.Fatalf("%s preview: %s", tool, text)
	}
	if g.Status != "needs_confirmation" || g.Preview == nil || g.ConfirmToken == "" {
		t.Fatalf("%s: want a preview with a token, got %+v", tool, g)
	}
	return g
}

func cfgEffectsContain(g guardedOut, sub string) bool {
	for _, e := range g.Preview.Effects {
		if strings.Contains(e, sub) {
			return true
		}
	}
	return false
}

// cfgMustRefuse asserts a call is a tool error whose text contains want.
func cfgMustRefuse(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any, want string) {
	t.Helper()
	isErr, text := callTool(t, s, tool, args, nil)
	if !isErr {
		t.Fatalf("%s was accepted, want a refusal containing %q", tool, want)
	}
	if !strings.Contains(text, want) {
		t.Errorf("%s refusal = %q, want it to contain %q", tool, text, want)
	}
}

// cfgMustNotFind asserts another tenant's id reads as not found, for the preview
// of a guarded tool as much as for a plain read.
func cfgMustNotFind(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) {
	t.Helper()
	isErr, text := callTool(t, s, tool, args, nil)
	if !isErr {
		t.Fatalf("%s reached another tenant's data", tool)
	}
	assertOpaqueNotFound(t, text)
}
