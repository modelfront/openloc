package template

import (
	"encoding/json"
	"net/http"
	"strings"

	"openloc/internal/analysisbands"
	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/settings"
)

// HandleUpdate applies a partial edit (see Update). Every field is tri-state:
// absent keeps the stored value. `mt_on_upload` is a *bool so a partial PATCH
// cannot flip it to false, and `qa_profile_id` / `mt_router_id` /
// `customer_id` are raw JSON so absent, null and an id are told apart.
func (h *Handler) HandleUpdate(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "templateID")
	if err != nil {
		httputil.BadRequest(w, "invalid template ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())

	var req struct {
		Name       *string `json:"name"`
		MtOnUpload *bool   `json:"mt_on_upload"`
		TmOnUpload *bool   `json:"tm_on_upload"`
		// Absent leaves the stored value.
		AutoComplete       *bool           `json:"auto_complete"`
		TMSaveAutoApproved *bool           `json:"tm_save_auto_approved"`
		LinguistTerms      *string         `json:"linguist_terms"`
		MTRouterID         json.RawMessage `json:"mt_router_id"`
		// TM match penalties — absent leaves the stored value.
		SublanguagePenaltyPct *int32 `json:"sublanguage_penalty_pct"`
		NearExactPenaltyPct   *int32 `json:"near_exact_penalty_pct"`
		ReversePenaltyPct     *int32 `json:"reverse_penalty_pct"`
		// Absent leaves the stored value.
		TMLookupOrder  *string         `json:"tm_lookup_order"`
		FuzzyThreshold *float32        `json:"fuzzy_threshold"`
		QAProfileID    json.RawMessage `json:"qa_profile_id"`
		// Absent keeps the stored profile while it fits the language.
		SegmentationProfileID *int64 `json:"segmentation_profile_id"`
		// Per format; a null id goes back to the Default, a format left out
		// keeps its choice.
		FilterProfileIDs map[string]*int64 `json:"filter_profile_ids"`
		// Absent keeps, null follows the organization, a setup sets own bands
		// and weights.
		AnalysisBands json.RawMessage `json:"analysis_bands"`
		// Link to a TM profile; `null` is refused (use the detach endpoint).
		TMProfileID     json.RawMessage `json:"tm_profile_id"`
		CustomerID      json.RawMessage `json:"customer_id"`
		ProjectName     *string         `json:"project_name"`
		Domain          *string         `json:"domain"`
		SourceLanguage  *string         `json:"source_language"`
		TargetLanguages []string        `json:"target_languages"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	in := UpdateInput{
		Name: req.Name, MtOnUpload: req.MtOnUpload, TmOnUpload: req.TmOnUpload,
		AutoComplete: req.AutoComplete, FuzzyThreshold: req.FuzzyThreshold,
		TMSaveAutoApproved:    req.TMSaveAutoApproved,
		LinguistTerms:         req.LinguistTerms,
		SublanguagePenaltyPct: req.SublanguagePenaltyPct, NearExactPenaltyPct: req.NearExactPenaltyPct, ReversePenaltyPct: req.ReversePenaltyPct,
		TMLookupOrder: req.TMLookupOrder, SegmentationProfile: req.SegmentationProfileID,
		FilterProfiles: req.FilterProfileIDs,
		ProjectName:    req.ProjectName, Domain: req.Domain,
		SourceLanguage: req.SourceLanguage, TargetLanguages: req.TargetLanguages,
	}
	if len(req.CustomerID) > 0 {
		in.Customer.Set = true
		if strings.TrimSpace(string(req.CustomerID)) != "null" {
			var n int64
			if err := json.Unmarshal(req.CustomerID, &n); err != nil {
				httputil.BadRequest(w, "invalid customer_id (must be null or integer)")
				return
			}
			in.Customer.ID = &n
		}
	}
	if in.QAProfile, err = parseQAProfileID(req.QAProfileID, "qa_profile_id"); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	if in.AnalysisBands, err = analysisbands.ParsePatch(req.AnalysisBands); err != nil {
		h.writeError(w, r, err, "update")
		return
	}
	if in.MTRouter.ID, in.MTRouter.Set, err = settings.ParseNullableIDPatch(req.MTRouterID, "mt_router_id"); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	if in.LinkTMProfile, _, err = settings.ParseTMProfileIDPatch(req.TMProfileID); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	tmpl, profile, err := Update(r.Context(), h.queries, h.pool, tenantID, id, in)
	if err != nil {
		h.writeError(w, r, err, "update")
		return
	}
	h.respondTemplate(w, r, tmpl, profile, http.StatusOK)
}
