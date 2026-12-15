-- name: GetUserAppearance :one
SELECT user_id, light_palette, dark_palette, event_palette, event_auto, event_auto_off, custom_palettes, created_at, updated_at
FROM user_appearance
WHERE user_id = $1;

-- name: UpsertUserAppearance :one
-- event_auto is optional: NULL keeps the stored value (true for a new row),
-- so a client that does not send it never turns automatic event themes off.
INSERT INTO user_appearance (user_id, light_palette, dark_palette, event_palette, event_auto, event_auto_off, custom_palettes, updated_at)
VALUES (
    sqlc.arg(user_id), sqlc.arg(light_palette), sqlc.arg(dark_palette), sqlc.arg(event_palette),
    COALESCE(sqlc.narg(event_auto)::boolean, true), sqlc.arg(event_auto_off), sqlc.arg(custom_palettes), now()
)
ON CONFLICT (user_id) DO UPDATE SET
    light_palette   = EXCLUDED.light_palette,
    dark_palette    = EXCLUDED.dark_palette,
    event_palette   = EXCLUDED.event_palette,
    event_auto      = COALESCE(sqlc.narg(event_auto)::boolean, user_appearance.event_auto),
    event_auto_off  = EXCLUDED.event_auto_off,
    custom_palettes = EXCLUDED.custom_palettes,
    updated_at      = now()
RETURNING user_id, light_palette, dark_palette, event_palette, event_auto, event_auto_off, custom_palettes, created_at, updated_at;
