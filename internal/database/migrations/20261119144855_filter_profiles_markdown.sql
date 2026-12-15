-- +goose Up
-- +goose StatementBegin

-- Markdown becomes a filter format, with a Default built-in whose tag
-- patterns protect template code ({% … %}, {{ … }}) and HTML tags.
-- deploy-safe: the new check allows every format the old one did, plus markdown.
ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus markdown.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus markdown.
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus markdown.
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));

INSERT INTO filter_builtin_profiles (builtin_key, name, format, description, options) VALUES
    ('builtin:markdown-default@1', 'Default', 'markdown',
     'Headings, paragraphs and list items. Template code in {% … %} and {{ … }} and HTML tags become protected tags.',
     '{"tag_patterns": [{"name": "Template tag", "pattern": "\\{%[\\s\\S]*?%\\}"}, {"name": "Template output", "pattern": "\\{\\{[\\s\\S]*?\\}\\}"}, {"name": "HTML tag", "pattern": "</?[A-Za-z][A-Za-z0-9-]*(?:\\s[^<>]*)?/?>"}]}');

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DELETE FROM filter_profile_defaults WHERE format = 'markdown';
DELETE FROM settings_profile_filter_profiles WHERE format = 'markdown';
DELETE FROM filter_profiles WHERE format = 'markdown';
DELETE FROM filter_builtin_profiles WHERE format = 'markdown';

ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'po', 'txt', 'xlsx', 'xml'));

-- +goose StatementEnd
