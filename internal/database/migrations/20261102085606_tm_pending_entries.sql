-- +goose Up
-- A TM entry is confirmed (leveraged by every project) or pending: written by
-- a person's confirm during a project, leveraged only inside that project,
-- turned confirmed when the job completes and deleted when the project
-- completes. project_id is the project that wrote the entry last; imported
-- entries have none.
--
-- The column defaults are metadata-only, so this holds its lock briefly. The
-- foreign key is validated, and the indexes built, by the next migration
-- without blocking TM writes.
CREATE TYPE tm_entry_status AS ENUM ('confirmed', 'pending');

ALTER TABLE translation_memory
    ADD COLUMN status tm_entry_status NOT NULL DEFAULT 'confirmed',
    ADD COLUMN project_id bigint,
    ADD CONSTRAINT translation_memory_project_id_fkey
        FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE SET NULL NOT VALID;

-- +goose Down
ALTER TABLE translation_memory
    DROP CONSTRAINT translation_memory_project_id_fkey,
    DROP COLUMN project_id,
    DROP COLUMN status;
DROP TYPE tm_entry_status;
