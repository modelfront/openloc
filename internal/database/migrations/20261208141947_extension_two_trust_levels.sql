-- +goose Up
-- Two trust levels stay: verified and sideloaded (shown as "Custom").
-- An installed official extension is verified. A community one keeps its
-- value and reads as sideloaded until its next version is installed.
UPDATE extensions SET tier = 'verified' WHERE tier = 'official';

-- A policy that allowed official allows verified. Community is dropped, not
-- turned into sideloaded, so no policy opens to own uploads. The list stays
-- in the order verified, sideloaded, without duplicates.
UPDATE extension_policies p
SET allowed_tiers = ARRAY(
    SELECT c.t
    FROM unnest(ARRAY['verified', 'sideloaded']::text[]) WITH ORDINALITY AS c(t, n)
    WHERE c.t = ANY (p.allowed_tiers) OR (c.t = 'verified' AND 'official' = ANY (p.allowed_tiers))
    ORDER BY c.n
)
WHERE p.allowed_tiers && ARRAY['official', 'community']::text[];

-- The CHECK constraints still allow official and community: servers that do
-- not know the two levels yet can run on this schema.

-- +goose Down
-- verified is a valid value for every server, so extensions.tier stays. A
-- policy that allows verified allows official again; a dropped community
-- cannot be told apart and stays off.
UPDATE extension_policies
SET allowed_tiers = ARRAY['official']::text[] || allowed_tiers
WHERE 'verified' = ANY (allowed_tiers) AND NOT 'official' = ANY (allowed_tiers);
