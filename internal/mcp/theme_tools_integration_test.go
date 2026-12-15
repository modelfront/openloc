// Theme tools over the real protocol: get_appearance,
// upsert_custom_palette, set_active_palette, delete_custom_palette.
//
// These are the only USER-scoped tools in the package, so the isolation test
// here checks a different axis from the rest of the suite: not "can tenant A
// see tenant B", but "can user A see user B" — two users in the SAME tenant
// must not see each other's palettes.
package mcp_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mcp"
	"openloc/internal/testutil"
)

type paletteView struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Mode    string            `json:"mode"`
	Builtin bool              `json:"builtin"`
	Anchors map[string]string `json:"anchors"`
}

type appearanceOut struct {
	LightPalette    string        `json:"light_palette"`
	DarkPalette     string        `json:"dark_palette"`
	EventPalette    string        `json:"event_palette"`
	CustomPalettes  []paletteView `json:"custom_palettes"`
	BuiltinPalettes []paletteView `json:"builtin_palettes"`
}

// darkAnchors is a valid 7-role dark palette.
func darkAnchors() map[string]any {
	return map[string]any{
		"bg": "#0b1020", "surface": "#121a33", "elevated": "#1b2547", "border": "#2a3660",
		"text": "#eef2ff", "muted": "#93a1c9", "accent": "#5b8cff",
	}
}

// TestIntegrationMCPThemeTools runs every theme case on one fixture. The
// tools are user-scoped, so each case gets its own owner and linguist in
// tenant A, with a read token for the owner: no case sees another's palettes.
func TestIntegrationMCPThemeTools(t *testing.T) {
	f := newFixture(t)
	for i, c := range []struct {
		name string
		run  func(*testing.T, *fixture)
	}{
		{"GetAppearanceDefaults", themeGetAppearanceDefaults},
		{"UpsertAndActivatePalette", themeUpsertAndActivatePalette},
		{"PaletteValidation", themePaletteValidation},
		{"SetActivePalette", themeSetActivePalette},
		{"ThemeToolsKeepEventTheme", themeThemeToolsKeepEventTheme},
		{"DeleteCustomPalette", themeDeleteCustomPalette},
		{"ThemeIsPerUser", themeThemeIsPerUser},
		{"ThemeWritesNeedWriteToken", themeThemeWritesNeedWriteToken},
	} {
		t.Run(c.name, func(t *testing.T) {
			uf := *f
			uf.ownerA = testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, fmt.Sprintf("theme-owner-%d@test.com", i), "pass", "owner")
			uf.linguistA = testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, fmt.Sprintf("theme-linguist-%d@test.com", i), "pass", "linguist")
			uf.tokenA = testutil.SeedAPIToken(t, f.q, f.tenantA.ID, uf.ownerA.ID, auth.CapabilityRead, time.Hour)
			c.run(t, &uf)
		})
	}
}

func themeGetAppearanceDefaults(t *testing.T, f *fixture) {
	// A read token is enough: get_appearance is not a write.
	s := connect(t, f.url, f.tokenA)

	var out appearanceOut
	if isErr, text := callTool(t, s, "openloc_get_appearance", map[string]any{}, &out); isErr {
		t.Fatalf("get_appearance failed: %s", text)
	}
	// Brand-new user has no row at all; that is a default, not an error.
	if out.LightPalette != "paper" || out.DarkPalette != "dim" {
		t.Errorf("defaults wrong: light=%q dark=%q", out.LightPalette, out.DarkPalette)
	}
	if len(out.CustomPalettes) != 0 {
		t.Errorf("fresh user has customs: %+v", out.CustomPalettes)
	}
	// Built-ins are the reason this tool exists in read form — without their
	// anchors a model has to invent colours instead of deriving from one.
	if len(out.BuiltinPalettes) != 9 {
		t.Fatalf("want 9 builtins, got %d", len(out.BuiltinPalettes))
	}
	var paper *paletteView
	for i := range out.BuiltinPalettes {
		if out.BuiltinPalettes[i].ID == "paper" {
			paper = &out.BuiltinPalettes[i]
		}
	}
	if paper == nil {
		t.Fatal("paper missing from builtins")
	}
	if paper.Anchors["bg"] != "#faf9f7" || len(paper.Anchors) != 7 {
		t.Errorf("paper anchors not exposed in full: %+v", paper.Anchors)
	}
	if !paper.Builtin {
		t.Error("builtin flag not set on a built-in palette")
	}
}

func themeUpsertAndActivatePalette(t *testing.T, f *fixture) {
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var out appearanceOut
	if isErr, text := callTool(t, s, "openloc_upsert_custom_palette", map[string]any{
		"id": "midnight", "name": "Midnight", "mode": "dark",
		"anchors": darkAnchors(), "activate": true,
	}, &out); isErr {
		t.Fatalf("upsert failed: %s", text)
	}
	if len(out.CustomPalettes) != 1 || out.CustomPalettes[0].ID != "midnight" {
		t.Fatalf("palette not stored: %+v", out.CustomPalettes)
	}
	if out.CustomPalettes[0].Builtin {
		t.Error("a custom palette must never be flagged builtin — that would make it undeletable")
	}
	// activate=true applies to the palette's OWN mode and leaves the other one
	// alone, so asking for a dark theme doesn't change light.
	if out.DarkPalette != "midnight" {
		t.Errorf("activate did not switch dark: %q", out.DarkPalette)
	}
	if out.LightPalette != "paper" {
		t.Errorf("activate touched the other mode: light=%q", out.LightPalette)
	}

	// Same id again = wholesale replace, not a second entry.
	anchors := darkAnchors()
	anchors["accent"] = "#ff0088"
	if isErr, text := callTool(t, s, "openloc_upsert_custom_palette", map[string]any{
		"id": "midnight", "name": "Midnight II", "mode": "dark", "anchors": anchors,
	}, &out); isErr {
		t.Fatalf("replace failed: %s", text)
	}
	if len(out.CustomPalettes) != 1 {
		t.Fatalf("replace created a duplicate: %+v", out.CustomPalettes)
	}
	if out.CustomPalettes[0].Name != "Midnight II" || out.CustomPalettes[0].Anchors["accent"] != "#ff0088" {
		t.Errorf("replace did not overwrite: %+v", out.CustomPalettes[0])
	}
}

func themePaletteValidation(t *testing.T, f *fixture) {
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	badHex := darkAnchors()
	badHex["bg"] = "navy" // not #rrggbb

	missing := darkAnchors()
	delete(missing, "muted")

	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"bad hex", map[string]any{
			"id": "x", "name": "X", "mode": "dark", "anchors": badHex}, "hex"},
		{"bad mode", map[string]any{
			"id": "x", "name": "X", "mode": "purple", "anchors": darkAnchors()}, "light or dark"},
		// Caught by the JSON SCHEMA, not by appearance.ValidatePalette: ThemeAnchors
		// is a struct with 7 required fields, so the protocol rejects this before
		// any Go validation runs — earlier and more precise for a model than a
		// generic "missing colors". The Go check still guards the REST path, where
		// anchors arrive as a free-form map.
		{"missing anchor", map[string]any{
			"id": "x", "name": "X", "mode": "dark", "anchors": missing}, "muted"},
		{"empty name", map[string]any{
			"id": "x", "name": "  ", "mode": "dark", "anchors": darkAnchors()}, "id and a name"},
		// Shadowing a built-in id would make the built-in unreachable in the
		// picker and confuse resolution on both sides.
		{"builtin id", map[string]any{
			"id": "dim", "name": "Mine", "mode": "dark", "anchors": darkAnchors()}, "built-in"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out appearanceOut
			isErr, text := callTool(t, s, "openloc_upsert_custom_palette", tc.args, &out)
			if !isErr {
				t.Fatalf("expected rejection, got %+v", out)
			}
			if !strings.Contains(strings.ToLower(text), strings.ToLower(tc.want)) {
				t.Errorf("error %q does not mention %q", text, tc.want)
			}
		})
	}

	// Nothing was persisted by any of the rejected calls.
	var out appearanceOut
	if isErr, text := callTool(t, s, "openloc_get_appearance", map[string]any{}, &out); isErr {
		t.Fatalf("get_appearance failed: %s", text)
	}
	if len(out.CustomPalettes) != 0 {
		t.Errorf("a rejected upsert still wrote something: %+v", out.CustomPalettes)
	}
}

func themeSetActivePalette(t *testing.T, f *fixture) {
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var out appearanceOut
	// Switching to a built-in needs no custom palette at all.
	if isErr, text := callTool(t, s, "openloc_set_active_palette", map[string]any{
		"light_palette": "mist",
	}, &out); isErr {
		t.Fatalf("set light failed: %s", text)
	}
	if out.LightPalette != "mist" || out.DarkPalette != "dim" {
		t.Errorf("omitted mode should be untouched: %+v", out)
	}

	// An id that resolves to nothing must fail loudly rather than silently
	// falling back to the default the way the UI would.
	if isErr, text := callTool(t, s, "openloc_set_active_palette", map[string]any{
		"dark_palette": "nope",
	}, &out); !isErr {
		t.Error("unknown palette id was accepted")
	} else if !strings.Contains(text, "nope") {
		t.Errorf("error should name the missing id: %q", text)
	}

	// Mode mismatch: a light palette cannot be the dark one.
	if isErr, text := callTool(t, s, "openloc_set_active_palette", map[string]any{
		"dark_palette": "paper",
	}, &out); !isErr {
		t.Error("light palette accepted as the dark one")
	} else if !strings.Contains(text, "light") {
		t.Errorf("error should explain the mode clash: %q", text)
	}

	// Neither field given is a caller mistake worth naming.
	if isErr, _ := callTool(t, s, "openloc_set_active_palette", map[string]any{}, &out); !isErr {
		t.Error("empty set_active_palette was accepted")
	}
}

// The theme tools never pick an event theme: one is refused as the light or
// dark palette, and the event theme the user picked in Settings survives
// the tools' saves.
func themeThemeToolsKeepEventTheme(t *testing.T, f *fixture) {
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	off := false
	if _, err := f.q.UpsertUserAppearance(context.Background(), db.UpsertUserAppearanceParams{
		UserID: f.ownerA.ID, LightPalette: "paper", DarkPalette: "dim",
		EventPalette: "halloween", EventAuto: &off, EventAutoOff: "new-year:2026", CustomPalettes: []byte("[]"),
	}); err != nil {
		t.Fatalf("seed appearance: %v", err)
	}

	var out appearanceOut
	if isErr, text := callTool(t, s, "openloc_set_active_palette", map[string]any{
		"dark_palette": "halloween",
	}, &out); !isErr {
		t.Error("event theme accepted as the dark palette")
	} else if !strings.Contains(text, "event theme") {
		t.Errorf("error should say it is an event theme: %q", text)
	}

	if isErr, text := callTool(t, s, "openloc_set_active_palette", map[string]any{
		"dark_palette": "graphite",
	}, &out); isErr {
		t.Fatalf("set dark failed: %s", text)
	}
	if out.DarkPalette != "graphite" || out.EventPalette != "halloween" {
		t.Errorf("event theme lost by a theme tool save: %+v", out)
	}
	saved, err := f.q.GetUserAppearance(context.Background(), f.ownerA.ID)
	if err != nil {
		t.Fatalf("read appearance: %v", err)
	}
	if saved.EventAuto || saved.EventAutoOff != "new-year:2026" {
		t.Errorf("automatic event theme settings lost by a theme tool save: auto=%v off=%q", saved.EventAuto, saved.EventAutoOff)
	}
}

func themeDeleteCustomPalette(t *testing.T, f *fixture) {
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var out appearanceOut
	if isErr, text := callTool(t, s, "openloc_upsert_custom_palette", map[string]any{
		"id": "doomed", "name": "Doomed", "mode": "dark",
		"anchors": darkAnchors(), "activate": true,
	}, &out); isErr {
		t.Fatalf("upsert failed: %s", text)
	}
	if out.DarkPalette != "doomed" {
		t.Fatalf("precondition: palette should be active, got %q", out.DarkPalette)
	}

	if isErr, text := confirmedCall(t, s, "openloc_delete_custom_palette", map[string]any{
		"id": "doomed",
	}, &out); isErr {
		t.Fatalf("delete failed: %s", text)
	}
	if len(out.CustomPalettes) != 0 {
		t.Errorf("palette survived delete: %+v", out.CustomPalettes)
	}
	// Deleting the LIVE palette must not leave the row pointing at a dead id —
	// the user would get the fallback anyway, so store it explicitly.
	if out.DarkPalette != "dim" {
		t.Errorf("active palette not reset to the default after deleting it: %q", out.DarkPalette)
	}

	// Built-ins are not deletable.
	if isErr, text := callTool(t, s, "openloc_delete_custom_palette", map[string]any{
		"id": "paper",
	}, &out); !isErr {
		t.Error("built-in palette was deleted")
	} else if !strings.Contains(text, "built-in") {
		t.Errorf("error should say it is built-in: %q", text)
	}

	// Deleting something absent names the id — it's the caller's own data, so
	// there is nothing to hide behind a generic not-found.
	if isErr, text := callTool(t, s, "openloc_delete_custom_palette", map[string]any{
		"id": "ghost",
	}, &out); !isErr {
		t.Error("deleting a missing palette succeeded")
	} else if !strings.Contains(text, "ghost") {
		t.Errorf("error should name the id: %q", text)
	}
}

// themeThemeIsPerUser is the isolation test for this tool family.
// The table is keyed by user_id, NOT tenant_id, so the boundary that
// matters is between two users — and here they are in the SAME tenant, which is
// the case a tenant-scoped check would miss entirely.
func themeThemeIsPerUser(t *testing.T, f *fixture) {
	owner := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
	linguist := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.linguistA.ID))

	var out appearanceOut
	if isErr, text := callTool(t, owner, "openloc_upsert_custom_palette", map[string]any{
		"id": "owners-own", "name": "Owner's own", "mode": "dark",
		"anchors": darkAnchors(), "activate": true,
	}, &out); isErr {
		t.Fatalf("owner upsert failed: %s", text)
	}

	// The linguist — same tenant — sees their own untouched defaults.
	var ling appearanceOut
	if isErr, text := callTool(t, linguist, "openloc_get_appearance", map[string]any{}, &ling); isErr {
		t.Fatalf("linguist get_appearance failed: %s", text)
	}
	if len(ling.CustomPalettes) != 0 {
		t.Errorf("linguist can see another user's palettes: %+v", ling.CustomPalettes)
	}
	if ling.DarkPalette != "dim" {
		t.Errorf("another user's activation leaked: dark=%q", ling.DarkPalette)
	}

	// And the linguist cannot delete the owner's palette even by guessing its
	// id — there is no id parameter that crosses users.
	if isErr, _ := callTool(t, linguist, "openloc_delete_custom_palette", map[string]any{
		"id": "owners-own",
	}, &ling); !isErr {
		t.Error("linguist deleted another user's palette")
	}

	var still appearanceOut
	if isErr, _ := callTool(t, owner, "openloc_get_appearance", map[string]any{}, &still); isErr {
		t.Fatal("owner get_appearance failed")
	}
	if len(still.CustomPalettes) != 1 {
		t.Errorf("owner's palette was affected by another user: %+v", still.CustomPalettes)
	}
}

// A read-capability token must not be able to restyle anything: the writes are
// gated by requireWrite even though they are not manager-gated.
func themeThemeWritesNeedWriteToken(t *testing.T, f *fixture) {
	s := connect(t, f.url, f.tokenA) // read-only

	var out appearanceOut
	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"openloc_upsert_custom_palette", map[string]any{
			"id": "x", "name": "X", "mode": "dark", "anchors": darkAnchors()}},
		{"openloc_set_active_palette", map[string]any{"dark_palette": "graphite"}},
		{"openloc_delete_custom_palette", map[string]any{"id": "x"}},
	} {
		isErr, text := callTool(t, s, tc.tool, tc.args, &out)
		if !isErr {
			t.Errorf("%s succeeded with a read-only token", tc.tool)
			continue
		}
		if !strings.Contains(text, "write") {
			t.Errorf("%s: error should explain the write gate, got %q", tc.tool, text)
		}
	}
}

// appearanceReader answers GetUserAppearance with err and fails the test on
// any save; any other query panics through the nil embedded Querier.
type appearanceReader struct {
	db.Querier
	t   *testing.T
	err error
}

func (q appearanceReader) GetUserAppearance(context.Context, int64) (db.GetUserAppearanceRow, error) {
	return db.GetUserAppearanceRow{}, q.err
}

func (q appearanceReader) UpsertUserAppearance(context.Context, db.UpsertUserAppearanceParams) (db.UpsertUserAppearanceRow, error) {
	q.t.Error("saved over a row it could not read")
	return db.UpsertUserAppearanceRow{}, nil
}

// A theme tool that cannot read the caller's row fails; it never saves the
// defaults over it (custom palettes, event theme settings).
func TestThemeToolsDoNotSaveOverAnUnreadRow(t *testing.T) {
	ctx := auth.WithWriteGrant(auth.WithClaims(context.Background(), &auth.Claims{TenantID: 1, UserID: 7, Role: "owner"}))
	b := mcp.NewDirectBackend(appearanceReader{t: t, err: errors.New("connection reset")})
	if _, err := b.SetActivePalette(ctx, mcp.SetActivePaletteIn{DarkPalette: "graphite"}); err == nil {
		t.Error("set_active_palette succeeded on a row it could not read")
	}
}
