package metrics

import (
	"fmt"
	"strconv"
	"strings"
)

// LabelDimPrefix marks a dimension that reads a project label: "label:12" is the
// value a project picked for label definition 12. Every measure accepts it,
// because every join graph ends in projects (alias p). Labels are tenant data,
// so they cannot be registry constants; the id is bound as a parameter and only
// the alias index reaches the SQL text.
const LabelDimPrefix = "label:"

// LabelDimKey is the dimension key for a label definition.
func LabelDimKey(definitionID int64) string {
	return LabelDimPrefix + strconv.FormatInt(definitionID, 10)
}

// ParseLabelDim returns the definition id of a "label:<id>" key. Only positive
// decimal ids are accepted, so the key is safe to use as a quoted alias.
func ParseLabelDim(key string) (int64, bool) {
	rest, ok := strings.CutPrefix(key, LabelDimPrefix)
	if !ok || rest == "" || strings.TrimLeft(rest, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 {
		return 0, false
	}
	return id, true
}

// Supports reports whether a measure accepts key as a dimension: one it
// declares, a time grain, or a label.
func Supports(measure, key string) bool { return Scope{}.Supports(measure, key) }

// labelJoins resolves label keys to LEFT JOINs, one per distinct label, so a
// label used as both dimension and filter is joined once. The definition is
// pinned to the project's tenant: another tenant's id matches nothing and reads
// as empty.
type labelJoins struct {
	bind  func(any) string
	alias map[int64]string
	sql   []string
}

func newLabelJoins(bind func(any) string) *labelJoins {
	return &labelJoins{bind: bind, alias: map[int64]string{}}
}

// expr returns the value expression for a label definition, adding its join on
// first use.
func (j *labelJoins) expr(id int64) string {
	if a, ok := j.alias[id]; ok {
		return a + ".value"
	}
	n := len(j.alias)
	ld, pl, lv := fmt.Sprintf("ld_l%d", n), fmt.Sprintf("pl_l%d", n), fmt.Sprintf("lv_l%d", n)
	j.sql = append(j.sql, fmt.Sprintf(`LEFT JOIN label_definitions %[1]s ON %[1]s.id = %[4]s AND %[1]s.tenant_id = p.tenant_id AND %[1]s.deleted_at IS NULL
LEFT JOIN project_labels %[2]s ON %[2]s.project_id = p.id AND %[2]s.label_definition_id = %[1]s.id
LEFT JOIN label_values %[3]s ON %[3]s.id = %[2]s.label_value_id AND %[3]s.deleted_at IS NULL`, ld, pl, lv, j.bind(id)))
	j.alias[id] = lv
	return lv + ".value"
}

// from appends the label joins to a measure's graph.
func (j *labelJoins) from(graph string) string {
	if len(j.sql) == 0 {
		return graph
	}
	return graph + "\n" + strings.Join(j.sql, "\n")
}
