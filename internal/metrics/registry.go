package metrics

// measures is THE whitelist. Adding an entry means adding: a definition the
// model can quote, a frozen join graph, and a cross-tenant integration test
// (see integration_test.go — a measure without one doesn't ship).
var measures = map[string]measure{
	"words_processed": {
		definition: "Source words of segments a human confirmed or edited in the period " +
			"(translation_history kind='human' or 'approved' — a confirm that changed the " +
			"text, or one that approved it unchanged). Each translation counts once per " +
			"dimension combination, so repeated saves of the same segment don't inflate " +
			"the number. Returns words, segments and source characters.",
		from:         historyGraph,
		where:        "th.kind IN ('human', 'approved') AND " + notLockOnly,
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		values: []valueCol{
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "characters", expr: "COALESCE(SUM(char_count), 0)", unit: "characters"},
		},
		dims:      []string{"target_language", "source_language", "user", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"source_volume": {
		definition: "Source volume that entered translation in the period: every translation " +
			"(a segment in one target language) once, dated when it was created, with its " +
			"source words. Not an activity count — a segment's history does not add to it. " +
			"Group by 'origin' for how it was first filled (tm, mt, ape, file_import; empty = " +
			"nothing automatic), by 'status' for where it stands now, and by 'tm_band' for TM " +
			"leverage (100%, 95-99%, 85-94%, 75-84%, 50-74%, Below 50%, No match). " +
			"Returns segments, words and source characters.",
		from:     translationGraph,
		timeExpr: "t.created_at",
		values: []valueCol{
			{name: "words", expr: "COALESCE(SUM(s.word_count), 0)", unit: "words"},
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "characters", expr: "COALESCE(SUM(length(s.source_text)), 0)", unit: "characters"},
		},
		dims:      []string{"origin", "status", "tm_band", "target_language", "source_language", "project", "project_id", "customer"},
		dimSource: translationDims,
	},

	"portal_words_requested": {
		definition: "Source volume people sent through the translation portal in the period: " +
			"every translation of a portal request (a segment in one target language) once, " +
			"dated when it was created. Group by 'user' for who asked and by the languages " +
			"for the pair. Returns words, segments and source characters.",
		from:     portalGraph,
		where:    "p.created_via = 'portal'",
		timeExpr: "t.created_at",
		values: []valueCol{
			{name: "words", expr: "COALESCE(SUM(s.word_count), 0)", unit: "words"},
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "characters", expr: "COALESCE(SUM(length(s.source_text)), 0)", unit: "characters"},
		},
		dims:      []string{"user", "source_language", "target_language", "project", "project_id", "customer"},
		dimSource: portalDims,
	},

	"portal_text_words": {
		definition: "Text people translated on the spot in the portal (pasted text, by app, API or " +
			"assistant), which makes no project: each target language of a text once, dated when " +
			"it was translated. Files sent through the portal are in portal_words_requested. " +
			"Group by 'user' for who asked and by the languages for the pair. Returns words, " +
			"segments, characters and texts.",
		from:      portalTextGraph,
		tenantCol: "pt.tenant_id",
		timeExpr:  "pt.created_at",
		values: []valueCol{
			{name: "words", expr: "COALESCE(SUM(pt.words), 0)", unit: "words"},
			{name: "segments", expr: "COALESCE(SUM(pt.segments), 0)", unit: "segments"},
			{name: "characters", expr: "COALESCE(SUM(pt.characters), 0)", unit: "characters"},
			{name: "texts", expr: "COUNT(*)", unit: "texts"},
		},
		dims:      []string{"user", "source_language", "target_language"},
		dimSource: portalTextDims,
	},

	"segments_by_origin": {
		definition: "Translations touched in the period, split by history event kind " +
			"(tm, mt, ape, human, propagation, file_import). Each translation counts once per " +
			"kind per dimension combination. Group by 'kind' to get the origin split. " +
			"Status events (approved, auto_approved, unconfirmed) are excluded — they change " +
			"no text, so they have no origin. Returns segments, words and source characters.",
		from: historyGraph,
		// Listed, not excluded: an IN list can use the (kind, created_at) index,
		// where NOT IN reads every history row in the range.
		where:        "th.kind IN (" + sqlList(originKinds) + ")",
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		values: []valueCol{
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "characters", expr: "COALESCE(SUM(char_count), 0)", unit: "characters"},
		},
		dims:      []string{"kind", "mt_engine", "target_language", "source_language", "user", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"mt_engine_usage": {
		definition: "Segments machine-translated in the period and their source words, by MT " +
			"engine (translation_history kind='mt' with an engine attributed). Each translation " +
			"counts once per dimension combination even if retranslated. " +
			"Returns segments, words and source characters.",
		from:         historyGraph,
		where:        "th.kind = 'mt' AND th.mt_engine_id IS NOT NULL",
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		values: []valueCol{
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "characters", expr: "COALESCE(SUM(char_count), 0)", unit: "characters"},
		},
		dims:      []string{"mt_engine", "target_language", "source_language", "user", "project", "project_id", "customer"},
		dimSource: historyDims,
	},

	"ai_engine_usage": {
		definition: "Segments sent to an AI engine in the period, and their source words, by AI " +
			"engine: translated by AI machine translation, or reviewed by quality prediction and " +
			"post-editing, whether approved as they were or post-edited (translation_history with " +
			"an AI engine attributed). A segment the engine neither approved nor post-edited leaves " +
			"no record and is not counted, so a quality-prediction-only engine counts only its " +
			"approvals. Group by 'ai_purpose' to split AI machine translation from QE/APE. " +
			"Vendor MT engines (DeepL, Google) are NOT included — see mt_engine_usage. " +
			"Returns segments, words and source characters.",
		from: historyGraph,
		// Every row an AI engine wrote: mt (AI MT), ape (post-edited) and
		// auto_approved (approved as it was). A rejection writes none.
		where:        "th.ai_engine_id IS NOT NULL",
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		values: []valueCol{
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "characters", expr: "COALESCE(SUM(char_count), 0)", unit: "characters"},
		},
		dims:      []string{"ai_engine", "ai_purpose", "target_language", "source_language", "user", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"ai_token_usage": {
		definition: "Tokens spent on AI provider calls in the period, by AI engine, provider or " +
			"model (ai_usage_events). One row per API call, so this counts API COST rather than " +
			"volume — a thousand words may be one call or thirty. Group by 'ai_purpose' to split " +
			"machine translation from post-editing. Calls with no project (chat, previews) are " +
			"recorded but not included here. Returns input, output and total tokens, and calls.",
		from:     aiUsageGraph,
		timeExpr: "e.created_at",
		values: []valueCol{
			// Cast back to bigint: SUM over a bigint column yields NUMERIC, which
			// would reach the client as a decimal string while every other
			// measure returns a plain integer. Token counts have no fractions.
			{name: "input_tokens", expr: "COALESCE(SUM(e.input_tokens), 0)::bigint", unit: "tokens"},
			{name: "output_tokens", expr: "COALESCE(SUM(e.output_tokens), 0)::bigint", unit: "tokens"},
			{name: "total_tokens", expr: "COALESCE(SUM(e.input_tokens + e.output_tokens), 0)::bigint", unit: "tokens", derived: true},
			{name: "calls", expr: "COUNT(*)", unit: "calls"},
		},
		dims:      []string{"ai_engine", "ai_purpose", "provider", "model", "project", "project_id", "customer"},
		dimSource: aiUsageDims,
	},

	"auto_approved": {
		definition: "Source words quality prediction cleared WITHOUT a human, dated when it " +
			"cleared them: the approval events — the MT/TM accepted as-is ('approved'), or " +
			"post-editing fixed it and the fix was accepted ('ape_approved'). Group by " +
			"'segment_type' to split MT from TM, or by 'predict_outcome' to split accepted-as-is " +
			"from APE-corrected. Returns words, segments and source characters.",
		from: historyGraph,
		// Only the approval events count, so a later edit, or an approval a
		// person puts back after an Unconfirm, neither re-dates the approval nor
		// adds a 'human' bucket. ape_needs_review and rejected are excluded: APE
		// produced something, but a person still had to look.
		where: "t.predict_outcome IN ('approved', 'ape_approved') AND ((th.kind = 'auto_approved' AND " + notReapproval + ") " +
			"OR (th.kind = 'ape' AND th.details->>'predict_outcome' = 'ape_approved')) AND " + notLockOnly,
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		values: []valueCol{
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "segments", expr: "COUNT(*)", unit: "segments"},
			{name: "characters", expr: "COALESCE(SUM(char_count), 0)", unit: "characters"},
		},
		dims:      []string{"segment_type", "kind", "predict_outcome", "ai_engine", "mt_engine", "target_language", "source_language", "user", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"editing_time": {
		definition: "Minutes of active human editing recorded on save events in the period " +
			"(sum of per-event editing time; automation events carry none). 'events' is the " +
			"number of timed saves.",
		from:     historyGraph,
		where:    "th.editing_time_ms IS NOT NULL",
		timeExpr: "th.created_at",
		values: []valueCol{
			{name: "minutes", expr: "ROUND(COALESCE(SUM(th.editing_time_ms), 0) / 60000.0, 1)::float8", unit: "minutes"},
			{name: "events", expr: "COUNT(*)", unit: "events"},
		},
		dims:      []string{"user", "target_language", "source_language", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"post_edit_effort": {
		definition: "Average character edit distance of human edits in the period (proxy for " +
			"post-editing effort; higher = more rewriting), the same as a percent of the " +
			"segment's source characters ('edit_rate'), plus the number of edit events. " +
			"Group by 'segment_type' to compare edits of MT, TM and imported text.",
		from:     historyGraph,
		where:    "th.kind = 'human' AND th.edit_distance IS NOT NULL",
		timeExpr: "th.created_at",
		values: []valueCol{
			{name: "avg_edit_distance", expr: "ROUND(AVG(th.edit_distance), 1)::float8", average: true, unit: "edit distance"},
			{name: "edit_rate", expr: "ROUND((AVG(th.edit_distance::float8 / NULLIF(" + carryCharCount + ", 0)) * 100)::numeric, 1)::float8", average: true, unit: "percent"},
			{name: "events", expr: "COUNT(*)", unit: "events"},
		},
		dims:      []string{"segment_type", "user", "target_language", "source_language", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"words_per_hour": {
		definition: "Editing speed: source words per hour of active editing, over the human " +
			"confirms in the period that recorded editing time. Each translation's words count " +
			"once per dimension combination, and all of its editing time counts, so a segment " +
			"edited over three visits is one segment at the time of all three. Returns " +
			"words_per_hour (an average), words and hours.",
		from:         historyGraph,
		where:        "th.kind IN ('human', 'approved') AND th.editing_time_ms > 0",
		timeExpr:     "th.created_at",
		distinctUnit: historyUnit,
		windowSums:   []windowSum{{name: "editing_ms", expr: "th.editing_time_ms"}},
		values: []valueCol{
			{name: "words_per_hour", expr: "ROUND(SUM(word_count) * 3600000.0 / NULLIF(SUM(editing_ms), 0))::float8", average: true, unit: "words per hour"},
			{name: "words", expr: "COALESCE(SUM(word_count), 0)", unit: "words"},
			{name: "hours", expr: "ROUND(COALESCE(SUM(editing_ms), 0) / 3600000.0, 2)::float8", unit: "hours"},
		},
		dims:      []string{"user", "target_language", "source_language", "project", "project_id", "customer", "workflow_step"},
		dimSource: historyDims,
	},

	"step_turnaround": {
		definition: "Workflow steps people completed in the period, dated by completion: " +
			"average hours from the step becoming active to its completion, and how many " +
			"finished on time, late, or with no deadline. Only human and hybrid steps count: " +
			"AI and pre-translation steps are left out. A reopened step counts once, when it " +
			"is completed again, with the time of its last round. 'user' is the step's " +
			"assignee; to its client, a step a vendor holds reads as the vendor organization.",
		from:     stepGraph,
		where:    "jsa.status = 'completed' AND jsa.completed_at IS NOT NULL AND ws.step_type IN ('human', 'hybrid')",
		timeExpr: "jsa.completed_at",
		values: []valueCol{
			{name: "avg_hours", expr: "ROUND((AVG(EXTRACT(EPOCH FROM jsa.completed_at - jsa.started_at)) / 3600)::numeric, 1)::float8", average: true, unit: "hours"},
			{name: "on_time", expr: "COUNT(*) FILTER (WHERE jsa.deadline IS NOT NULL AND jsa.completed_at <= jsa.deadline)", unit: "steps"},
			{name: "late", expr: "COUNT(*) FILTER (WHERE jsa.deadline IS NOT NULL AND jsa.completed_at > jsa.deadline)", unit: "steps"},
			{name: "no_deadline", expr: "COUNT(*) FILTER (WHERE jsa.deadline IS NULL)", unit: "steps"},
		},
		dims:      []string{"workflow_step", "user", "target_language", "source_language", "project", "project_id", "customer"},
		dimSource: stepDims,
	},

	"qa_issues": {
		definition: "Open QA findings, by check type and severity, dated by the QA run that last " +
			"found them. A segment holds one finding per check: a re-check replaces it, and a " +
			"finding that stops firing is removed. Ignored findings are not counted.",
		from: qaGraph,
		// Ignored findings read as "no issue" everywhere else (job QA counts,
		// analytics, the editor).
		where:    "NOT qr.ignored",
		timeExpr: "qr.created_at",
		values: []valueCol{
			{name: "issues", expr: "COUNT(*)", unit: "issues"},
		},
		dims:      []string{"check_type", "severity", "target_language", "source_language", "project", "project_id", "customer"},
		dimSource: qaDims,
	},
}

// carries maps the fact columns a two-layer (distinctUnit) measure needs to
// haul from the inner dedup select into the outer aggregate. The outer value
// exprs reference these by alias (e.g. SUM(word_count)); single-layer
// measures reference table aliases directly.
var carries = map[string]string{
	// A history row a split or join moved keeps the counts of the segment it
	// was written for; every other row reads its segment's.
	"word_count": "COALESCE((th.details->>'word_count')::int, s.word_count)",
	// Source characters, counted the same way every measure counts words: off
	// the segment, deduped per translation. Cheap enough to carry on every
	// two-layer measure rather than gate it per measure.
	"char_count": carryCharCount,
}

// carryCharCount is a history row's source characters: the ones a split or
// join recorded on it, else its segment's.
const carryCharCount = "COALESCE((th.details->>'char_count')::int, length(s.source_text))"

// historyUnit is what history measures count once: a translation, or for an
// event a join moved onto another row, the translation it was written for.
const historyUnit = "COALESCE((th.details->>'translation_id')::bigint, t.id)"

// Definitions returns measure name → human definition, for the tool
// description. Sorted iteration is the caller's job if it needs stable order.
func Definitions() map[string]string { return Scope{}.Definitions() }

// IsTimeGrain reports whether key is one of the time grains every measure
// accepts as a dimension. Grains are never valid as FILTERS — they have no
// entry in a measure's dimSource.
func IsTimeGrain(key string) bool { return timeGrains[key] }

// DimensionsFor returns the dimension keys (including time grains) a measure
// supports, or nil if the measure is unknown.
func DimensionsFor(name string) []string { return Scope{}.DimensionsFor(name) }

// ValueColumn is one output column as a chart builder needs it: its name and
// what it counts.
type ValueColumn struct {
	Name string `json:"name"`
	// Unit is what the number counts. Two columns may share one axis only when
	// their units match.
	Unit string `json:"unit"`
	// Average marks a non-additive column — never gap-filled, never folded.
	Average bool `json:"average,omitempty"`
}

// ValueColumnsWithUnits lists a measure's output columns with their units, in
// declaration order.
func ValueColumnsWithUnits(name string) []ValueColumn {
	m, ok := measures[name]
	if !ok {
		return nil
	}
	out := make([]ValueColumn, 0, len(m.values))
	for _, v := range m.values {
		out = append(out, ValueColumn{Name: v.name, Unit: v.unit, Average: v.average})
	}
	return out
}

// CategoricalDimensionsFor is DimensionsFor without the time grains: the
// dimensions that name a THING rather than a bucket of time. A picker offering
// "split by week" alongside a weekly axis is offering nonsense.
func CategoricalDimensionsFor(name string) []string { return Scope{}.CategoricalDimensionsFor(name) }

// ValueColumnsFor lists the value columns a measure returns, in the order it
// declares them. Callers use it to decide whether a control is meaningful: a
// unit dropdown only makes sense where the measure returns more than one of
// words / segments / characters.
func ValueColumnsFor(name string) []string {
	m, ok := measures[name]
	if !ok {
		return nil
	}
	out := make([]string, 0, len(m.values))
	for _, v := range m.values {
		out = append(out, v.name)
	}
	return out
}
