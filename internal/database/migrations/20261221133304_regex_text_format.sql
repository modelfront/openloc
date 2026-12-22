-- +goose Up
-- Regex text files: a text file read by a file configuration's own
-- patterns. The format has no built-in, org default or project pick; a file
-- reaches it only through a configuration's extra file endings.
-- IF NOT EXISTS keeps this re-runnable: the Down below can't remove the
-- label, so a down+re-up cycle would otherwise fail with "enum label already
-- exists".
-- deploy-safe: a new enum label; the code on master never writes or reads it.
ALTER TYPE file_format ADD VALUE IF NOT EXISTS 'regex';

-- deploy-safe: the new check allows every format the old one did, plus regex.
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'regex', 'svg', 'txt', 'xlsx', 'xml'));

-- +goose Down
-- Files stored as regex keep the label: PostgreSQL cannot remove an enum
-- value, and the code before this version cannot read those files.
DELETE FROM filter_profile_extensions WHERE filter_profile_id IN (SELECT id FROM filter_profiles WHERE format = 'regex');
DELETE FROM filter_profiles WHERE format = 'regex';
ALTER TABLE filter_profiles DROP CONSTRAINT filter_profiles_format_check,
    ADD CONSTRAINT filter_profiles_format_check CHECK (format IN ('flare', 'html', 'idml', 'json_i18n', 'markdown', 'mdx', 'po', 'svg', 'txt', 'xlsx', 'xml'));
