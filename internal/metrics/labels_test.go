package metrics

import (
	"errors"
	"strings"
	"testing"
)

func TestParseLabelDim(t *testing.T) {
	if id, ok := ParseLabelDim("label:12"); !ok || id != 12 {
		t.Errorf("label:12 = %d, %v", id, ok)
	}
	for _, bad := range []string{"label:", "label:abc", "label:-1", "label:0", "label:1 OR 1=1", "label:+3", "customer", "label:99999999999999999999"} {
		if _, ok := ParseLabelDim(bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
}

// A label id binds as a parameter on every measure; only the join alias index
// reaches the SQL text.
func TestCompileLabelDimensionBindsID(t *testing.T) {
	for name, m := range measures {
		if m.tenantCol != "" {
			// No project, so no labels: refused rather than joined.
			if _, err := compile(Scope{TenantID: 7}, Request{Measure: name, Dimensions: []string{"label:9876"}, From: from, To: to}); err == nil {
				t.Errorf("%s: a label dimension on a measure without projects should be refused", name)
			}
			continue
		}
		c := mustCompile(t, Request{Measure: name, Dimensions: []string{"label:9876"}, From: from, To: to})
		if strings.Contains(c.sql, "9876\n") || strings.Contains(c.sql, "= 9876") {
			t.Errorf("%s: label id spliced into SQL:\n%s", name, c.sql)
		}
		if c.args[3] != int64(9876) {
			t.Errorf("%s: args %v", name, c.args)
		}
		if !strings.Contains(c.sql, "ld_l0.tenant_id = p.tenant_id") {
			t.Errorf("%s: label join not tenant-pinned:\n%s", name, c.sql)
		}
		if !strings.Contains(c.sql, `lv_l0.value AS "label:9876"`) {
			t.Errorf("%s: label not selected under its key:\n%s", name, c.sql)
		}
	}
}

// One label used as both split and filter is joined once; two labels get two
// joins.
func TestCompileLabelJoinsDeduplicate(t *testing.T) {
	c := mustCompile(t, Request{
		Measure:    "source_volume",
		Dimensions: []string{"label:5"},
		Filters:    map[string]string{"label:5": "Legal", "label:7": "Germany"},
		From:       from, To: to,
	})
	if n := strings.Count(c.sql, "LEFT JOIN label_definitions ld_l"); n != 2 {
		t.Errorf("want 2 label joins, got %d:\n%s", n, c.sql)
	}
	if !strings.Contains(c.sql, "LOWER(lv_l0.value) = LOWER($5)") || !strings.Contains(c.sql, "LOWER(lv_l1.value) = LOWER($7)") {
		t.Errorf("filters not on the label joins:\n%s", c.sql)
	}
}

func TestCompileLabelKeyValidation(t *testing.T) {
	cases := map[string]Request{
		"bad label dimension": {Measure: "source_volume", Dimensions: []string{"label:x"}, From: from, To: to},
		"bad label filter":    {Measure: "source_volume", Filters: map[string]string{"label:1;--": "a"}, From: from, To: to},
		"empty label filter":  {Measure: "source_volume", Filters: map[string]string{"label:1": " "}, From: from, To: to},
	}
	for name, req := range cases {
		if _, err := compile(Scope{TenantID: 1}, req); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: want ErrValidation, got %v", name, err)
		}
	}
}

func TestSupports(t *testing.T) {
	for _, k := range []string{"customer", "week", "label:3"} {
		if !Supports("source_volume", k) {
			t.Errorf("%s not supported", k)
		}
	}
	for _, k := range []string{"check_type", "label:x"} {
		if Supports("source_volume", k) {
			t.Errorf("%s supported", k)
		}
	}
	if Supports("nope", "week") {
		t.Error("unknown measure supported")
	}
}
