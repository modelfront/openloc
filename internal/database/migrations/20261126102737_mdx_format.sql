-- +goose Up
-- MDX pages (.mdx): Markdown with front matter and JSX. IF NOT EXISTS keeps
-- this re-runnable: the Down below can't remove the label.
ALTER TYPE file_format ADD VALUE IF NOT EXISTS 'mdx';

-- MDX is a filter format, with a Default built-in whose tag patterns protect
-- HTML and JSX tags, { } expressions and HTML entities inside text.
-- deploy-safe: the new check allows every format the old one did, plus mdx.
ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus mdx.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus mdx.
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus mdx.
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'txt', 'xlsx', 'xml'));

INSERT INTO filter_builtin_profiles (builtin_key, name, format, description, options) VALUES
    ('builtin:mdx-default@1', 'Default', 'mdx',
     'Front matter title and description, Markdown blocks, text in JSX elements and their text attributes. HTML and JSX tags, { } expressions and HTML entities inside text become protected tags.',
     '{"tag_patterns": [{"name": "HTML or JSX tag", "pattern": "</?[A-Za-z][A-Za-z0-9.:_-]*(?:\\s[^<>]*)?/?>"}, {"name": "JSX expression", "pattern": "\\{[^{}\\n]*\\}"}, {"name": "HTML entity", "pattern": "&(?:[A-Za-z][A-Za-z0-9]*|#[0-9]+|#[xX][0-9A-Fa-f]+);"}]}');

-- +goose Down
DELETE FROM filter_profile_defaults WHERE format = 'mdx';
DELETE FROM settings_profile_filter_profiles WHERE format = 'mdx';
DELETE FROM filter_profiles WHERE format = 'mdx';
DELETE FROM filter_builtin_profiles WHERE format = 'mdx';

ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'po', 'txt', 'xlsx', 'xml'));
-- PostgreSQL does not support removing enum values: 'mdx' stays in file_format.
