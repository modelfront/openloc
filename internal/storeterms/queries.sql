-- name: GetStoreTermsState :one
-- The organization's Store Terms record. A test organization follows its
-- organization, for the Store Terms and for the hosted papers of a shared
-- server. trial_waiting: staff gave it a trial in the Store that has not
-- started (a mark and no Store state yet). customer: vendor and demo
-- organizations never tick the hosted papers; demo: the shared read-only
-- demo organization, which never accepts.
SELECT
    (a.tenant_id IS NOT NULL)::boolean AS accepted,
    a.user_id, a.accepted_at, a.terms_version,
    h.papers AS hosted_papers,
    (EXISTS (SELECT 1 FROM shared_trial_waiting w WHERE w.tenant_id = t.id)
     AND NOT EXISTS (SELECT 1 FROM shared_org_access o WHERE o.tenant_id = t.id))::boolean AS trial_waiting,
    (t.kind = 'customer')::boolean AS customer,
    (t.kind = 'demo')::boolean AS demo,
    (h.tenant_id IS NOT NULL)::boolean AS papers_accepted
FROM tenants t
LEFT JOIN store_terms_acceptances a ON a.tenant_id = COALESCE(t.test_of, t.id)
LEFT JOIN hosted_papers_acceptances h ON h.tenant_id = COALESCE(t.test_of, t.id)
WHERE t.id = $1;

-- name: GetPapersOrganization :one
-- The organization a tick counts for: a test organization's organization.
SELECT COALESCE(test_of, id)::bigint FROM tenants WHERE id = $1;

-- name: AcceptStoreTerms :exec
-- The organization's yes, by @user_id: who, when, and the version the server
-- knew (NULL: none). A test organization's yes counts for its organization.
-- The first acceptance is kept.
INSERT INTO store_terms_acceptances (tenant_id, user_id, terms_version)
SELECT COALESCE(t.test_of, t.id), sqlc.narg(user_id)::bigint, sqlc.narg(terms_version)::text FROM tenants t WHERE t.id = @tenant_id
ON CONFLICT (tenant_id) DO NOTHING;

-- name: RenewStoreTerms :exec
-- The organization's yes to a newer version: it replaces the record.
INSERT INTO store_terms_acceptances (tenant_id, user_id, terms_version)
SELECT COALESCE(t.test_of, t.id), sqlc.narg(user_id)::bigint, @terms_version::text FROM tenants t WHERE t.id = @tenant_id
ON CONFLICT (tenant_id) DO UPDATE
SET user_id = EXCLUDED.user_id, terms_version = EXCLUDED.terms_version, accepted_at = now();

-- name: AcceptHostedPapers :exec
-- The organization's tick on the hosted papers. The first one is kept.
INSERT INTO hosted_papers_acceptances (tenant_id, user_id, papers)
VALUES (@tenant_id, @user_id, @papers)
ON CONFLICT (tenant_id) DO NOTHING;

-- name: RenewHostedPapers :exec
-- The organization's yes to newer versions of the hosted papers: the list
-- and the time are replaced.
UPDATE hosted_papers_acceptances SET papers = @papers, user_id = sqlc.narg(user_id), accepted_at = now()
WHERE tenant_id = @tenant_id;

-- name: GetHostedPapers :one
-- The organization's tick on the hosted papers.
SELECT papers, accepted_at FROM hosted_papers_acceptances WHERE tenant_id = @tenant_id;
