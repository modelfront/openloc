-- name: GetTrialAICredit :one
-- The organization's trial AI credit, from its own Store answer only: a
-- vendor or test organization has none. in_trial: the answer says trial and
-- the trial has not ended. ai_credit_cents, ai_credit_on and
-- ai_credit_spent_micros are the assistant's budget, the translation_ ones
-- AI translation's; with no translation limit of its own, translation's is
-- the assistant's.
SELECT a.ai_credit_cents,
       COALESCE(a.ai_credit_translation_cents, a.ai_credit_cents)::bigint AS ai_credit_translation_cents,
       a.ai_credit_on, a.ai_credit_translation_on,
       a.ai_credit_spent_micros, a.ai_credit_translation_spent_micros,
       (a.state = 'trial' AND (a.access_ends_at IS NULL OR a.access_ends_at > now()))::bool AS in_trial
FROM shared_org_access a
JOIN tenants tn ON tn.id = a.tenant_id AND tn.kind = 'customer' AND tn.test_of IS NULL
WHERE a.tenant_id = @tenant_id;

-- name: SetTrialAICreditAssistantOn :exec
-- An owner or admin turns the assistant's budget on or off; the last one who
-- turned a budget on, and when, stay. The one-budget flag
-- ai_credit_translation stays (ai_credit_on AND ai_credit_translation_on).
UPDATE shared_org_access
SET ai_credit_on = @credit_on::bool,
    ai_credit_assistant_on_at = CASE WHEN @credit_on::bool THEN now() ELSE ai_credit_assistant_on_at END,
    ai_credit_translation = @credit_on::bool AND ai_credit_translation_on,
    ai_credit_on_by = CASE WHEN @credit_on::bool THEN @user_id::bigint ELSE ai_credit_on_by END,
    ai_credit_on_at = CASE WHEN @credit_on::bool THEN now() ELSE ai_credit_on_at END
WHERE tenant_id = @tenant_id;

-- name: SetTrialAICreditTranslationOn :exec
-- An owner or admin turns AI translation's budget on or off; the last one who
-- turned a budget on, and when, stay. The one-budget flag
-- ai_credit_translation stays (ai_credit_on AND ai_credit_translation_on).
UPDATE shared_org_access
SET ai_credit_translation_on = @credit_on::bool,
    ai_credit_translation = ai_credit_on AND @credit_on::bool,
    ai_credit_on_by = CASE WHEN @credit_on::bool THEN @user_id::bigint ELSE ai_credit_on_by END,
    ai_credit_on_at = CASE WHEN @credit_on::bool THEN now() ELSE ai_credit_on_at END
WHERE tenant_id = @tenant_id;

-- name: AddTrialAICreditAssistantSpent :exec
-- One assistant model call's cost, in millionths of a dollar.
UPDATE shared_org_access
SET ai_credit_spent_micros = ai_credit_spent_micros + @micros::bigint
WHERE tenant_id = @tenant_id;

-- name: AddTrialAICreditTranslationSpent :exec
-- One AI translation or review call's cost, in millionths of a dollar.
UPDATE shared_org_access
SET ai_credit_translation_spent_micros = ai_credit_translation_spent_micros + @micros::bigint
WHERE tenant_id = @tenant_id;
