package metrics

import "strings"

// Join graphs. Frozen constants — the compiler never edits these, only
// appends parameterized predicates and the label joins (labels.go). All
// terminate in projects (alias p) so the tenant pin applies structurally.
const (
	// customerJoin reads a project's customer from its Customer label, exposed
	// as alias c. Shared by every graph so one customer filter narrows all of
	// them the same way; it needs alias p.
	customerJoin = `LEFT JOIN label_definitions ld_c ON ld_c.tenant_id = p.tenant_id
                               AND ld_c.system_key = 'customer' AND ld_c.deleted_at IS NULL
LEFT JOIN project_labels pl_c ON pl_c.project_id = p.id AND pl_c.label_definition_id = ld_c.id
LEFT JOIN label_values c ON c.id = pl_c.label_value_id AND c.deleted_at IS NULL`

	// translationToProject walks a translation (alias t) up to its project
	// (alias p), where the compiler pins the tenant.
	translationToProject = `JOIN segments s ON s.id = t.segment_id
JOIN files f ON f.id = s.file_id
JOIN projects p ON p.id = f.project_id
`

	// historyPerson joins a history row's writer (alias u) only when the row
	// is not a vendor's; translation_history.vendor_tenant_id is decided when
	// the row is written. A vendor's work reads as the vendor org (alias vt),
	// never its people.
	historyPerson = `LEFT JOIN users u ON u.id = th.created_by AND th.vendor_tenant_id IS NULL
LEFT JOIN tenants vt ON vt.id = th.vendor_tenant_id
`

	// vendorHistoryPerson is historyPerson for a vendor org reading its own
	// work: the writer is named whoever they are, since the scope pins the
	// rows to the vendor's (scope.go).
	vendorHistoryPerson = `LEFT JOIN users u ON u.id = th.created_by
LEFT JOIN tenants vt ON vt.id = th.vendor_tenant_id
`

	historyGraphHead = `translation_history th
JOIN translations t ON t.id = th.translation_id
` + translationToProject + `LEFT JOIN job_step_assignments jsa ON jsa.id = th.job_step_assignment_id
LEFT JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
`

	historyGraph = historyGraphHead + historyPerson + `LEFT JOIN mt_engines me ON me.id = th.mt_engine_id
` + customerJoin + `
LEFT JOIN ai_engines ais ON ais.id = th.ai_engine_id`

	// vendorHistoryGraph is the history graph a vendor org reads. It has no
	// engine or customer joins: those are the client's, and no vendor
	// dimension reads them.
	vendorHistoryGraph = historyGraphHead + vendorHistoryPerson

	// Token spend. Terminates in projects like the others, which is why a usage
	// row carries project_id: the compiler pins on `p.tenant_id`, so a call with
	// no project (chat, MT preview) is recorded but not chartable.
	aiUsageGraph = `ai_usage_events e
JOIN projects p ON p.id = e.project_id
` + customerJoin + `
LEFT JOIN ai_engines ais ON ais.id = e.ai_engine_id`

	qaGraph = `qa_results qr
JOIN translations t ON t.id = qr.translation_id
` + translationToProject + customerJoin

	// One row per translation (a segment in one target language), so every
	// segment counts once whatever its history.
	translationGraph = `translations t
` + translationToProject + customerJoin

	// One row per workflow step of a job (a step assignment). The person is
	// the assignee, or the vendor org for a vendor's task; the language is the
	// job's.
	stepGraphHead = `job_step_assignments jsa
JOIN jobs j ON j.id = jsa.job_id
JOIN files f ON f.id = j.file_id
JOIN projects p ON p.id = f.project_id
JOIN workflow_steps ws ON ws.id = jsa.workflow_step_id
`

	stepGraph = stepGraphHead + `LEFT JOIN users u ON u.id = jsa.assigned_to AND jsa.vendor_tenant_id IS NULL
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
` + customerJoin

	// translationGraph plus the project's creator (alias ru), who is the
	// customer of a portal request.
	portalGraph = `translations t
` + translationToProject + `LEFT JOIN users ru ON ru.id = p.created_by
` + customerJoin

	// vendorStepGraph is the step graph a vendor org reads: the assignee is
	// named whoever they are, and there is no customer join.
	vendorStepGraph = stepGraphHead + `LEFT JOIN users u ON u.id = jsa.assigned_to
LEFT JOIN tenants vt ON vt.id = jsa.vendor_tenant_id
`

	// Texts translated in the portal without a project, by who asked.
	portalTextGraph = `portal_text_usage pt
LEFT JOIN users ru ON ru.id = pt.user_id`
)

// graphTenantPins is the fact table's own tenant column, for the graphs whose
// fact table has one. The compiler pins it next to p.tenant_id, so a time
// range is read through the table's (tenant_id, created_at) index.
var graphTenantPins = map[string]string{
	historyGraph:       "th.tenant_id",
	vendorHistoryGraph: "th.tenant_id",
}

// dimensions shared by measures on the history graph.
var historyDims = map[string]dimension{
	"target_language": {expr: "t.target_language", normalizeLang: true},
	"source_language": {expr: "p.source_language", normalizeLang: true},
	"user":            {expr: "COALESCE(u.name, vt.name)"},
	"mt_engine":       {expr: "me.name"},
	"project":         {expr: "p.name"},
	"project_id":      {expr: "p.id", numeric: true},
	// Customer is a built-in label, so its "name" is the label value.
	"customer": {expr: "c.value"},
	"kind":     {expr: "th.kind::text"},
	// Where the text came from before this event: the kind of the translation's
	// last MT, TM or file-import row. Splits auto-approvals into "MT we trusted"
	// and "TM we trusted".
	"segment_type": {expr: "(SELECT h2.kind::text FROM translation_history h2 " +
		"WHERE h2.translation_id = th.translation_id AND h2.kind IN ('mt', 'tm', 'file_import') " +
		"AND h2.id < th.id ORDER BY h2.id DESC LIMIT 1)"},
	// How quality prediction resolved this translation. Four values:
	// approved / ape_approved / ape_needs_review / rejected.
	"predict_outcome": {expr: "t.predict_outcome::text"},
	// AI engines are attributed separately from vendor MT engines: "DeepL" and
	// "GPT-4o behind prompt X" are not comparable units, so they never share a
	// dimension. Keyed `ai_engine` to pair with `mt_engine`.
	"ai_engine":  {expr: "ais.name"},
	"ai_purpose": {expr: "ais.purpose"},
	// The workflow step the event happened in, by name: steps are copied per
	// settings profile, so grouping by name sums "Review" across projects.
	// Human confirms, step handoffs and the AI step's rows carry a step; MT and
	// TM rows do not, and read as empty.
	"workflow_step": {expr: "ws.name"},
}

// dimensions for the token-spend graph. Names match the history ones where they
// mean the same thing, so one dashboard control narrows both.
var aiUsageDims = map[string]dimension{
	"ai_engine":  {expr: "e.ai_engine_name"},
	"ai_purpose": {expr: "e.purpose"},
	"provider":   {expr: "e.provider"},
	"model":      {expr: "e.model"},
	"project":    {expr: "p.name"},
	"project_id": {expr: "p.id", numeric: true},
	"customer":   {expr: "c.value"},
}

var translationDims = map[string]dimension{
	"target_language": {expr: "t.target_language", normalizeLang: true},
	"source_language": {expr: "p.source_language", normalizeLang: true},
	"project":         {expr: "p.name"},
	"project_id":      {expr: "p.id", numeric: true},
	"customer":        {expr: "c.value"},
	// How the target was first filled: tm, mt, ape or file_import. Empty when
	// nothing automatic filled it — a person translated it, or nobody has yet.
	// A later human edit keeps it.
	"origin": {expr: "t.origin::text"},
	// Where the translation stands now: needs_review, approved, auto_approved…
	"status": {expr: "t.status::text"},
	// The TM match the translation was filled from, in the bands of the
	// project analysis. A segment no TM filled (MT, a person) is "No match".
	"tm_band": {expr: tmBandExpr},
}

var portalTextDims = map[string]dimension{
	"user":            {expr: "COALESCE(NULLIF(ru.name, ''), ru.email)"},
	"source_language": {expr: "pt.source_language", normalizeLang: true},
	"target_language": {expr: "pt.target_language", normalizeLang: true},
}

var portalDims = map[string]dimension{
	"user":            {expr: "COALESCE(NULLIF(ru.name, ''), ru.email)"},
	"target_language": {expr: "t.target_language", normalizeLang: true},
	"source_language": {expr: "p.source_language", normalizeLang: true},
	"project":         {expr: "p.name"},
	"project_id":      {expr: "p.id", numeric: true},
	"customer":        {expr: "c.value"},
}

// tmBandExpr buckets t.tm_match_percent like GetProjectAnalysisByFile, so a
// chart and the project's analysis agree. 101 (a context match) reads as 100%.
const tmBandExpr = `CASE
    WHEN t.origin = 'tm' AND t.tm_match_percent >= 100 THEN '100%'
    WHEN t.origin = 'tm' AND t.tm_match_percent >= 95 THEN '95-99%'
    WHEN t.origin = 'tm' AND t.tm_match_percent >= 85 THEN '85-94%'
    WHEN t.origin = 'tm' AND t.tm_match_percent >= 75 THEN '75-84%'
    WHEN t.origin = 'tm' AND t.tm_match_percent >= 50 THEN '50-74%'
    WHEN t.origin = 'tm' AND t.tm_match_percent IS NOT NULL THEN 'Below 50%'
    ELSE 'No match'
END`

var stepDims = map[string]dimension{
	"workflow_step":   {expr: "ws.name"},
	"user":            {expr: "COALESCE(u.name, vt.name)"},
	"target_language": {expr: "j.target_language", normalizeLang: true},
	"source_language": {expr: "p.source_language", normalizeLang: true},
	"project":         {expr: "p.name"},
	"project_id":      {expr: "p.id", numeric: true},
	"customer":        {expr: "c.value"},
}

var qaDims = map[string]dimension{
	"check_type":      {expr: "qr.check_type"},
	"severity":        {expr: "qr.severity"},
	"target_language": {expr: "t.target_language", normalizeLang: true},
	"source_language": {expr: "p.source_language", normalizeLang: true},
	"project":         {expr: "p.name"},
	"project_id":      {expr: "p.id", numeric: true},
	// Customer is a built-in label, so its "name" is the label value.
	"customer": {expr: "c.value"},
}

// originKinds are the history kinds that change a translation's text, which is
// what gives it an origin. The other kinds (statusKinds) are status events,
// and the split and join that reshape a segment without giving its text a new
// origin. Together they are every translation_history kind — pinned by an
// integration test, so a new kind has to be placed in one of them.
var (
	originKinds = []string{"tm", "mt", "ape", "human", "propagation", "file_import"}
	statusKinds = []string{"cleared", "approved", "auto_approved", "unconfirmed", "split", "joined"}
)

// notLockOnly keeps out the status rows of an Import XLIFF that changed only a
// segment's lock: they repeat the status the segment already had, so the
// History panel can name the lock, and approve nothing.
const notLockOnly = "(th.details->>'lock_only') IS DISTINCT FROM 'true'"

// notReapproval keeps out the event a person's bulk Confirm or lock records
// when it puts an unconfirmed auto-approval back: the AI approved the segment
// once, and that earlier event is the approval.
const notReapproval = "COALESCE(th.details->>'source', '') NOT IN ('confirm', 'lock')"

// sqlList renders constant identifiers as a SQL IN list: 'a', 'b'.
func sqlList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "'" + v + "'"
	}
	return strings.Join(quoted, ", ")
}

// timeGrains are dimension keys available on every measure; the compiler
// expands them over the measure's timeExpr. Range filters come from
// Request.From/To, never from these.
var timeGrains = map[string]bool{"day": true, "week": true, "month": true}
