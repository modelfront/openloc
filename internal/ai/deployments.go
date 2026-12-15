package ai

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	db "openloc/internal/database/sqlcgen"
)

// Azure deployments. An Azure request names a DEPLOYMENT — a name the resource
// owner picks, such as "prod-translator" — not a model, and a resource key
// cannot list them. The admin types each deployment with the OpenAI model it
// runs (its base model) on the connection. The deployment name goes on the
// wire; the base model decides the request parameters and schema support, the
// way the model id does for OpenAI. The Azure integration knows the base
// models (Catalog.Deployments).

// Deployment is one model deployment an Azure connection serves.
type Deployment struct {
	Name      string `json:"name"`
	BaseModel string `json:"base_model"`
}

// MaxDeployments caps the list on one connection. A resource with more than
// this is not a realistic setup, and the cap bounds the save transaction.
const MaxDeployments = 50

// deploymentName is Azure's own rule for deployment names: letters, digits,
// '-', '_' and '.', starting with a letter or digit, at most 64 characters.
var deploymentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidateDeployments trims and checks a connection's deployment list, and
// returns it cleaned with a client-safe message ("" = valid). The Azure
// integration decides which base models it takes.
func (c *Catalog) ValidateDeployments(ctx context.Context, tenantID int64, in []Deployment) ([]Deployment, string, error) {
	if len(in) > MaxDeployments {
		return nil, fmt.Sprintf("A connection can list at most %d deployments.", MaxDeployments), nil
	}
	out := make([]Deployment, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, d := range in {
		d.Name = strings.TrimSpace(d.Name)
		d.BaseModel = strings.ToLower(strings.TrimSpace(d.BaseModel))
		if !deploymentName.MatchString(d.Name) {
			return nil, fmt.Sprintf("%q is not a valid deployment name. Use letters, digits, '-', '_' or '.', up to 64 characters.", d.Name), nil
		}
		if seen[d.Name] {
			return nil, fmt.Sprintf("Deployment %q is listed twice.", d.Name), nil
		}
		seen[d.Name] = true
		out = append(out, d)
	}
	byBase, err := c.baseModels(ctx, tenantID, out)
	if err != nil {
		return nil, "", err
	}
	for _, d := range out {
		if _, ok := byBase[d.BaseModel]; !ok {
			return nil, fmt.Sprintf("%q is not an OpenAI text model. Enter the model the deployment runs, for example gpt-5 or gpt-4.1-mini.", d.BaseModel), nil
		}
	}
	return out, "", nil
}

// DeploymentQuerier is the slice of the querier deployment lookups need.
type DeploymentQuerier interface {
	GetAIDeployment(ctx context.Context, arg db.GetAIDeploymentParams) (db.GetAIDeploymentRow, error)
}

// BaseModelFor resolves the base model behind a model on a connection. It is
// "" for every vendor but Azure, and an error when an Azure connection does not
// list the deployment.
func BaseModelFor(ctx context.Context, q DeploymentQuerier, tenantID int64, provider string, connectionID int64, model string) (string, error) {
	if provider != ProviderAzure {
		return "", nil
	}
	d, err := q.GetAIDeployment(ctx, db.GetAIDeploymentParams{
		ConnectionID: connectionID, Name: strings.TrimSpace(model), TenantID: tenantID,
	})
	if err != nil {
		return "", fmt.Errorf("azure deployment %q on connection %d: %w", model, connectionID, err)
	}
	return d.BaseModel, nil
}
