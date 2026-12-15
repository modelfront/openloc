-- +goose Up
-- An organization's analysis bands, each with its weight in percent:
-- {"repetitions":0,"tm_101":0,"tm_100":0,
--  "fuzzy":[{"min":85,"weight_pct":50},{"min":65,"weight_pct":100}],
--  "new":100,"qe":0}
-- fuzzy is highest first; each band runs from its min to one below the band
-- above (99 for the first). qe is the QE approved weight, kept with the bands.
-- The default is the bands of an organization with no weights of its own,
-- worked out by the backfill below. No code reads tenants.analysis_fuzzy_cuts
-- or analysis_weights; the column is still written so a code rollback reads
-- the organization's fuzzy starts.
ALTER TABLE tenants
    ADD COLUMN analysis_bands jsonb NOT NULL DEFAULT
        '{"repetitions":0,"tm_101":0,"tm_100":0,"fuzzy":[{"min":85,"weight_pct":50},{"min":65,"weight_pct":100}],"new":100,"qe":0}';

-- Each fuzzy band takes the weight of the weight band its start falls in
-- (95–99, 85–94, 75–84, below 75); 101% takes the 100% weight; a weight the
-- organization never set takes its default.
UPDATE tenants t
SET analysis_bands = jsonb_build_object(
    'repetitions', COALESCE(w.repetitions, 0),
    'tm_101', COALESCE(w.exact, 0),
    'tm_100', COALESCE(w.exact, 0),
    'fuzzy', (
        SELECT jsonb_agg(jsonb_build_object('min', u.c, 'weight_pct',
            CASE WHEN u.c >= 95 THEN COALESCE(w.f95, 25)
                 WHEN u.c >= 85 THEN COALESCE(w.f85, 50)
                 WHEN u.c >= 75 THEN COALESCE(w.f75, 75)
                 ELSE COALESCE(w.f50, 100) END) ORDER BY u.ord)
        FROM unnest(t.analysis_fuzzy_cuts) WITH ORDINALITY AS u(c, ord)),
    'new', COALESCE(w.new, 100),
    'qe', COALESCE(w.qe, 0))
FROM tenants t2
LEFT JOIN (
    SELECT tenant_id,
           max(weight_pct) FILTER (WHERE band = 'tm_exact')    AS exact,
           max(weight_pct) FILTER (WHERE band = 'tm_fuzzy_95') AS f95,
           max(weight_pct) FILTER (WHERE band = 'tm_fuzzy_85') AS f85,
           max(weight_pct) FILTER (WHERE band = 'tm_fuzzy_75') AS f75,
           max(weight_pct) FILTER (WHERE band = 'tm_fuzzy_50') AS f50,
           max(weight_pct) FILTER (WHERE band = 'new')         AS new,
           max(weight_pct) FILTER (WHERE band = 'repetitions') AS repetitions,
           max(weight_pct) FILTER (WHERE band = 'qe')          AS qe
    FROM analysis_weights
    GROUP BY tenant_id
) w ON w.tenant_id = t2.id
WHERE t2.id = t.id;

-- The bands and weights an analysis ran with, in the shape of
-- tenants.analysis_bands with the project's own fuzzy bands. NULL is an
-- analysis run before weights applied: its weighted words are not known.
ALTER TABLE analyses ADD COLUMN analysis_bands jsonb;

-- +goose Down
ALTER TABLE analyses DROP COLUMN analysis_bands;
ALTER TABLE tenants DROP COLUMN analysis_bands;
