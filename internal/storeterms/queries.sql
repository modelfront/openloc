-- name: GetStoreTermsState :one
-- The organization's Store Terms record, and whether it must accept them at
-- sign-in (it existed before the step). trial_waiting: staff gave it a
-- trial in the Store that has not started (a mark and no Store state yet).
-- For the hosted papers of a shared server, read through test_of (a test
-- organization follows its organization): whether it ticked them.
-- customer: vendor and demo organizations never tick.
SELECT
    EXISTS (SELECT 1 FROM store_terms_signin_required r WHERE r.tenant_id = t.id)::boolean AS signin_required,
    (EXISTS (SELECT 1 FROM shared_trial_waiting w WHERE w.tenant_id = t.id)
     AND NOT EXISTS (SELECT 1 FROM shared_org_access o WHERE o.tenant_id = t.id))::boolean AS trial_waiting,
    a.user_id, a.terms_version, a.accepted_at,
    (t.kind = 'customer')::boolean AS customer,
    EXISTS (SELECT 1 FROM hosted_papers_acceptances h WHERE h.tenant_id = COALESCE(t.test_of, t.id))::boolean AS papers_accepted
FROM tenants t
LEFT JOIN store_terms_acceptances a ON a.tenant_id = t.id
WHERE t.id = $1;

-- name: GetPapersOrganization :one
-- The organization a tick counts for: a test organization's organization.
SELECT COALESCE(test_of, id)::bigint FROM tenants WHERE id = $1;

-- name: AcceptStoreTerms :exec
-- The first acceptance is kept: a later one, also of a newer version,
-- changes nothing.
INSERT INTO store_terms_acceptances (tenant_id, user_id, terms_version)
VALUES ($1, $2, $3)
ON CONFLICT (tenant_id) DO NOTHING;

-- name: AcceptHostedPapers :exec
-- The organization's tick on the hosted papers. The first one is kept.
INSERT INTO hosted_papers_acceptances (tenant_id, user_id, papers)
VALUES (@tenant_id, @user_id, @papers)
ON CONFLICT (tenant_id) DO NOTHING;

-- name: GetHostedPapers :one
-- The organization's tick on the hosted papers.
SELECT papers, accepted_at FROM hosted_papers_acceptances WHERE tenant_id = @tenant_id;
