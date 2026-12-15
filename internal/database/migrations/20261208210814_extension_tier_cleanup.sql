-- +goose Up
-- Two trust levels only: verified and sideloaded (shown as "Custom"). A
-- community extension reads as sideloaded already; its store_signed flag
-- keeps it under the Store license rule.
-- deploy-safe: the running code reads old values as their level and never writes one.
UPDATE extensions SET store_signed = true WHERE tier = 'community';
UPDATE extensions SET tier = 'verified' WHERE tier = 'official';
UPDATE extensions SET tier = 'sideloaded' WHERE tier = 'community';
UPDATE extension_policies p
SET allowed_tiers = ARRAY(
    SELECT c.t
    FROM unnest(ARRAY['verified', 'sideloaded']::text[]) WITH ORDINALITY AS c(t, n)
    WHERE c.t = ANY (p.allowed_tiers) OR (c.t = 'verified' AND 'official' = ANY (p.allowed_tiers))
    ORDER BY c.n
)
WHERE p.allowed_tiers && ARRAY['official', 'community']::text[];

ALTER TABLE extensions DROP CONSTRAINT extensions_tier_check,
    ADD CONSTRAINT extensions_tier_check CHECK (tier IN ('verified', 'sideloaded'));
ALTER TABLE extension_policies DROP CONSTRAINT extension_policies_allowed_tiers_check,
    ADD CONSTRAINT extension_policies_allowed_tiers_check
        CHECK (allowed_tiers <@ ARRAY['verified', 'sideloaded']::text[]);

-- +goose Down
-- The old values are allowed again; the rows keep the two levels.
ALTER TABLE extensions DROP CONSTRAINT extensions_tier_check,
    ADD CONSTRAINT extensions_tier_check CHECK (tier IN ('official', 'verified', 'community', 'sideloaded'));
ALTER TABLE extension_policies DROP CONSTRAINT extension_policies_allowed_tiers_check,
    ADD CONSTRAINT extension_policies_allowed_tiers_check
        CHECK (allowed_tiers <@ ARRAY['official', 'verified', 'community', 'sideloaded']::text[]);
