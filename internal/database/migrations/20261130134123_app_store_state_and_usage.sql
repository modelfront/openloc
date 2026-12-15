-- +goose Up
-- Each change of the Store connection's state, as the store said it.
-- The newest row of an instance id is its current state.
CREATE TABLE app_store_access_history (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    instance_id     text        NOT NULL,
    -- Open text: the store may add states.
    state           text        NOT NULL,
    reason          text        NOT NULL DEFAULT '',
    since           timestamptz,
    license_ends_at timestamptz,
    access_ends_at  timestamptz,
    recorded_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX app_store_access_history_latest ON app_store_access_history (instance_id, id DESC);

-- +goose StatementBegin
CREATE FUNCTION app_store_access_history_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'app_store_access_history is append-only: add a row instead';
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER app_store_access_history_append_only
BEFORE UPDATE OR DELETE ON app_store_access_history
FOR EACH ROW EXECUTE FUNCTION app_store_access_history_append_only();

-- Words per organization and UTC day, for the Store report. No foreign
-- key: a deleted organization's words stay in the server's totals.
CREATE TABLE app_store_usage_daily (
    day               date   NOT NULL,
    tenant_id         bigint NOT NULL,
    words_ice         bigint NOT NULL DEFAULT 0,
    words_100         bigint NOT NULL DEFAULT 0,
    words_85_99       bigint NOT NULL DEFAULT 0,
    words_65_84       bigint NOT NULL DEFAULT 0,
    words_repetitions bigint NOT NULL DEFAULT 0,
    words_new         bigint NOT NULL DEFAULT 0,
    mt_words          bigint NOT NULL DEFAULT 0,
    ai_words          bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (day, tenant_id)
);

-- Which kind of engine made a portal text: 'mt', 'ai', or NULL when the
-- translation memories covered the whole text.
ALTER TABLE portal_text_usage ADD COLUMN engine text CHECK (engine IN ('mt', 'ai'));

-- +goose Down
ALTER TABLE portal_text_usage DROP COLUMN engine;
DROP TABLE app_store_usage_daily;
DROP TABLE app_store_access_history;
DROP FUNCTION app_store_access_history_append_only();
