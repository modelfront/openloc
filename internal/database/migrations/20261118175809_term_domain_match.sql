-- +goose Up
-- The one definition of "a concept's domain matches the project's domain":
-- the project has a domain and the concept's domain contains it, ignoring
-- case. The term lookups sort by it and return it; QA and the editor read the
-- returned value instead of matching again. A concept with no domain never
-- matches.
-- +goose StatementBegin
CREATE FUNCTION term_domain_match(concept_domain text, project_domain text)
RETURNS boolean
LANGUAGE sql IMMUTABLE PARALLEL SAFE
AS $$
  SELECT project_domain <> '' AND concept_domain ILIKE '%' || project_domain || '%'
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS term_domain_match(text, text);
