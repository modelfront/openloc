package label

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// DomainKey is the built-in Domain label's system key.
const DomainKey = "domain"

// ProjectSystemValue is the value a project carries for a built-in label
// (customer, domain), or "" when it has none. Tenant-scoped.
func ProjectSystemValue(ctx context.Context, q db.Querier, tenantID, projectID int64, key string) (string, error) {
	v, err := q.GetProjectSystemLabelValue(ctx, db.GetProjectSystemLabelValueParams{
		ProjectID: projectID, TenantID: tenantID, SystemKey: &key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get project %s label: %w", key, err)
	}
	return v.Value, nil
}

// ProjectDomain is the project's Domain label value, or "" when it has none:
// the project domain for term lookups, QA and MT.
func ProjectDomain(ctx context.Context, q db.Querier, tenantID, projectID int64) (string, error) {
	return ProjectSystemValue(ctx, q, tenantID, projectID, DomainKey)
}

// TemplateSystemValues is each template's value for a built-in label, keyed
// by template id; a template with no pick is absent. Tenant-scoped.
func TemplateSystemValues(ctx context.Context, q db.Querier, tenantID int64, templateIDs []int64, key string) (map[int64]string, error) {
	out := make(map[int64]string, len(templateIDs))
	if len(templateIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListTemplateSystemLabelValues(ctx, db.ListTemplateSystemLabelValuesParams{
		TemplateIds: templateIDs, TenantID: tenantID, SystemKey: &key,
	})
	if err != nil {
		return nil, fmt.Errorf("list template %s labels: %w", key, err)
	}
	for _, r := range rows {
		out[r.TemplateID] = r.Value
	}
	return out, nil
}

// SystemValueByText is the tenant's live value of a built-in label that
// matches text case-insensitively, or a client error naming the label when
// there is none: a built-in label's values are a closed list.
func SystemValueByText(ctx context.Context, q db.Querier, tenantID int64, key, text string) (db.GetSystemLabelValueByTextRow, error) {
	v, err := q.GetSystemLabelValueByText(ctx, db.GetSystemLabelValueByTextParams{TenantID: tenantID, SystemKey: &key, Value: text})
	if errors.Is(err, pgx.ErrNoRows) {
		return v, httputil.NewClientError(fmt.Sprintf("%q is not a value of the %s label: add it on the Labels page first", text, strings.ToUpper(key[:1])+key[1:]))
	}
	if err != nil {
		return v, fmt.Errorf("find %s label value: %w", key, err)
	}
	return v, nil
}

// SetTemplateSystemValue picks a value of a built-in label for a template
// (matched as SystemValueByText does), or clears the pick when text is empty.
// The caller checks the template's tenant.
func SetTemplateSystemValue(ctx context.Context, q db.Querier, tenantID, templateID int64, key, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		if err := q.DeleteTemplateSystemLabel(ctx, db.DeleteTemplateSystemLabelParams{TemplateID: templateID, TenantID: tenantID, SystemKey: &key}); err != nil {
			return fmt.Errorf("clear template %s label: %w", key, err)
		}
		return nil
	}
	v, err := SystemValueByText(ctx, q, tenantID, key, text)
	if err != nil {
		return err
	}
	if err := q.SetTemplateLabel(ctx, db.SetTemplateLabelParams{
		TemplateID: templateID, LabelDefinitionID: v.LabelDefinitionID, LabelValueID: v.ID,
	}); err != nil {
		return fmt.Errorf("set template %s label: %w", key, err)
	}
	return nil
}

// TemplateDomain is the template's Domain label value, or "" when it has
// none: the domain a portal text translation sends to MT.
func TemplateDomain(ctx context.Context, q db.Querier, tenantID, templateID int64) (string, error) {
	v, err := TemplateSystemValues(ctx, q, tenantID, []int64{templateID}, DomainKey)
	if err != nil {
		return "", err
	}
	return v[templateID], nil
}
