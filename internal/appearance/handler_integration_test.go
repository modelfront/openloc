// Per-user appearance: defaults, upsert roundtrip, cross-user isolation (the
// setting is keyed by user, not tenant), and backend validation of custom
// palettes. Any authenticated role may read/write their own appearance.
package appearance_test

import (
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestIntegrationAppearance(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "Tenant")
	userA := testutil.SeedUserWithRole(t, q, tenant.ID, "a@test.com", "pass", "linguist")
	userB := testutil.SeedUserWithRole(t, q, tenant.ID, "b@test.com", "pass", "linguist")

	type resp struct {
		Data struct {
			LightPalette   string `json:"light_palette"`
			DarkPalette    string `json:"dark_palette"`
			CustomPalettes []struct {
				ID      string            `json:"id"`
				Name    string            `json:"name"`
				Mode    string            `json:"mode"`
				Anchors map[string]string `json:"anchors"`
			} `json:"custom_palettes"`
		} `json:"data"`
	}

	// New user → built-in defaults, empty customs. A linguist (no manager role)
	// can read their own appearance.
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, userA.ID, tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got resp
	testutil.DecodeJSON(t, rec, &got)
	if got.Data.LightPalette != "paper" || got.Data.DarkPalette != "dim" {
		t.Fatalf("expected defaults, got %+v", got.Data)
	}
	if len(got.Data.CustomPalettes) != 0 {
		t.Fatalf("expected no custom palettes, got %d", len(got.Data.CustomPalettes))
	}

	// Upsert: switch dark palette + add one custom palette.
	anchors := map[string]string{
		"bg": "#101014", "surface": "#17171c", "elevated": "#22222a", "border": "#33333c",
		"text": "#f5f5f7", "muted": "#a0a0aa", "accent": "#7c5cff",
	}
	body := map[string]any{
		"light_palette": "light-default",
		"dark_palette":  "custom-mine",
		"custom_palettes": []map[string]any{
			{"id": "custom-mine", "name": "Mine", "mode": "dark", "anchors": anchors},
		},
	}
	rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/appearance", body, userA.ID, tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)

	// Read back — persisted for user A.
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, userA.ID, tenant.ID, "linguist")
	testutil.DecodeJSON(t, rec, &got)
	if got.Data.DarkPalette != "custom-mine" || len(got.Data.CustomPalettes) != 1 {
		t.Fatalf("upsert not persisted: %+v", got.Data)
	}
	if got.Data.CustomPalettes[0].Anchors["accent"] != "#7c5cff" {
		t.Errorf("custom anchors not roundtripped: %+v", got.Data.CustomPalettes[0])
	}

	// Isolation: user B still sees defaults (appearance is per-user).
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, userB.ID, tenant.ID, "linguist")
	testutil.DecodeJSON(t, rec, &got)
	if got.Data.DarkPalette != "dim" || len(got.Data.CustomPalettes) != 0 {
		t.Errorf("user B leaked user A's appearance: %+v", got.Data)
	}

	// Validation: bad hex, bad mode, empty palette id → 400 (nothing persisted).
	bad := []map[string]any{
		{"light_palette": "", "dark_palette": "black-true", "custom_palettes": []any{}},
		{"light_palette": "light-default", "dark_palette": "x", "custom_palettes": []map[string]any{
			{"id": "c1", "name": "Bad hex", "mode": "dark", "anchors": map[string]string{
				"bg": "not-hex", "surface": "#17171c", "elevated": "#22222a", "border": "#33333c",
				"text": "#f5f5f7", "muted": "#a0a0aa", "accent": "#7c5cff"}}}},
		{"light_palette": "light-default", "dark_palette": "x", "custom_palettes": []map[string]any{
			{"id": "c2", "name": "Bad mode", "mode": "purple", "anchors": anchors}}},
	}
	for _, b := range bad {
		rec = testutil.DoRequestWithRole(t, router, "PUT", "/api/appearance", b, userA.ID, tenant.ID, "linguist")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}

	// The rejected writes left user A's saved appearance untouched.
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, userA.ID, tenant.ID, "linguist")
	testutil.DecodeJSON(t, rec, &got)
	if got.Data.LightPalette != "light-default" || got.Data.DarkPalette != "custom-mine" || len(got.Data.CustomPalettes) != 1 {
		t.Errorf("rejected PUT changed the saved appearance: %+v", got.Data)
	}
}

// An event theme is saved in event_palette only: it persists there, empty turns
// it off, and an event id in a light/dark slot (or a plain palette as the
// event) is refused without changing what is saved.
func TestIntegrationAppearanceEventPalette(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "Tenant")
	user := testutil.SeedUserWithRole(t, q, tenant.ID, "a@test.com", "pass", "linguist")

	type resp struct {
		Data struct {
			LightPalette string `json:"light_palette"`
			DarkPalette  string `json:"dark_palette"`
			EventPalette string `json:"event_palette"`
		} `json:"data"`
	}
	put := func(light, dark, event string) int {
		body := map[string]any{"light_palette": light, "dark_palette": dark, "event_palette": event, "custom_palettes": []any{}}
		return testutil.DoRequestWithRole(t, router, "PUT", "/api/appearance", body, user.ID, tenant.ID, "linguist").Code
	}
	get := func() resp {
		var got resp
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, user.ID, tenant.ID, "linguist")
		testutil.DecodeJSON(t, rec, &got)
		return got
	}

	if got := get(); got.Data.EventPalette != "" {
		t.Fatalf("a new user has event theme %q, want none", got.Data.EventPalette)
	}

	if code := put("paper", "dim", "halloween"); code != http.StatusOK {
		t.Fatalf("saving an event theme: status %d", code)
	}
	if got := get(); got.Data.EventPalette != "halloween" || got.Data.LightPalette != "paper" {
		t.Fatalf("event theme not saved: %+v", got.Data)
	}

	for _, c := range []struct{ light, dark, event string }{
		{"eltiemeso", "dim", ""},          // event theme as the light palette
		{"paper", "new-year", ""},         // event theme as the dark palette
		{"paper", "dim", "paper"},         // a plain palette as the event theme
		{"paper", "dim", "no-such-theme"}, // an unknown event theme
	} {
		if code := put(c.light, c.dark, c.event); code != http.StatusBadRequest {
			t.Errorf("put(%q, %q, %q): status %d, want 400", c.light, c.dark, c.event, code)
		}
	}
	if got := get(); got.Data.EventPalette != "halloween" {
		t.Errorf("a refused PUT changed the event theme: %+v", got.Data)
	}

	if code := put("paper", "dim", ""); code != http.StatusOK {
		t.Fatalf("turning the event theme off: status %d", code)
	}
	if got := get(); got.Data.EventPalette != "" {
		t.Errorf("event theme still %q after turning it off", got.Data.EventPalette)
	}
}

// Automatic event themes: on for a new user; a save that leaves event_auto
// out keeps it as it is (so an older client never turns it off); false turns
// it off and stays off. The turned-off occurrence persists, and a malformed
// one is refused without changing what is saved.
func TestIntegrationAppearanceEventAuto(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "Tenant")
	user := testutil.SeedUserWithRole(t, q, tenant.ID, "a@test.com", "pass", "linguist")

	type resp struct {
		Data struct {
			EventAuto    bool   `json:"event_auto"`
			EventAutoOff string `json:"event_auto_off"`
		} `json:"data"`
	}
	put := func(extra map[string]any) int {
		body := map[string]any{"light_palette": "paper", "dark_palette": "dim", "event_palette": "", "custom_palettes": []any{}}
		for k, v := range extra {
			body[k] = v
		}
		return testutil.DoRequestWithRole(t, router, "PUT", "/api/appearance", body, user.ID, tenant.ID, "linguist").Code
	}
	get := func() resp {
		var got resp
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/appearance", nil, user.ID, tenant.ID, "linguist")
		testutil.DecodeJSON(t, rec, &got)
		return got
	}

	if got := get(); !got.Data.EventAuto || got.Data.EventAutoOff != "" {
		t.Fatalf("a new user: %+v, want automatic on and nothing turned off", got.Data)
	}
	// First save, no event_auto in it: the new row starts with it on.
	if code := put(nil); code != http.StatusOK {
		t.Fatalf("first save: status %d", code)
	}
	if got := get(); !got.Data.EventAuto {
		t.Fatal("a first save without event_auto turned automatic event themes off")
	}

	if code := put(map[string]any{"event_auto": false, "event_auto_off": "halloween:2026"}); code != http.StatusOK {
		t.Fatalf("turning automatic off: status %d", code)
	}
	if got := get(); got.Data.EventAuto || got.Data.EventAutoOff != "halloween:2026" {
		t.Fatalf("not saved: %+v", got.Data)
	}
	// A later save without event_auto keeps it off.
	if code := put(map[string]any{"event_auto_off": "halloween:2026"}); code != http.StatusOK {
		t.Fatalf("save without event_auto: status %d", code)
	}
	if got := get(); got.Data.EventAuto {
		t.Error("a save without event_auto turned automatic event themes back on")
	}

	for _, bad := range []string{"halloween", "paper:2026", "halloween:26"} {
		if code := put(map[string]any{"event_auto_off": bad}); code != http.StatusBadRequest {
			t.Errorf("event_auto_off %q: status %d, want 400", bad, code)
		}
	}
	if got := get(); got.Data.EventAutoOff != "halloween:2026" {
		t.Errorf("a refused save changed event_auto_off: %+v", got.Data)
	}
}
