-- +goose Up
-- event_palette: the event theme (Halloween, New year, …) a user picked by
-- hand, shown in place of the light and dark palettes; '' when none.
-- event_auto: whether an event theme switches on by itself on its dates.
-- event_auto_off: the one occurrence of an automatic event theme the user
-- turned off, as '<palette id>:<year it starts>'; '' when none.
-- The code on master never names these columns, and the defaults fill them
-- on its inserts.
ALTER TABLE user_appearance
    ADD COLUMN event_palette TEXT NOT NULL DEFAULT '',
    ADD COLUMN event_auto BOOLEAN NOT NULL DEFAULT true,
    ADD COLUMN event_auto_off TEXT NOT NULL DEFAULT '';

-- The event themes take three built-in ids. A custom palette saved earlier
-- under one of them (an MCP caller picks its own ids) would make every later
-- save fail the built-in id check, so it is renamed to custom-<id>, and a
-- light or dark choice naming it moves with it.
-- deploy-safe: master's code reads custom ids as plain strings; the rename
-- keeps each palette and the choice that names it together.
UPDATE user_appearance
SET custom_palettes = (
        SELECT jsonb_agg(
            CASE WHEN p->>'id' IN ('eltiemeso', 'new-year', 'halloween')
                THEN jsonb_set(p, '{id}', to_jsonb('custom-' || (p->>'id')))
                ELSE p END
            ORDER BY i)
        FROM jsonb_array_elements(custom_palettes) WITH ORDINALITY AS c(p, i)
    ),
    light_palette = CASE WHEN light_palette IN ('eltiemeso', 'new-year', 'halloween')
        THEN 'custom-' || light_palette ELSE light_palette END,
    dark_palette = CASE WHEN dark_palette IN ('eltiemeso', 'new-year', 'halloween')
        THEN 'custom-' || dark_palette ELSE dark_palette END
WHERE jsonb_typeof(custom_palettes) = 'array'
  AND EXISTS (
        SELECT 1 FROM jsonb_array_elements(custom_palettes) AS c(p)
        WHERE p->>'id' IN ('eltiemeso', 'new-year', 'halloween')
    );

-- +goose Down
-- The renamed custom palettes keep their custom-<id> names: both work.
ALTER TABLE user_appearance
    DROP COLUMN event_auto_off,
    DROP COLUMN event_auto,
    DROP COLUMN event_palette;
