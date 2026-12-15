-- +goose Up
-- SVG (.svg) source files.
-- IF NOT EXISTS keeps this re-runnable: the Down below can't remove the
-- label, so a down+re-up cycle would otherwise fail with "enum label already
-- exists".
-- deploy-safe: a new enum label; the code on master never writes or reads it.
ALTER TYPE file_format ADD VALUE IF NOT EXISTS 'svg';

-- SVG is a filter format, with a Default built-in: every text, the title and
-- the description; translate="no" leaves an element out.
-- deploy-safe: the new check allows every format the old one did, plus svg.
ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus svg.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus svg.
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus svg.
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));

INSERT INTO filter_builtin_profiles (builtin_key, name, format, description, options) VALUES
    ('builtin:svg-default@1', 'Default', 'svg',
     'Every text, and the drawing''s title and description. translate="no" skips an element.',
     '{"svg": {"skip_elements": [], "no_translate": [{"name": "translate", "value": "no"}], "title_and_desc": true}}');

-- +goose Down
DELETE FROM filter_profile_defaults WHERE format = 'svg';
DELETE FROM settings_profile_filter_profiles WHERE format = 'svg';
DELETE FROM filter_profiles WHERE format = 'svg';
DELETE FROM filter_builtin_profiles WHERE format = 'svg';

ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
-- PostgreSQL does not support removing enum values: 'svg' stays in file_format.
