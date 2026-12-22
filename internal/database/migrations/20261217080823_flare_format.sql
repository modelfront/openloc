-- +goose Up
-- Every statement also runs on a database that has these objects already:
-- some recorded this file under another version.
-- MadCap Flare source files: topics (.htm with the MadCap namespace),
-- snippets, template pages, tables of contents, browse sequences, variable
-- sets, glossaries and micro content.
-- IF NOT EXISTS keeps this re-runnable: the Down below can't remove the
-- label, so a down+re-up cycle would otherwise fail with "enum label already
-- exists".
-- deploy-safe: a new enum label; the code on master never writes or reads it.
ALTER TYPE file_format ADD VALUE IF NOT EXISTS 'flare';

-- Flare is a filter format, with a Default built-in. Its options are the XML
-- options, with Flare's elements and attributes.
-- deploy-safe: the new check allows every format the old one did, plus flare.
ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus flare.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus flare.
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- deploy-safe: the new check allows every format the old one did, plus flare.
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('flare', 'html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));

INSERT INTO filter_builtin_profiles (builtin_key, name, format, description, options) VALUES
    ('builtin:flare-default@1', 'Default', 'flare',
     'Text of topics, snippets and template pages; titles of a table of contents; variables, glossary terms and micro content. Variables, snippets and cross-references are protected tags.',
     '{"xml": {"inline_elements": ["b", "i", "em", "strong", "u", "sup", "sub", "br", "span", "a", "code", "tt", "small", "big", "img", "kbd", "var", "samp", "cite", "q", "abbr", "mark", "s", "font", "variable", "snippetText", "conditionalText", "keyword", "concept", "conceptLink", "annotation", "toggler", "footnote", "glossaryTerm", "xref", "expanding", "expandingHead", "expandingBody", "popup", "popupHead", "popupBody", "dropDownHotspot"], "no_translate": [{"name": "translate", "value": "no"}, {"name": "Type", "value": "DateTime"}], "ref_elements": ["xref"], "ref_attributes": [], "skip_elements": ["script", "style", "pre", "codeSnippetBody", "codeSnippetCopyButton"], "attributes": {"TocEntry": ["Title"], "keyword": ["term"], "*": ["alt", "title"]}}}')
ON CONFLICT (builtin_key) DO NOTHING;

-- +goose Down
DELETE FROM filter_profile_defaults WHERE format = 'flare';
DELETE FROM settings_profile_filter_profiles WHERE format = 'flare';
DELETE FROM filter_profiles WHERE format = 'flare';
DELETE FROM filter_builtin_profiles WHERE format = 'flare';

ALTER TABLE filter_builtin_profiles DROP CONSTRAINT filter_builtin_profiles_format_check,
    ADD CONSTRAINT filter_builtin_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE settings_profile_filter_profiles DROP CONSTRAINT settings_profile_filter_profiles_format_check,
    ADD CONSTRAINT settings_profile_filter_profiles_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
ALTER TABLE filter_profile_defaults DROP CONSTRAINT filter_profile_defaults_format_check,
    ADD CONSTRAINT filter_profile_defaults_format_check CHECK (format IN ('html', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
-- PostgreSQL does not support removing enum values: 'flare' stays in file_format.
