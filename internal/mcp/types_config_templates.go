package mcp

import (
	"openloc/internal/analysisbands"
	"openloc/internal/filterprofile"
)

// Template and QA profile payloads for the config tools (types_config.go).

type ListTemplatesIn struct {
	Query  string `json:"query,omitempty" jsonschema:"optional text the template name must contain"`
	Cursor int64  `json:"cursor,omitempty" jsonschema:"next_cursor from the previous page; omit for the first page"`
	Limit  int    `json:"limit,omitempty" jsonschema:"page size, default 50, max 200"`
}

// TemplateSummary is what a project made from the template starts with.
type TemplateSummary struct {
	TemplateID      int64    `json:"template_id"`
	Name            string   `json:"name"`
	ProjectName     string   `json:"project_name,omitempty"`
	SourceLanguage  string   `json:"source_language,omitempty"`
	TargetLanguages []string `json:"target_languages"`
	CustomerID      int64    `json:"customer_id,omitempty"`
	Domain          string   `json:"domain,omitempty"`
}

type TemplateList struct {
	Templates  []TemplateSummary `json:"templates"`
	NextCursor int64             `json:"next_cursor,omitempty"`
	HasMore    bool              `json:"has_more"`
}

type GetTemplateIn struct {
	TemplateID int64 `json:"template_id" jsonschema:"the template, from openloc_list_templates"`
}

// TemplateDetail is a template with the settings a project copies from it.
type TemplateDetail struct {
	TemplateSummary
	FuzzyThreshold     float32 `json:"fuzzy_threshold"`
	MtOnUpload         bool    `json:"mt_on_upload"`
	TmOnUpload         bool    `json:"tm_on_upload"`
	AutoComplete       bool    `json:"auto_complete"`
	TMSaveAutoApproved bool    `json:"tm_save_auto_approved"`
	LinguistTerms      string  `json:"linguist_terms"`
	// AnalysisBands is the template's own analysis bands with their
	// weights; null follows the organization's.
	AnalysisBands *analysisbands.Setup `json:"analysis_bands"`
	// FilterProfiles are the filter profile per format; a format left out
	// uses its Default.
	FilterProfiles        []filterprofile.Choice `json:"filter_profiles"`
	SublanguagePenaltyPct int32                  `json:"sublanguage_penalty_pct"`
	NearExactPenaltyPct   int32                  `json:"near_exact_penalty_pct"`
	ReversePenaltyPct     int32                  `json:"reverse_penalty_pct"`
	QAProfileID           int64                  `json:"qa_profile_id,omitempty"`
	SegmentationProfileID int64                  `json:"segmentation_profile_id,omitempty"`
	MTRouterID            int64                  `json:"mt_router_id,omitempty"`
	MTRouterName          string                 `json:"mt_router_name,omitempty"`
	WorkflowID            int64                  `json:"workflow_id,omitempty"`
	WorkflowName          string                 `json:"workflow_name,omitempty"`
	TMProfileID           int64                  `json:"tm_profile_id,omitempty"`
	TMProfileName         string                 `json:"tm_profile_name,omitempty"`
	WorkflowSteps         []string               `json:"workflow_steps"`
	// ProjectsCreated counts projects made from this template. They keep their
	// own copy of its settings.
	ProjectsCreated int64 `json:"projects_created"`
}

type CreateTemplateIn struct {
	Name            string   `json:"name" jsonschema:"the template's name"`
	ProjectName     string   `json:"project_name,omitempty" jsonschema:"the name a new project starts with; default the template name"`
	SourceLanguage  string   `json:"source_language,omitempty" jsonschema:"optional source language code"`
	TargetLanguages []string `json:"target_languages,omitempty" jsonschema:"optional target language codes"`
	CustomerID      int64    `json:"customer_id,omitempty" jsonschema:"optional customer, from openloc_list_customers"`
	Domain          string   `json:"domain,omitempty" jsonschema:"optional value of the Domain label, from openloc_list_labels"`
	WorkflowID      int64    `json:"workflow_id,omitempty" jsonschema:"optional: the library workflow to copy, from openloc_list_workflows; without one the template has no steps"`
	MTRouterID      int64    `json:"mt_router_id,omitempty" jsonschema:"MT router, from openloc_list_mt_routers"`
	QAProfileID     int64    `json:"qa_profile_id,omitempty" jsonschema:"QA profile, from openloc_list_qa_profiles"`
	TMProfileID     int64    `json:"tm_profile_id,omitempty" jsonschema:"TM profile to follow"`
	// SegmentationProfileID, left out, takes the suggested profile for the
	// source language.
	SegmentationProfileID int64            `json:"segmentation_profile_id,omitempty" jsonschema:"segmentation profile, from openloc_list_segmentation_profiles; default the suggested one for the source language"`
	MtOnUpload            *bool            `json:"mt_on_upload,omitempty" jsonschema:"machine-translate files on upload; default true"`
	TmOnUpload            *bool            `json:"tm_on_upload,omitempty" jsonschema:"fill translation memory matches on upload; default true"`
	AutoComplete          *bool            `json:"auto_complete,omitempty" jsonschema:"complete a job's step when every segment is confirmed; default true"`
	TMSaveAutoApproved    *bool            `json:"tm_save_auto_approved,omitempty" jsonschema:"Save to TM (openloc_save_job_to_tm) also writes segments approved by an AI step or the assistant; default false"`
	InlineHTML            *bool            `json:"inline_html,omitempty" jsonschema:"older switch for strings in JSON, PO, TXT and Excel files: true picks each format's Default file configuration, false its Plain text strings configuration. filter_profile_ids wins per format"`
	LinguistTerms         *string          `json:"linguist_terms,omitempty" jsonschema:"whether linguists may add terms from the editor and the status their terms get: off, pending or approved; default pending"`
	FilterProfileIDs      map[string]int64 `json:"filter_profile_ids,omitempty" jsonschema:"file configuration per file format (html, xlsx, json_i18n, po, txt, markdown, xml, svg, flare, idml), from openloc_list_filter_profiles; 0 goes back to the format's Default. Applies to files uploaded afterwards"`
	FuzzyThreshold        *float32         `json:"fuzzy_threshold,omitempty" jsonschema:"lowest TM match score used, 0 to 1; default 0.75"`
}

type DuplicateTemplateIn struct {
	TemplateID int64 `json:"template_id" jsonschema:"the template to copy, from openloc_list_templates"`
}

// UpdateTemplateIn is a partial edit: an omitted field keeps its value. For
// the id fields, 0 clears.
type UpdateTemplateIn struct {
	TemplateID            int64                `json:"template_id" jsonschema:"the template to change, from openloc_list_templates"`
	Name                  *string              `json:"name,omitempty" jsonschema:"a new name"`
	ProjectName           *string              `json:"project_name,omitempty" jsonschema:"the name a new project starts with; empty clears"`
	SourceLanguage        *string              `json:"source_language,omitempty" jsonschema:"source language code; empty clears"`
	TargetLanguages       []string             `json:"target_languages,omitempty" jsonschema:"the full list of target language codes; replaces the stored one"`
	CustomerID            *int64               `json:"customer_id,omitempty" jsonschema:"customer from openloc_list_customers; 0 clears"`
	Domain                *string              `json:"domain,omitempty" jsonschema:"value of the Domain label, from openloc_list_labels; empty clears"`
	MTRouterID            *int64               `json:"mt_router_id,omitempty" jsonschema:"MT router from openloc_list_mt_routers; 0 clears"`
	QAProfileID           *int64               `json:"qa_profile_id,omitempty" jsonschema:"QA profile from openloc_list_qa_profiles; 0 clears"`
	TMProfileID           *int64               `json:"tm_profile_id,omitempty" jsonschema:"TM profile to follow from now on"`
	SegmentationProfileID *int64               `json:"segmentation_profile_id,omitempty" jsonschema:"segmentation profile from openloc_list_segmentation_profiles; it must suit the source language. There is no clear"`
	MtOnUpload            *bool                `json:"mt_on_upload,omitempty"`
	TmOnUpload            *bool                `json:"tm_on_upload,omitempty"`
	AutoComplete          *bool                `json:"auto_complete,omitempty"`
	TMSaveAutoApproved    *bool                `json:"tm_save_auto_approved,omitempty"`
	InlineHTML            *bool                `json:"inline_html,omitempty" jsonschema:"older switch for strings in JSON, PO, TXT and Excel files: true picks each format's Default file configuration, false its Plain text strings configuration. filter_profile_ids wins per format"`
	LinguistTerms         *string              `json:"linguist_terms,omitempty"`
	FilterProfileIDs      map[string]int64     `json:"filter_profile_ids,omitempty" jsonschema:"file configuration per file format (html, xlsx, json_i18n, po, txt, markdown, xml, svg, flare, idml), from openloc_list_filter_profiles; 0 goes back to the format's Default. Applies to files uploaded afterwards"`
	FuzzyThreshold        *float32             `json:"fuzzy_threshold,omitempty" jsonschema:"0 to 1; refused while the template follows a TM profile"`
	SublanguagePenaltyPct *int32               `json:"sublanguage_penalty_pct,omitempty" jsonschema:"refused while the template follows a TM profile"`
	NearExactPenaltyPct   *int32               `json:"near_exact_penalty_pct,omitempty" jsonschema:"refused while the template follows a TM profile"`
	ReversePenaltyPct     *int32               `json:"reverse_penalty_pct,omitempty" jsonschema:"penalty for a match from a TM used in the reverse language pair, 0-100; refused while the template follows a TM profile"`
	AnalysisBands         *analysisbands.Setup `json:"analysis_bands,omitempty" jsonschema:"own analysis bands with their weights, each a whole percent from 0 to 100: repetitions, tm_101, tm_100, new and qe, and fuzzy, a list of 1 to 6 bands as {min, weight_pct}, highest min first, each min from 1 to 99. Lower matches count as new; qe is the QE approved weight, kept with the bands and not applied by analyses. Applies to analyses run afterwards"`
	AnalysisBandsFollow   bool                 `json:"analysis_bands_follow_org,omitempty" jsonschema:"true: the template follows the organization's analysis bands again"`
	Confirm
}

// --- QA profiles --------------------------------------------------------------

type ListQAProfilesIn struct{}

type QAProfileSummary struct {
	QAProfileID int64  `json:"qa_profile_id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type QAProfileList struct {
	Profiles []QAProfileSummary `json:"profiles"`
}

type GetQAProfileIn struct {
	QAProfileID int64 `json:"qa_profile_id" jsonschema:"the profile, from openloc_list_qa_profiles"`
}

type QARule struct {
	RuleID    int64          `json:"rule_id"`
	CheckType string         `json:"check_type"`
	Enabled   bool           `json:"enabled"`
	Severity  string         `json:"severity"`
	Config    map[string]any `json:"config"`
}

type QAProfileDetail struct {
	QAProfileSummary
	Rules []QARule `json:"rules"`
	// UsedBy counts the projects and templates that run this profile.
	UsedBy int64 `json:"used_by"`
}

// QARuleIn is one check of a profile.
type QARuleIn struct {
	RuleID    int64          `json:"rule_id,omitempty" jsonschema:"regex rules only: the rule to replace, from openloc_get_qa_profile; omit to add a new regex rule"`
	CheckType string         `json:"check_type" jsonschema:"one of: consistency, date_consistency, empty_target, forbidden_terms, length_limit, number_consistency, number_format, placeables, punctuation, regex, tag_checks, target_identical_to_source, terminology, time_consistency, unit_conversion, whitespace"`
	Enabled   *bool          `json:"enabled,omitempty" jsonschema:"default true"`
	Severity  string         `json:"severity,omitempty" jsonschema:"error (default), warning or info"`
	Config    map[string]any `json:"config,omitempty" jsonschema:"check options, as returned by openloc_get_qa_profile. number_format takes {\"mode\": \"allow\"} (the source's or the target language's separators) or {\"mode\": \"require\"} (the target language's only), and optional \"languages\": [{\"language\": \"es\", \"decimal\": \".\", \"group\": \",\"}] to set how a language writes numbers (decimal \".\" or \",\"; group \",\", \".\", \" \", \"'\" or \"\" for none; \"es\" covers every Spanish locale, \"es-mx\" only itself), used by the number checks only while number_format is on (kept, unused, while it is off); placeables takes {\"urls_emails\": true, \"codes\": true, \"variables\": true} to pick which placeables it compares, and whitespace takes {\"multiple_spaces\": true, \"leading_trailing\": true, \"before_punctuation\": true} to pick what it reports (each defaults to true); length_limit flags a target with more characters than its segment's limit from the file, and takes {\"max_length\": 30} as the fixed limit of a segment whose file gives none (0 or absent: only segments with a limit from the file are checked); send the whole config, it replaces the stored one. Required for regex: {name, mode (target_must_not_match, target_must_match, source_match_target_not, source_must_not_match), pattern (Go RE2 syntax, matched against the text as the editor shows it, each tag as its label such as <1>, </1> or {1}), source_pattern (source_match_target_not only), message (shown in every finding), target_languages (empty = all; \"fr\" covers every French locale), ignore_case}"`
}

type CreateQAProfileIn struct {
	Name        string     `json:"name" jsonschema:"the profile's name"`
	Description string     `json:"description,omitempty"`
	Rules       []QARuleIn `json:"rules,omitempty" jsonschema:"optional first rules; a profile with no enabled rule reports nothing"`
}

type UpdateQAProfileIn struct {
	QAProfileID int64  `json:"qa_profile_id" jsonschema:"the profile to change, from openloc_list_qa_profiles"`
	Name        string `json:"name" jsonschema:"the profile's name (send the current one to keep it)"`
	Description string `json:"description,omitempty" jsonschema:"replaces the stored description"`
	Confirm
}

type UpsertQARulesIn struct {
	QAProfileID int64      `json:"qa_profile_id" jsonschema:"the profile, from openloc_list_qa_profiles"`
	Rules       []QARuleIn `json:"rules" jsonschema:"rules to create or replace: one per built-in check type, any number of regex rules; rules not listed stay as they are"`
	Confirm
}

type DeleteQAProfileIn struct {
	QAProfileID int64 `json:"qa_profile_id" jsonschema:"the profile to delete, from openloc_list_qa_profiles"`
	Confirm
}

type DeleteQARuleIn struct {
	QAProfileID int64 `json:"qa_profile_id" jsonschema:"the profile, from openloc_list_qa_profiles"`
	RuleID      int64 `json:"rule_id" jsonschema:"the regex rule to delete, from openloc_get_qa_profile; a built-in rule is switched off with enabled false instead"`
	Confirm
}
