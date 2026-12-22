-- +goose Up
-- The built-in InDesign Default keeps parent pages translated.
-- deploy-safe: the new check allows every format the old one did, plus idml.
ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus idml.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus idml.
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus idml.
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));

INSERT INTO filter_builtin_profiles (builtin_key, name, format, description, options) VALUES
    ('builtin:idml-default@1', 'Default', 'idml',
     'Every story on the pages, then the text on parent pages.',
     '{"idml": {"parent_pages": true}}')
ON CONFLICT (builtin_key) DO NOTHING;

-- +goose Down
DELETE FROM filter_profile_defaults WHERE format = 'idml';
DELETE FROM settings_profile_filter_profiles WHERE format = 'idml';
DELETE FROM filter_profiles WHERE format = 'idml';
DELETE FROM filter_builtin_profiles WHERE format = 'idml';

ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
