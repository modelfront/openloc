-- +goose Up
-- +goose StatementBegin
-- Every statement also runs on a database that has these objects already:
-- some recorded this file under another version.

-- A MadCap Flare project uploaded as one zip to an OpenLoc project, at most
-- one live package per project. The zip is stored as uploaded; imported_at
-- is set when Import starts adding its files. Soft-deleted: live reads filter
-- deleted_at IS NULL.
CREATE TABLE IF NOT EXISTS flare_packages (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id    bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    project_id   bigint NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    created_by   bigint REFERENCES users(id) ON DELETE SET NULL,
    -- The zip's name as uploaded; the download gives it back per language.
    name         text NOT NULL,
    storage_path text NOT NULL,
    size_bytes   bigint NOT NULL,
    -- The path of the .flprj inside the zip; the files to translate are read
    -- from its folder.
    project_file text NOT NULL,
    -- The xml:lang of the .flprj, as Flare writes it ("en-us"); '' when it
    -- names none.
    language     text NOT NULL DEFAULT '',
    created_at   timestamptz NOT NULL DEFAULT now(),
    imported_at  timestamptz,
    deleted_at   timestamptz
);
CREATE UNIQUE INDEX IF NOT EXISTS flare_packages_one_per_project ON flare_packages (project_id) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS flare_packages_waiting ON flare_packages (created_at) WHERE imported_at IS NULL AND deleted_at IS NULL;

-- The files of a package to translate, listed at upload. file_id is set in the
-- transaction that adds the file to the project.
CREATE TABLE IF NOT EXISTS flare_package_files (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    package_id      bigint NOT NULL REFERENCES flare_packages(id) ON DELETE CASCADE,
    tenant_id       bigint NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    -- The entry's path in the zip, exactly as stored.
    path            text NOT NULL,
    -- The path relative to the .flprj's folder, with forward slashes: the
    -- file's name in the project.
    name            text NOT NULL,
    size_bytes      bigint NOT NULL,
    tracked_changes boolean NOT NULL DEFAULT false,
    file_id         bigint REFERENCES files(id) ON DELETE SET NULL,
    UNIQUE (package_id, path)
);
CREATE INDEX IF NOT EXISTS flare_package_files_file ON flare_package_files (file_id) WHERE file_id IS NOT NULL;

-- An attach batch also adds the files of a package: each batch file is then a
-- package file instead of a chat upload.
-- deploy-safe: new nullable columns; the code on master never reads them.
ALTER TABLE attach_batches
    ADD COLUMN IF NOT EXISTS flare_package_id bigint REFERENCES flare_packages(id) ON DELETE CASCADE,
    ADD COLUMN IF NOT EXISTS accept_tracked_changes boolean NOT NULL DEFAULT false;
-- deploy-safe: the code on master writes upload_id on every row it makes and
-- reads it as a nullable uuid; package rows exist only once new code runs.
ALTER TABLE attach_batch_files
    ALTER COLUMN upload_id DROP NOT NULL,
    ADD COLUMN IF NOT EXISTS package_file_id bigint REFERENCES flare_package_files(id) ON DELETE CASCADE,
    DROP CONSTRAINT IF EXISTS attach_batch_files_one_source,
    ADD CONSTRAINT attach_batch_files_one_source CHECK ((upload_id IS NULL) <> (package_file_id IS NULL));
-- The package's latest batch is read on every poll, and a package file's
-- delete cascades to its batch files.
CREATE INDEX IF NOT EXISTS attach_batches_flare_package ON attach_batches (flare_package_id) WHERE flare_package_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS attach_batch_files_package_file ON attach_batch_files (package_file_id) WHERE package_file_id IS NOT NULL;

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DELETE FROM attach_batch_files WHERE package_file_id IS NOT NULL;
ALTER TABLE attach_batch_files
    DROP CONSTRAINT attach_batch_files_one_source,
    DROP COLUMN package_file_id,
    ALTER COLUMN upload_id SET NOT NULL;
DELETE FROM attach_batches WHERE flare_package_id IS NOT NULL;
ALTER TABLE attach_batches
    DROP COLUMN accept_tracked_changes,
    DROP COLUMN flare_package_id;
DROP TABLE flare_package_files;
DROP TABLE flare_packages;
-- +goose StatementEnd
