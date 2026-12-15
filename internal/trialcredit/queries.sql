-- name: GetTrialAICredit :one
-- The organization's trial AI credit, from its own Store answer only: a
-- vendor or test organization has none. in_trial: the answer says trial and
-- the trial has not ended.
SELECT a.ai_credit_cents, a.ai_credit_on, a.ai_credit_spent_micros,
       (a.state = 'trial' AND (a.access_ends_at IS NULL OR a.access_ends_at > now()))::bool AS in_trial
FROM shared_org_access a
JOIN tenants tn ON tn.id = a.tenant_id AND tn.kind = 'customer' AND tn.test_of IS NULL
WHERE a.tenant_id = @tenant_id;

-- name: SetTrialAICreditOn :exec
-- An owner or admin turns the organization's trial AI credit on or off; the
-- last one who turned it on, and when, stay.
UPDATE shared_org_access
SET ai_credit_on = @credit_on::bool,
    ai_credit_on_by = CASE WHEN @credit_on::bool THEN @user_id::bigint ELSE ai_credit_on_by END,
    ai_credit_on_at = CASE WHEN @credit_on::bool THEN now() ELSE ai_credit_on_at END
WHERE tenant_id = @tenant_id;

-- name: AddTrialAICreditSpent :exec
-- One model call's cost on the trial AI credit, in millionths of a dollar.
UPDATE shared_org_access
SET ai_credit_spent_micros = ai_credit_spent_micros + @micros::bigint
WHERE tenant_id = @tenant_id;
