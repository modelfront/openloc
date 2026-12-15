package chat

import (
	"context"
	"encoding/json"
	"slices"

	"openloc/internal/ai"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// The issue report flow of a conversation. It starts when the report playbook
// loads and ends when a report is sent. History replays text only, so while
// the flow is active the playbook goes into the system prompt: its rules hold
// on every message, not only in the turn that loaded it. Loading the playbook
// also offers the best model of the chat's vendor that is not very expensive,
// once per report.

const (
	reportPlaybookName  = "report-an-issue"
	reportIssueToolName = "openloc_report_issue"
	// maxOfferedModels is how many models the offer shows, besides the
	// current one.
	maxOfferedModels = 2
)

// reportFlowEnds are the issue tools whose successful call ends the flow: a
// sent report, or a follow-up on one already sent.
var reportFlowEnds = map[string]bool{
	reportIssueToolName:              true,
	"openloc_update_issue":           true,
	"openloc_reply_to_issue":         true,
	"openloc_answer_issue_questions": true,
}

// modelOfferNote follows the playbook in the tool result when the model offer
// is shown.
const modelOfferNote = "\n\n(The user now sees buttons to switch this chat to a smarter model. " +
	"Say in one sentence that a smarter model is better for filing a ticket, and stop there: " +
	"ask nothing else and do not call suggest_replies in this message. Their choice comes back " +
	"as their next message; then follow the playbook.)"

// ModelOption is one button of a model offer. A click sends Reply on model ID;
// Keep is the button that stays on the current model.
type ModelOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Reply string `json:"reply"`
	Keep  bool   `json:"keep,omitempty"`
}

// applyReportFlow adds the report playbook to the system prompt while the
// conversation files a report, and otherwise prepares the model offer for
// when the playbook loads. Neither happens where the playbook is not offered.
func (h *Handler) applyReportFlow(ctx context.Context, rows []db.ChatMessage, claims *auth.Claims, model string, system *SystemPrompt, opts *RunOptions) {
	pb, ok := findPlaybook(reportPlaybookName)
	if !ok || !slices.Contains(pb.Roles, claims.Role) || !pb.offeredIn(opts.IssueReports, opts.Vendor) {
		return
	}
	if reportFlowActive(rows) {
		system.Stable += "\n\nEarlier in this conversation the user started an issue report with you. While they are " +
			"still working on that report, follow this playbook until it is sent. When they have moved on to " +
			"something else, answer normally and do not apply the playbook's rules:\n\n# " +
			pb.Title + "\n\n" + pb.Body
		return
	}
	offer, err := h.modelOffer(ctx, claims.TenantID, model)
	if err != nil {
		logging.Warn(ctx, err, "listing the models to offer for an issue report failed", "chat-model-offer-failed")
		return
	}
	opts.ModelOffer = offer
}

// reportFlowActive reports whether the latest successful load of the report
// playbook is in the history the model sees, with no sent report or
// follow-up after it. A preview is not a sent call.
func reportFlowActive(rows []db.ChatMessage) bool {
	active := false
	for _, row := range replayWindow(rows) {
		if row.Role != "assistant" || len(row.ToolCalls) == 0 {
			continue
		}
		var calls []ToolCallSummary
		if err := json.Unmarshal(row.ToolCalls, &calls); err != nil {
			continue
		}
		for _, c := range calls {
			switch {
			case !c.OK:
			case c.Name == getPlaybookToolName && c.Playbook == reportPlaybookName:
				active = true
			case reportFlowEnds[c.Name] && !c.Preview:
				active = false
			}
		}
	}
	return active
}

// modelOffer is the offer of a smarter model of the current model's vendor:
// its best two models that are not very expensive, the first recommended,
// then the current model to keep. nil when the current model is that
// recommended model or a better one, or when the vendor has no other model
// to recommend. Every model listed is selectable: the vendor's key is the one
// this turn runs on.
func (h *Handler) modelOffer(ctx context.Context, tenantID int64, current string) ([]ModelOption, error) {
	provider := providerForModel(current)
	models, vendorID, err := h.rankedPickerModels(ctx, tenantID, provider)
	if err != nil {
		return nil, err
	}
	// Only models better than the current one are candidates.
	currentLabel := current
	var candidates []ai.Model
	for _, m := range models {
		if m.ID == current {
			currentLabel = modelLabel(m)
			break
		}
		if len(candidates) < maxOfferedModels && !veryExpensive(vendorID(m)) {
			candidates = append(candidates, m)
		}
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	offer := make([]ModelOption, 0, len(candidates)+1)
	for i, m := range candidates {
		label := modelLabel(m)
		button := label
		if i == 0 {
			button += " (recommended)"
		}
		offer = append(offer, ModelOption{ID: m.ID, Label: button, Reply: "Use " + label})
	}
	keep := "Keep " + currentLabel
	return append(offer, ModelOption{ID: current, Label: keep, Reply: keep, Keep: true}), nil
}

// rankedPickerModels is pickerModels best first, with the vendor model id
// each one ranks by: Langdock's own id without the chat's prefix, and for an
// Azure deployment its base model.
func (h *Handler) rankedPickerModels(ctx context.Context, tenantID int64, provider string) ([]ai.Model, func(ai.Model) string, error) {
	if provider == ai.ProviderAzure {
		deps, err := h.azureChatDeployments(ctx, tenantID)
		if err != nil {
			return nil, nil, err
		}
		base := make(map[string]string, len(deps))
		for _, d := range deps {
			base[azureModelPrefix+d.Name] = d.BaseModel
		}
		vendorID := func(m ai.Model) string { return base[m.ID] }
		return rankChatModels(provider, azurePickerModels(deps), vendorID), vendorID, nil
	}
	vendorID := func(m ai.Model) string { return m.ID }
	if provider == ai.ProviderLangdock {
		vendorID = func(m ai.Model) string {
			id, _ := langdockModel(m.ID)
			return id
		}
	}
	models, err := h.pickerModels(ctx, tenantID, provider)
	if err != nil {
		return nil, nil, err
	}
	return rankChatModels(provider, models, vendorID), vendorID, nil
}

func modelLabel(m ai.Model) string {
	if m.Label != "" {
		return m.Label
	}
	return m.ID
}

// playbookArg is the playbook a get_playbook call names, or "".
func playbookArg(args json.RawMessage) string {
	var in struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(args, &in) != nil {
		return ""
	}
	return in.Name
}
