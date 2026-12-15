package database_test

import (
	"testing"

	"github.com/pressly/goose/v3"
)

const (
	verBeforeEventThemes = int64(20261201143936)
	verEventThemes       = int64(20261202110115)
)

// TestMigrationEventThemes verifies migration 20261202110115: it adds the
// event theme columns (automatic on by default), and a custom palette saved
// earlier under an id the event themes now take (an MCP caller picks its own
// ids) is renamed, with the light/dark choice that named it, so the user's
// saves keep passing the built-in id check. Other palettes stay as they are.
func TestMigrationEventThemes(t *testing.T) {
	sqldb := setupDB(t)
	dir := migrationsDir()
	f := &routerFixture{t: t, db: sqldb}

	if err := goose.UpTo(sqldb, dir, verBeforeEventThemes); err != nil {
		t.Fatalf("up to pre-migration: %v", err)
	}
	clash := f.scanID("user", `INSERT INTO users (email, name) VALUES ('clash@test.com','C') RETURNING id`)
	plain := f.scanID("user", `INSERT INTO users (email, name) VALUES ('plain@test.com','P') RETURNING id`)
	lightClash := f.scanID("user", `INSERT INTO users (email, name) VALUES ('light@test.com','L') RETURNING id`)
	anchors := `{"bg":"#000000","surface":"#111111","elevated":"#222222","border":"#333333","text":"#ffffff","muted":"#888888","accent":"#ff7700"}`
	f.exec("clash appearance", `INSERT INTO user_appearance (user_id, light_palette, dark_palette, custom_palettes)
		VALUES ($1, 'paper', 'halloween', jsonb_build_array(
			jsonb_build_object('id','halloween','name','Spooky','mode','dark','anchors',$2::jsonb),
			jsonb_build_object('id','mine','name','Mine','mode','dark','anchors',$2::jsonb)))`, clash, anchors)
	f.exec("light clash appearance", `INSERT INTO user_appearance (user_id, light_palette, dark_palette, custom_palettes)
		VALUES ($1, 'eltiemeso', 'dim', jsonb_build_array(
			jsonb_build_object('id','eltiemeso','name','Sand','mode','light','anchors',$2::jsonb)))`, lightClash, anchors)
	f.exec("plain appearance", `INSERT INTO user_appearance (user_id, light_palette, dark_palette, custom_palettes)
		VALUES ($1, 'mist', 'mine', jsonb_build_array(
			jsonb_build_object('id','mine','name','Mine','mode','dark','anchors',$2::jsonb)))`, plain, anchors)

	if err := goose.UpTo(sqldb, dir, verEventThemes); err != nil {
		t.Fatalf("up to event themes: %v", err)
	}
	f.count(3, `SELECT count(*) FROM user_appearance WHERE event_palette = '' AND event_auto AND event_auto_off = ''`)

	// The clashing palette and the dark choice that named it move together.
	f.count(1, `SELECT count(*) FROM user_appearance WHERE user_id = $1 AND dark_palette = 'custom-halloween'
		AND custom_palettes @> '[{"id":"custom-halloween","name":"Spooky"}]'
		AND custom_palettes @> '[{"id":"mine"}]'
		AND NOT custom_palettes @> '[{"id":"halloween"}]'`, clash)
	f.count(1, `SELECT count(*) FROM user_appearance WHERE user_id = $1 AND light_palette = 'custom-eltiemeso' AND dark_palette = 'dim'
		AND custom_palettes @> '[{"id":"custom-eltiemeso","name":"Sand"}]'
		AND NOT custom_palettes @> '[{"id":"eltiemeso"}]'`, lightClash)
	// No clash: untouched.
	f.count(1, `SELECT count(*) FROM user_appearance WHERE user_id = $1 AND light_palette = 'mist' AND dark_palette = 'mine'
		AND custom_palettes = jsonb_build_array(jsonb_build_object('id','mine','name','Mine','mode','dark','anchors',$2::jsonb))`, plain, anchors)

	if err := goose.DownTo(sqldb, dir, verBeforeEventThemes); err != nil {
		t.Fatalf("down: %v", err)
	}
	f.count(0, `SELECT count(*) FROM information_schema.columns WHERE table_name = 'user_appearance' AND column_name LIKE 'event_%'`)
}
