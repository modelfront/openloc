-- +goose Up
-- The QA segment-context key is `qa`. segmentprompt.FieldsFor drops a key it
-- does not know, so a prompt still holding `qa_findings` would stop sending QA
-- results.
UPDATE ai_prompts
SET segment_context = array_replace(segment_context, 'qa_findings', 'qa'),
    updated_at = now()
WHERE 'qa_findings' = ANY(segment_context);

-- +goose Down
UPDATE ai_prompts
SET segment_context = array_replace(segment_context, 'qa', 'qa_findings'),
    updated_at = now()
WHERE 'qa' = ANY(segment_context);
