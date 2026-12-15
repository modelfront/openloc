-- +goose Up
-- A key serves either the organization's engines (MT, LLM and QE/APE steps)
-- or the assistant (the built-in chat), never both. Claude, OpenAI and
-- Microsoft Azure have one integration for each; the others only engines.
ALTER TABLE ai_vendor_tokens
    ADD COLUMN purpose text NOT NULL DEFAULT 'engine'
        CHECK (purpose IN ('engine', 'assistant'));

-- The same name may be used once per purpose: the assistant copy below keeps
-- the name of the key it copies.
ALTER TABLE ai_vendor_tokens DROP CONSTRAINT ai_vendor_tokens_vendor_id_name_key;
ALTER TABLE ai_vendor_tokens ADD CONSTRAINT ai_vendor_tokens_vendor_purpose_name_key UNIQUE (vendor_id, purpose, name);

-- The assistant keeps the key it uses today: the one chosen for chat, else
-- the oldest, per chat vendor. Its engine key stays where it is.
INSERT INTO ai_vendor_tokens (vendor_id, connection_id, name, api_key_encrypted, key_last4, license_key_encrypted, purpose)
SELECT DISTINCT ON (t.vendor_id) t.vendor_id, t.connection_id, t.name, t.api_key_encrypted, t.key_last4, t.license_key_encrypted, 'assistant'
FROM ai_vendor_tokens t
JOIN ai_vendors v ON v.id = t.vendor_id
WHERE v.provider IN ('claude', 'openai', 'azure')
ORDER BY t.vendor_id, t.use_for_chat DESC, t.created_at, t.id;

-- use_for_chat stays for now: during a rollout the old pods still read it.
-- Nothing in this version reads or writes it; a later migration drops it.

-- +goose StatementBegin
-- Notifies channel ai_catalog_forget with "<tenant id>|<provider>" when the
-- keys a vendor's model list is fetched with change: a key added, removed,
-- replaced, moved to another connection or to another purpose, or a
-- connection's endpoint changed. Every server process listens and forgets
-- that pair's cached model list. A vendor deleted with its keys has nothing
-- left to list, so the lookup finds no row and nothing is sent.
CREATE OR REPLACE FUNCTION ai_catalog_forget_notify() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    vid bigint;
    pair text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        vid := OLD.vendor_id;
    ELSIF TG_OP = 'INSERT' THEN
        vid := NEW.vendor_id;
    ELSIF TG_TABLE_NAME = 'ai_vendor_tokens' THEN
        IF OLD.api_key_encrypted IS NOT DISTINCT FROM NEW.api_key_encrypted
           AND OLD.connection_id IS NOT DISTINCT FROM NEW.connection_id
           AND OLD.purpose IS NOT DISTINCT FROM NEW.purpose THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    ELSE
        IF OLD.base_url IS NOT DISTINCT FROM NEW.base_url THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    END IF;
    SELECT v.tenant_id::text || '|' || v.provider INTO pair FROM ai_vendors v WHERE v.id = vid;
    IF pair IS NOT NULL THEN
        PERFORM pg_notify('ai_catalog_forget', pair);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down
UPDATE ai_vendor_tokens SET use_for_chat = false;

-- An assistant key that is a copy of an engine key marks that key for chat
-- and goes; any other assistant key becomes an engine key, renamed when its
-- name is taken, and is chosen for chat when its vendor has no chat key yet.
UPDATE ai_vendor_tokens e SET use_for_chat = true
FROM ai_vendor_tokens a
WHERE a.purpose = 'assistant' AND e.purpose = 'engine'
  AND a.vendor_id = e.vendor_id AND a.api_key_encrypted = e.api_key_encrypted;
DELETE FROM ai_vendor_tokens a
USING ai_vendor_tokens e
WHERE a.purpose = 'assistant' AND e.purpose = 'engine'
  AND a.vendor_id = e.vendor_id AND a.api_key_encrypted = e.api_key_encrypted;
UPDATE ai_vendor_tokens a SET name = a.name || ' (assistant)'
WHERE a.purpose = 'assistant'
  AND EXISTS (SELECT 1 FROM ai_vendor_tokens e WHERE e.vendor_id = a.vendor_id AND e.purpose = 'engine' AND e.name = a.name);
UPDATE ai_vendor_tokens a SET use_for_chat = true
WHERE a.id IN (
    SELECT DISTINCT ON (t.vendor_id) t.id FROM ai_vendor_tokens t
    WHERE t.purpose = 'assistant'
      AND NOT EXISTS (SELECT 1 FROM ai_vendor_tokens c WHERE c.vendor_id = t.vendor_id AND c.use_for_chat)
    ORDER BY t.vendor_id, t.created_at, t.id
);

SET CONSTRAINTS ALL IMMEDIATE;
ALTER TABLE ai_vendor_tokens DROP CONSTRAINT ai_vendor_tokens_vendor_purpose_name_key;
ALTER TABLE ai_vendor_tokens DROP COLUMN purpose;
ALTER TABLE ai_vendor_tokens ADD CONSTRAINT ai_vendor_tokens_vendor_id_name_key UNIQUE (vendor_id, name);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION ai_catalog_forget_notify() RETURNS trigger
LANGUAGE plpgsql
AS $$
DECLARE
    vid bigint;
    pair text;
BEGIN
    IF TG_OP = 'DELETE' THEN
        vid := OLD.vendor_id;
    ELSIF TG_OP = 'INSERT' THEN
        vid := NEW.vendor_id;
    ELSIF TG_TABLE_NAME = 'ai_vendor_tokens' THEN
        IF OLD.api_key_encrypted IS NOT DISTINCT FROM NEW.api_key_encrypted
           AND OLD.connection_id IS NOT DISTINCT FROM NEW.connection_id
           AND OLD.use_for_chat IS NOT DISTINCT FROM NEW.use_for_chat THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    ELSE
        IF OLD.base_url IS NOT DISTINCT FROM NEW.base_url THEN
            RETURN NULL;
        END IF;
        vid := NEW.vendor_id;
    END IF;
    SELECT v.tenant_id::text || '|' || v.provider INTO pair FROM ai_vendors v WHERE v.id = vid;
    IF pair IS NOT NULL THEN
        PERFORM pg_notify('ai_catalog_forget', pair);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
