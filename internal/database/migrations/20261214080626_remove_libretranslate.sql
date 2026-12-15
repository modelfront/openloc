-- +goose Up
-- OpenLoc has no LibreTranslate integration. Its engines leave with it, except
-- one a live router uses: the app refuses to delete such an engine, and so
-- does this. A kept engine is switched off, so its routers show an engine
-- that cannot translate; a run on it fails and names the engine, until the
-- router gets another one.
UPDATE mt_engines e
SET deleted_at = now(), updated_at = now()
WHERE e.engine_type = 'libretranslate'
  AND e.deleted_at IS NULL
  AND NOT EXISTS (
      SELECT 1 FROM mt_routers r
      WHERE r.deleted_at IS NULL
        AND (r.default_mt_engine_id = e.id
             OR EXISTS (SELECT 1 FROM mt_router_rules rr
                        WHERE rr.router_id = r.id AND rr.mt_engine_id = e.id))
  );

UPDATE mt_engines SET enabled = FALSE, updated_at = now()
WHERE engine_type = 'libretranslate' AND deleted_at IS NULL AND enabled;

-- Internal: the server-wide install has no tenant and no user who removes it.
DELETE FROM server_extensions WHERE ext_id = 'libretranslate';

-- +goose Down
-- Nothing to restore: an image that pins the integration installs it again
-- with `server migrate`, and the engines stay deleted. A kept engine stays
-- switched off until someone switches it on: this cannot tell it from one
-- switched off by choice.
SELECT 1;
