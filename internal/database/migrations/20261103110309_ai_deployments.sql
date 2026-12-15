-- +goose Up
-- The model deployments an Azure connection serves. Azure names a request's
-- model by DEPLOYMENT, a name the resource owner picks, and a resource key
-- cannot list them (that takes the control plane). The admin types them; the
-- base model is what the deployment runs and decides the request parameters.
--
-- Rows belong to their connection and are replaced as a set when the
-- connection is saved, so they hard-delete with it.
CREATE TABLE ai_deployments (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    connection_id bigint NOT NULL REFERENCES ai_connections(id) ON DELETE CASCADE,
    name          text NOT NULL,
    base_model    text NOT NULL,
    sort_order    integer NOT NULL DEFAULT 0,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (connection_id, name)
);

-- +goose Down
DROP TABLE ai_deployments;
