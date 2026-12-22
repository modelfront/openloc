-- +goose Up
-- The status a segment had when a person took its confirmation back with
-- Unconfirm, while that Unconfirm is still the newest thing in its history:
-- 'approved' or 'auto_approved'. NULL once anything newer is recorded, and for
-- a segment nobody unconfirmed.
-- +goose StatementBegin
CREATE FUNCTION translation_unconfirmed_from(p_translation_id bigint) RETURNS text
    LANGUAGE sql STABLE
    AS $$
    SELECT CASE WHEN h.kind = 'unconfirmed' AND h.details->>'source' = 'unconfirm' THEN h.details->>'from' END
    FROM translation_history h
    WHERE h.translation_id = p_translation_id
    ORDER BY h.created_at DESC, h.id DESC
    LIMIT 1
$$;
-- +goose StatementEnd

-- Whether a segment's text is a machine's approval and not a person's: nobody
-- edited it, and either an AI verdict approved it, or it carries no AI verdict
-- and was auto-approved until an Unconfirm that is still the newest thing in
-- its history. An approval of such a segment by a bulk confirm, a lock or a
-- step's scope puts it back to auto-approved, so the text never reaches TM as
-- a person's. A verdict that does not approve makes the text a person's to
-- confirm.
-- +goose StatementBegin
CREATE FUNCTION translation_machine_approved(p_translation_id bigint, p_edited_by bigint, p_predict_outcome predict_outcome) RETURNS boolean
    LANGUAGE sql STABLE
    AS $$
    SELECT p_edited_by IS NULL
       AND (COALESCE(p_predict_outcome IN ('approved', 'ape_approved'), false)
            OR (p_predict_outcome IS NULL
                AND COALESCE(translation_unconfirmed_from(p_translation_id) = 'auto_approved', false)))
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION translation_machine_approved(bigint, bigint, predict_outcome);
DROP FUNCTION translation_unconfirmed_from(bigint);
