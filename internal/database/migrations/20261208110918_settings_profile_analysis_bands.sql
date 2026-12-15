-- +goose Up
-- A project's or template's own analysis bands with their weights, in the
-- shape of tenants.analysis_bands; NULL follows the organization's.
ALTER TABLE settings_profiles ADD COLUMN analysis_bands jsonb;

-- A row with its own fuzzy starts gets its own list: the organization's,
-- with those starts, each at the weight of the organization's band it falls
-- in (below the lowest band: the New weight), as it was analysed until now.
-- analysis_fuzzy_cuts is still written with the starts, so a code rollback
-- reads them.
UPDATE settings_profiles sp
SET analysis_bands = jsonb_set(t.analysis_bands, '{fuzzy}', (
    SELECT jsonb_agg(jsonb_build_object('min', u.c, 'weight_pct', COALESCE(
        (SELECT (f->>'weight_pct')::int
         FROM jsonb_array_elements(t.analysis_bands->'fuzzy') f
         WHERE (f->>'min')::int <= u.c
         ORDER BY (f->>'min')::int DESC
         LIMIT 1),
        (t.analysis_bands->>'new')::int)) ORDER BY u.ord)
    FROM unnest(sp.analysis_fuzzy_cuts) WITH ORDINALITY AS u(c, ord)))
FROM tenants t
WHERE t.id = sp.tenant_id AND sp.analysis_fuzzy_cuts IS NOT NULL;

-- +goose Down
ALTER TABLE settings_profiles DROP COLUMN analysis_bands;
