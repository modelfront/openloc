-- name: GetNewestAppStoreUsageDay :one
-- Internal: the Store report — the newest day the daily words hold.
SELECT max(day)::date AS day FROM app_store_usage_daily;

-- name: RecordAppStoreUsage :exec
-- Internal: the Store report and the Usage page — words per
-- customer organization and UTC day in [from_at, to_at), and its storage. It
-- reads the history only through its (tenant_id, created_at) index range.
-- A translation is handled on the day of its first history row: its words go
-- to one match band (exact: a 100% or 101% TM match; fuzzy: any lower TM
-- match; else no match), or to repetitions when an earlier segment of the same
-- project, language and source text was handled that day. Processed words are
-- every handled word. New human words are the no-match words of a translation
-- a person confirms for the first time that day (not the assistant, not a step
-- hand-off, not the text a cancelled view puts back), repetitions left out. MT and AI words count every translation an
-- engine touched that day. Portal texts are no-match and processed words.
-- Confirmed segments count every translation a person confirms for the first
-- time that day, repetitions included. AI keys added are the keys of a
-- language model provider (@providers) created that day, invites sent the
-- invites created that day. Those three stay 0, unless the Store shares the
-- server (@shared), for an organization whose feature use setting is off or
-- changed on that day or later: counting starts with the next full UTC day.
-- Every organization gets a row for every day, with its storage as it is now:
-- tenant_storage, the files and MadCap Flare project zips of its live
-- projects. A test organization's rows are marked test. A day already
-- recorded is never changed.
WITH touched AS (
    SELECT h.tenant_id, (h.created_at AT TIME ZONE 'UTC')::date AS day, h.translation_id,
           min(h.created_at) AS first_at,
           min(h.created_at) FILTER (
               WHERE h.kind IN ('human', 'approved') AND h.created_by IS NOT NULL
                 AND COALESCE(h.details->>'confirmed_via', '') <> 'assistant'
                 AND COALESCE(h.details->>'source', '') NOT IN ('step_handoff', 'filtered_view_cancel')
           ) AS confirmed_at,
           bool_or(h.kind = 'mt' AND h.mt_engine_id IS NOT NULL) AS mt,
           bool_or(h.ai_engine_id IS NOT NULL) AS ai
    FROM tenants tn
    JOIN translation_history h ON h.tenant_id = tn.id
     AND h.created_at >= @from_at::timestamptz AND h.created_at < @to_at::timestamptz
    WHERE tn.kind = 'customer'
    GROUP BY h.tenant_id, day, h.translation_id
), worked AS (
    SELECT tc.tenant_id, tc.day, tc.mt, tc.ai, s.word_count::bigint AS words,
           NOT EXISTS (
               SELECT 1 FROM translation_history e
               WHERE e.translation_id = tc.translation_id AND e.created_at < tc.first_at
           ) AS handled,
           tc.confirmed_at IS NOT NULL AND NOT EXISTS (
               SELECT 1 FROM translation_history e
               WHERE e.translation_id = tc.translation_id AND e.created_at < tc.confirmed_at
                 AND e.kind IN ('human', 'approved') AND e.created_by IS NOT NULL
                 AND COALESCE(e.details->>'confirmed_via', '') <> 'assistant'
                 AND COALESCE(e.details->>'source', '') NOT IN ('step_handoff', 'filtered_view_cancel')
           ) AS first_confirm,
           CASE
               WHEN t.origin = 'tm' AND t.tm_match_percent >= 100 THEN 'exact'
               WHEN t.origin = 'tm' THEN 'fuzzy'
               ELSE 'no_match'
           END AS band,
           f.project_id, f.id AS file_id, t.target_language, s.id AS segment_id, s.source_text,
           s.position, s.sub_position
    FROM touched tc
    JOIN translations t ON t.id = tc.translation_id
    JOIN segments s ON s.id = t.segment_id
    JOIN files f ON f.id = s.file_id
), ranked AS (
    SELECT tenant_id, day, mt, ai, words, handled, first_confirm, band,
           ROW_NUMBER() OVER (
               PARTITION BY handled, day, project_id, target_language, source_text,
                            CASE WHEN source_text = '' THEN segment_id END
               ORDER BY file_id, position, sub_position, segment_id
           ) AS rn,
           ROW_NUMBER() OVER (
               PARTITION BY first_confirm, day, project_id, target_language, source_text,
                            CASE WHEN source_text = '' THEN segment_id END
               ORDER BY file_id, position, sub_position, segment_id
           ) AS rn_confirm
    FROM worked
), counted AS (
    SELECT tenant_id, day,
           sum(words) FILTER (WHERE handled AND rn = 1 AND band = 'exact')    AS words_exact,
           sum(words) FILTER (WHERE handled AND rn = 1 AND band = 'fuzzy')    AS words_fuzzy,
           sum(words) FILTER (WHERE handled AND rn > 1)                       AS words_repetitions,
           sum(words) FILTER (WHERE handled AND rn = 1 AND band = 'no_match') AS words_no_match,
           sum(words) FILTER (WHERE first_confirm AND rn_confirm = 1 AND band = 'no_match') AS new_human_words,
           sum(words) FILTER (WHERE handled) AS processed_words,
           sum(words) FILTER (WHERE mt) AS mt_words,
           sum(words) FILTER (WHERE ai) AS ai_words,
           count(*) FILTER (WHERE first_confirm) AS segments_confirmed
    FROM ranked
    GROUP BY tenant_id, day
    UNION ALL
    SELECT p.tenant_id, (p.created_at AT TIME ZONE 'UTC')::date AS day,
           0, 0, 0, sum(p.words), 0, sum(p.words),
           sum(p.words) FILTER (WHERE p.engine = 'mt'),
           sum(p.words) FILTER (WHERE p.engine = 'ai'),
           0
    FROM tenants tn
    JOIN portal_text_usage p ON p.tenant_id = tn.id
     AND p.created_at >= @from_at::timestamptz AND p.created_at < @to_at::timestamptz
    WHERE tn.kind = 'customer'
    GROUP BY p.tenant_id, day
), stored AS (
    SELECT tn.id AS tenant_id, tn.test_of IS NOT NULL AS test, s.storage_bytes,
           COALESCE(fs.send, true) AS send, fs.changed_at
    FROM tenants tn
    JOIN tenant_storage s ON s.tenant_id = tn.id
    LEFT JOIN feature_use_settings fs ON fs.tenant_id = tn.id
    WHERE tn.kind = 'customer'
), days AS (
    SELECT (d AT TIME ZONE 'UTC')::date AS day
    FROM generate_series(@from_at::timestamptz, @to_at::timestamptz, '1 day'::interval) AS d
    WHERE d < @to_at::timestamptz
), steps AS (
    SELECT d.day, st.tenant_id,
           @shared::boolean OR (st.send AND (st.changed_at IS NULL OR st.changed_at < (d.day::timestamp AT TIME ZONE 'UTC'))) AS on
    FROM days d
    CROSS JOIN stored st
)
INSERT INTO app_store_usage_daily (day, tenant_id, words_exact, words_fuzzy, words_repetitions, words_no_match,
                                   new_human_words, processed_words, mt_words, ai_words, segments_confirmed,
                                   ai_keys_added, invites_sent, storage_bytes, test)
SELECT d.day, st.tenant_id,
       COALESCE(sum(c.words_exact), 0), COALESCE(sum(c.words_fuzzy), 0), COALESCE(sum(c.words_repetitions), 0),
       COALESCE(sum(c.words_no_match), 0), COALESCE(sum(c.new_human_words), 0), COALESCE(sum(c.processed_words), 0),
       COALESCE(sum(c.mt_words), 0), COALESCE(sum(c.ai_words), 0),
       CASE WHEN sp.on THEN COALESCE(sum(c.segments_confirmed), 0) ELSE 0 END,
       CASE WHEN sp.on THEN (SELECT count(*) FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id
        WHERE v.tenant_id = st.tenant_id AND v.provider = ANY(@providers::text[])
          AND t.created_at >= (d.day::timestamp AT TIME ZONE 'UTC')
          AND t.created_at < ((d.day + 1)::timestamp AT TIME ZONE 'UTC')) ELSE 0 END,
       CASE WHEN sp.on THEN (SELECT count(*) FROM invites i
        WHERE i.tenant_id = st.tenant_id
          AND i.created_at >= (d.day::timestamp AT TIME ZONE 'UTC')
          AND i.created_at < ((d.day + 1)::timestamp AT TIME ZONE 'UTC')) ELSE 0 END,
       st.storage_bytes, st.test
FROM days d
CROSS JOIN stored st
JOIN steps sp ON sp.day = d.day AND sp.tenant_id = st.tenant_id
LEFT JOIN counted c ON c.day = d.day AND c.tenant_id = st.tenant_id
GROUP BY d.day, st.tenant_id, st.storage_bytes, st.test, sp.on
ON CONFLICT (day, tenant_id) DO NOTHING;

-- name: ListReportOrganizations :many
-- Internal: the Store report — every approved customer organization with
-- its numbers, the most users first: the number of its users' email domains,
-- never those domains. domain: the email domain that belongs to it, which
-- only a shared server sends. test_of: the organization a test organization belongs to.
-- papers: its tick on the hosted papers, NULL when none.
-- ai_credit_*: its trial AI credit, each budget's spend and switch. Test
-- organizations come after the others, so a cut report leaves them out
-- first. Each number is one grouped sub-select; the *_added and *_day
-- columns count the day [day_start, day_end).
SELECT tn.id, tn.name, tn.test_of, tn.domain,
       COALESCE(us.total, 0)::bigint AS users,          COALESCE(us.added, 0)::bigint AS users_added,
       COALESCE(dom.total, 0)::bigint AS email_domains, COALESCE(dom.added, 0)::bigint AS email_domains_added,
       COALESCE(mem.total, 0)::bigint AS memories,      COALESCE(mem.added, 0)::bigint AS memories_added,
       COALESCE(ent.total, 0)::bigint AS memory_entries, COALESCE(ent.added, 0)::bigint AS memory_entries_added,
       COALESCE(pr.total, 0)::bigint AS projects,       COALESCE(pr.added, 0)::bigint AS projects_added,
       COALESCE(fi.total, 0)::bigint AS files,          COALESCE(fi.added, 0)::bigint AS files_added,
       COALESCE(w.words_exact, 0)::bigint AS words_exact, COALESCE(w.day_words_exact, 0)::bigint AS day_words_exact,
       COALESCE(w.words_fuzzy, 0)::bigint AS words_fuzzy, COALESCE(w.day_words_fuzzy, 0)::bigint AS day_words_fuzzy,
       COALESCE(w.words_repetitions, 0)::bigint AS words_repetitions, COALESCE(w.day_words_repetitions, 0)::bigint AS day_words_repetitions,
       COALESCE(w.words_no_match, 0)::bigint AS words_no_match, COALESCE(w.day_words_no_match, 0)::bigint AS day_words_no_match,
       COALESCE(w.new_human_words, 0)::bigint AS new_human_words, COALESCE(w.day_new_human_words, 0)::bigint AS day_new_human_words,
       COALESCE(w.processed_words, 0)::bigint AS processed_words, COALESCE(w.day_processed_words, 0)::bigint AS day_processed_words,
       COALESCE(w.mt_words, 0)::bigint AS mt_words, COALESCE(w.day_mt_words, 0)::bigint AS day_mt_words,
       COALESCE(w.ai_words, 0)::bigint AS ai_words, COALESCE(w.day_ai_words, 0)::bigint AS day_ai_words,
       COALESCE(w.storage_bytes, 0)::bigint AS storage_bytes,
       hp.papers AS papers, hp.accepted_at AS papers_accepted_at,
       COALESCE(sa.ai_credit_spent_micros, 0)::bigint AS ai_credit_assistant_spent_micros,
       COALESCE(sa.ai_credit_translation_spent_micros, 0)::bigint AS ai_credit_translation_spent_micros,
       COALESCE(sa.ai_credit_on, false)::bool AS ai_credit_on,
       COALESCE(sa.ai_credit_translation_on, false)::bool AS ai_credit_translation_on
FROM tenants tn
LEFT JOIN (
    SELECT m.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE m.created_at >= @day_start::timestamptz AND m.created_at < @day_end::timestamptz) AS added
    FROM memberships m JOIN users u ON u.id = m.user_id
    WHERE m.disabled_at IS NULL AND u.is_active
    GROUP BY m.tenant_id
) us ON us.tenant_id = tn.id
LEFT JOIN (
    SELECT d.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE d.first_at >= @day_start::timestamptz AND d.first_at < @day_end::timestamptz) AS added
    FROM (
        SELECT m.tenant_id, lower(split_part(u.email, '@', 2)) AS domain, min(m.created_at) AS first_at
        FROM memberships m JOIN users u ON u.id = m.user_id
        WHERE m.disabled_at IS NULL AND u.is_active AND u.email LIKE '%@%'
        GROUP BY 1, 2
    ) d
    GROUP BY d.tenant_id
) dom ON dom.tenant_id = tn.id
LEFT JOIN (
    SELECT c.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE c.created_at >= @day_start::timestamptz AND c.created_at < @day_end::timestamptz) AS added
    FROM tm_collections c
    WHERE c.deleted_at IS NULL
    GROUP BY c.tenant_id
) mem ON mem.tenant_id = tn.id
LEFT JOIN (
    SELECT c.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE e.created_at >= @day_start::timestamptz AND e.created_at < @day_end::timestamptz) AS added
    FROM translation_memory e JOIN tm_collections c ON c.id = e.tm_id
    WHERE c.deleted_at IS NULL AND e.status = 'confirmed'
    GROUP BY c.tenant_id
) ent ON ent.tenant_id = tn.id
LEFT JOIN (
    SELECT p.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE p.created_at >= @day_start::timestamptz AND p.created_at < @day_end::timestamptz) AS added
    FROM projects p
    WHERE p.deleted_at IS NULL
    GROUP BY p.tenant_id
) pr ON pr.tenant_id = tn.id
LEFT JOIN (
    SELECT p.tenant_id, count(*) AS total,
           count(*) FILTER (WHERE f.created_at >= @day_start::timestamptz AND f.created_at < @day_end::timestamptz) AS added
    FROM files f JOIN projects p ON p.id = f.project_id
    WHERE p.deleted_at IS NULL
    GROUP BY p.tenant_id
) fi ON fi.tenant_id = tn.id
LEFT JOIN (
    SELECT d.tenant_id,
           sum(d.words_exact) AS words_exact, sum(d.words_exact) FILTER (WHERE d.day = @day::date) AS day_words_exact,
           sum(d.words_fuzzy) AS words_fuzzy, sum(d.words_fuzzy) FILTER (WHERE d.day = @day::date) AS day_words_fuzzy,
           sum(d.words_repetitions) AS words_repetitions, sum(d.words_repetitions) FILTER (WHERE d.day = @day::date) AS day_words_repetitions,
           sum(d.words_no_match) AS words_no_match, sum(d.words_no_match) FILTER (WHERE d.day = @day::date) AS day_words_no_match,
           sum(d.new_human_words) AS new_human_words, sum(d.new_human_words) FILTER (WHERE d.day = @day::date) AS day_new_human_words,
           sum(d.processed_words) AS processed_words, sum(d.processed_words) FILTER (WHERE d.day = @day::date) AS day_processed_words,
           sum(d.mt_words) AS mt_words, sum(d.mt_words) FILTER (WHERE d.day = @day::date) AS day_mt_words,
           sum(d.ai_words) AS ai_words, sum(d.ai_words) FILTER (WHERE d.day = @day::date) AS day_ai_words,
           sum(d.storage_bytes) FILTER (WHERE d.day = @day::date) AS storage_bytes
    FROM app_store_usage_daily d
    GROUP BY d.tenant_id
) w ON w.tenant_id = tn.id
LEFT JOIN hosted_papers_acceptances hp ON hp.tenant_id = tn.id
LEFT JOIN shared_org_access sa ON sa.tenant_id = tn.id
WHERE tn.kind = 'customer' AND tn.status = 'approved'
ORDER BY tn.test_of IS NOT NULL, users DESC, tn.id;

-- name: GetReportServerWords :one
-- Internal: the Store report — the server's words, deleted organizations
-- included and test organizations left out, in total and on @day, and its
-- storage on @day.
SELECT COALESCE(sum(words_exact), 0)::bigint AS words_exact,
       COALESCE(sum(words_fuzzy), 0)::bigint AS words_fuzzy,
       COALESCE(sum(words_repetitions), 0)::bigint AS words_repetitions,
       COALESCE(sum(words_no_match), 0)::bigint AS words_no_match,
       COALESCE(sum(new_human_words), 0)::bigint AS new_human_words,
       COALESCE(sum(processed_words), 0)::bigint AS processed_words,
       COALESCE(sum(mt_words), 0)::bigint AS mt_words,
       COALESCE(sum(ai_words), 0)::bigint AS ai_words,
       COALESCE(sum(words_exact) FILTER (WHERE day = @day::date), 0)::bigint AS day_words_exact,
       COALESCE(sum(words_fuzzy) FILTER (WHERE day = @day::date), 0)::bigint AS day_words_fuzzy,
       COALESCE(sum(words_repetitions) FILTER (WHERE day = @day::date), 0)::bigint AS day_words_repetitions,
       COALESCE(sum(words_no_match) FILTER (WHERE day = @day::date), 0)::bigint AS day_words_no_match,
       COALESCE(sum(new_human_words) FILTER (WHERE day = @day::date), 0)::bigint AS day_new_human_words,
       COALESCE(sum(processed_words) FILTER (WHERE day = @day::date), 0)::bigint AS day_processed_words,
       COALESCE(sum(mt_words) FILTER (WHERE day = @day::date), 0)::bigint AS day_mt_words,
       COALESCE(sum(ai_words) FILTER (WHERE day = @day::date), 0)::bigint AS day_ai_words,
       COALESCE(sum(storage_bytes) FILTER (WHERE day = @day::date), 0)::bigint AS storage_bytes
FROM app_store_usage_daily
WHERE NOT test;

-- name: ListTenantUsageMonths :many
-- An organization's numbers per UTC month from @from_day on, as the Usage page
-- shows them: the words of the month and the storage of its newest day.
SELECT to_char(date_trunc('month', d.day), 'YYYY-MM')::text AS month,
       sum(d.new_human_words)::bigint AS new_human_words,
       sum(d.processed_words)::bigint AS processed_words,
       (array_agg(d.storage_bytes ORDER BY d.day DESC))[1]::bigint AS storage_bytes,
       max(d.day)::date AS last_day
FROM app_store_usage_daily d
WHERE d.tenant_id = @tenant_id AND d.day >= @from_day::date
GROUP BY 1
ORDER BY 1;

-- name: GetPlanTenant :one
-- Internal: the organization whose plan counts for @tenant_id: a vendor
-- org's client, else the organization itself.
SELECT COALESCE(client_tenant_id, id)::bigint FROM tenants WHERE id = @tenant_id;

-- name: SumTenantWordsSince :one
-- An organization's words counted from @from_day on, against its plan's
-- limits.
SELECT COALESCE(sum(new_human_words), 0)::bigint AS new_human_words,
       COALESCE(sum(processed_words), 0)::bigint AS processed_words
FROM app_store_usage_daily
WHERE tenant_id = @tenant_id AND day >= @from_day::date;

-- name: SumServerWordsSince :one
-- Internal: the server's words counted from @from_day on, deleted
-- organizations included and test organizations left out, against the
-- server's plan's limits.
SELECT COALESCE(sum(new_human_words), 0)::bigint AS new_human_words,
       COALESCE(sum(processed_words), 0)::bigint AS processed_words
FROM app_store_usage_daily
WHERE day >= @from_day::date AND NOT test;

-- name: GetTenantStorageBytes :one
-- The bytes an organization stores now (tenant_storage).
SELECT COALESCE((SELECT s.storage_bytes FROM tenant_storage s WHERE s.tenant_id = @tenant_id), 0)::bigint;

-- name: GetServerStorageBytes :one
-- Internal: the bytes every customer organization but the test ones stores
-- now (tenant_storage).
SELECT COALESCE(sum(s.storage_bytes), 0)::bigint
FROM tenants tn
JOIN tenant_storage s ON s.tenant_id = tn.id
WHERE tn.kind = 'customer' AND tn.test_of IS NULL;

-- name: TakePlanDayWords :one
-- Adds @words to the bulk machine words a plan ran on @day, while that count
-- is under @allowance; no row when the day's allowance is used. tenant_id is
-- the organization whose plan it is, NULL for the server's plan.
INSERT INTO plan_day_words (day, tenant_id, words)
VALUES (@day::date, sqlc.narg('tenant_id')::bigint, @words::bigint)
ON CONFLICT (day, (COALESCE(tenant_id, 0))) DO UPDATE
SET words = plan_day_words.words + EXCLUDED.words
WHERE plan_day_words.words < @allowance::bigint
RETURNING words;

-- name: GivePlanDayWordsBack :exec
-- Takes @words off a plan's count of @day: work that was counted and then
-- not done.
UPDATE plan_day_words SET words = GREATEST(words - @words::bigint, 0)
WHERE day = @day::date AND COALESCE(tenant_id, 0) = COALESCE(sqlc.narg('tenant_id')::bigint, 0);

-- name: SumTestOrgUncountedWords :one
-- A test organization's bulk machine words counted as they ran, from
-- @from_day on, on the days its daily usage rows do not hold yet: the rows
-- are a day late, and a counted day holds its live words already.
SELECT COALESCE(sum(w.words), 0)::bigint
FROM plan_day_words w
WHERE w.tenant_id = @tenant_id AND w.day >= @from_day::date
  AND w.day > COALESCE((SELECT max(d.day) FROM app_store_usage_daily d WHERE d.tenant_id = @tenant_id), '-infinity'::date);

-- name: GetPlanDayWords :one
-- The bulk machine words a plan ran on @day; 0 when it ran none.
SELECT COALESCE((
    SELECT words FROM plan_day_words
    WHERE day = @day::date AND COALESCE(tenant_id, 0) = COALESCE(sqlc.narg('tenant_id')::bigint, 0)
), 0)::bigint;
