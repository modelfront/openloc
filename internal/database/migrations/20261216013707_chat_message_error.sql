-- +goose Up
-- What the user read when the assistant's answer failed; null on an answer.
-- The message's content is empty then, so it never replays to the model.
ALTER TABLE chat_messages ADD COLUMN error TEXT;

-- +goose Down
DELETE FROM chat_messages WHERE error IS NOT NULL;
ALTER TABLE chat_messages DROP COLUMN error;
