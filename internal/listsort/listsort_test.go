package listsort

import (
	"encoding/base64"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

type row struct {
	ID   int64
	When *int64
}

var (
	idPart   = Part[row]{Expr: "%s", Column: "r.id", Cast: "bigint", Value: func(r row) any { return r.ID }}
	whenPart = Part[row]{Expr: "COALESCE(%s, 'infinity'::timestamptz)", Column: "r.at", Cast: "timestamptz", Nullable: true,
		Value: func(r row) any {
			if r.When == nil {
				return nil
			}
			return *r.When
		}}
	lastPart = Part[row]{Expr: "(%s IS NULL)", Column: "r.at", Cast: "timestamptz", Nullable: true, Fixed: true, Value: whenPart.Value}
	keys     = map[string][]Part[row]{"when": {lastPart, whenPart}, "id": {idPart}}
)

func known(k string) bool { _, ok := keys[k]; return ok }

func order(levels []Level) []Ordered[row] {
	return Order(levels, func(k string) []Part[row] { return keys[k] }, Ordered[row]{Part: idPart, Desc: true})
}

func TestParse(t *testing.T) {
	got, err := Parse("-when", 1, known)
	if err != nil || !reflect.DeepEqual(got, []Level{{Key: "when", Desc: true}}) {
		t.Errorf("Parse(-when) = %v, %v", got, err)
	}
	if got, err := Parse("", 1, known); err != nil || got != nil {
		t.Errorf("Parse('') = %v, %v; want no level", got, err)
	}
	for raw, msg := range map[string]string{
		"when,id": "Sort by one key.",
		"title":   "Unknown sort key: title",
		"-":       "Unknown sort key: -",
	} {
		if _, err := Parse(raw, 1, known); err == nil || err.Error() != msg {
			t.Errorf("Parse(%q) error = %v, want %q", raw, err, msg)
		}
	}
	if _, err := Parse("when,id,when", 3, known); err == nil || err.Error() != "Sort by each key once: when" {
		t.Errorf("a repeated key: %v", err)
	}
	if _, err := Parse("when,id", 1, known); err == nil {
		t.Error("two keys pass a one-level list")
	}
}

// A fixed part keeps ascending when its level runs in reverse; the others
// follow the level.
func TestOrderFixedPart(t *testing.T) {
	dirs := func(o []Ordered[row]) []bool {
		out := make([]bool, len(o))
		for i, p := range o {
			out[i] = p.Desc
		}
		return out
	}
	if got := dirs(order([]Level{{Key: "when", Desc: true}})); !reflect.DeepEqual(got, []bool{false, true, true}) {
		t.Errorf("descending: %v", got)
	}
	if got := dirs(order([]Level{{Key: "when"}})); !reflect.DeepEqual(got, []bool{false, false, true}) {
		t.Errorf("ascending: %v", got)
	}
	sql := SQL("SELECT", order([]Level{{Key: "when", Desc: true}}), true)
	for _, want := range []string{"(r.at IS NULL) ASC", "COALESCE(r.at, 'infinity'::timestamptz) DESC", "r.id DESC", "(@c0::timestamptz IS NULL)", " OR "} {
		if !strings.Contains(sql, want) {
			t.Errorf("SQL lacks %q:\n%s", want, sql)
		}
	}
}

// A nullable part round-trips nil; a part that is not nullable refuses it.
func TestCursorNullable(t *testing.T) {
	o, sig := order([]Level{{Key: "when"}}), Signature("x", []Level{{Key: "when"}})
	raw, err := EncodeCursor(sig, o, row{ID: 7})
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeCursor(raw, sig, o)
	if err != nil || !reflect.DeepEqual(got, []any{nil, nil, int64(7)}) {
		t.Errorf("decoded %v, %v", got, err)
	}
	body, _ := json.Marshal(map[string]any{"s": sig, "v": []any{nil, nil, nil}})
	if _, err := DecodeCursor(base64.RawURLEncoding.EncodeToString(body), sig, o); err == nil {
		t.Error("a null id is accepted")
	}
	if _, err := DecodeCursor(raw, Signature("x", []Level{{Key: "when", Desc: true}}), o); err == nil {
		t.Error("a cursor for another order is accepted")
	}
}
