-- +goose Up
-- The project-labels prompt token is <labels>. Saved prompts and their
-- language additions that use the longer spelling are rewritten, so they keep
-- receiving the project's labels.
UPDATE ai_prompts
   SET prompt_text = replace(prompt_text, '<project_labels>', '<labels>')
 WHERE prompt_text LIKE '%<project\_labels>%';

UPDATE ai_prompt_language_additions
   SET addition_text = replace(addition_text, '<project_labels>', '<labels>')
 WHERE addition_text LIKE '%<project\_labels>%';

-- +goose Down
UPDATE ai_prompts
   SET prompt_text = replace(prompt_text, '<labels>', '<project_labels>')
 WHERE prompt_text LIKE '%<labels>%';

UPDATE ai_prompt_language_additions
   SET addition_text = replace(addition_text, '<labels>', '<project_labels>')
 WHERE addition_text LIKE '%<labels>%';
