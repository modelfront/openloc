-- +goose Up
-- The organization's creator ticked the papers at sign-up and has not started
-- its trial yet: the trial starts when an owner or admin asks for it.
ALTER TABLE hosted_papers_acceptances ADD COLUMN trial_waits boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE hosted_papers_acceptances DROP COLUMN trial_waits;
