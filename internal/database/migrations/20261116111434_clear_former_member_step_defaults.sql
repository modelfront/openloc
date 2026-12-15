-- +goose Up
-- A workflow step's default assignee is a member of the step's org. Removing
-- a member clears them as default (auth.RemoveMember); this clears the
-- defaults that name someone who already left.
UPDATE workflow_steps ws SET default_assignee = NULL
FROM settings_profiles sp
WHERE sp.id = ws.settings_profile_id
  AND ws.default_assignee IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM memberships m
    WHERE m.tenant_id = sp.tenant_id AND m.user_id = ws.default_assignee
  );

UPDATE workflow_definition_steps wds SET default_assignee = NULL
FROM workflows w
WHERE w.id = wds.workflow_id
  AND wds.default_assignee IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM memberships m
    WHERE m.tenant_id = w.tenant_id AND m.user_id = wds.default_assignee
  );

-- An open task still on someone who left the org that gave it goes back to
-- the queue, as auth.RemoveMember does: the job's org for an ordinary task,
-- the vendor org for one in a vendor's queue (the vendor is kept). Done tasks
-- keep who did them. Only the matched rows are locked, and the open-status
-- filter keeps the scan to work in progress.
UPDATE job_step_assignments jsa SET assigned_to = NULL
FROM jobs j
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
WHERE j.id = jsa.job_id
  AND jsa.assigned_to IS NOT NULL
  AND jsa.status IN ('pending', 'in_progress')
  AND NOT EXISTS (
    SELECT 1 FROM memberships m
    WHERE m.user_id = jsa.assigned_to
      AND m.tenant_id = COALESCE(jsa.vendor_tenant_id, p.tenant_id)
  );

-- +goose Down
-- Nothing to undo: the cleared defaults and tasks named people outside the
-- org.
SELECT 1;
