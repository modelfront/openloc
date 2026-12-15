package stepdef

import (
	"reflect"
	"strings"
	"testing"

	"openloc/internal/systemworkflow"
)

func TestScopeNormalize(t *testing.T) {
	cases := []struct {
		name     string
		in       Scope
		stepType string
		want     Scope
		wantMsg  string
	}{
		{
			name:     "lists come back deduplicated, in display order",
			in:       Scope{ApproveTypes: []string{"ice", "exact_tm", "ice"}, LockTypes: []string{"human", "mt"}},
			stepType: TypeHuman,
			want:     Scope{ApproveTypes: []string{"exact_tm", "ice"}, LockTypes: []string{"mt", "human"}},
		},
		{
			name:     "an AI step may leave types out",
			in:       Scope{ExcludeTypes: []string{"human", "ice", "exact_tm"}},
			stepType: TypeAI,
			want:     Scope{ExcludeTypes: []string{"exact_tm", "ice", "human"}},
		},
		{name: "unknown type", in: Scope{LockTypes: []string{"repetition"}}, stepType: TypeHuman, wantMsg: `unknown type "repetition"`},
		{name: "untranslated cannot be approved", in: Scope{ApproveTypes: []string{"untranslated"}}, stepType: TypeHuman, wantMsg: "no text to approve or lock"},
		{name: "untranslated cannot be locked", in: Scope{LockTypes: []string{"untranslated"}}, stepType: TypeHybrid, wantMsg: "no text to approve or lock"},
		{name: "a human step cannot leave types out", in: Scope{ExcludeTypes: []string{"mt"}}, stepType: TypeHuman, wantMsg: "only an AI step"},
		{name: "an AI step must keep a type", in: Scope{ExcludeTypes: ScopeTypes}, stepType: TypeAI, wantMsg: "would send nothing to the AI"},
		{
			name:     "an AI step may score or rewrite confirmed segments",
			in:       Scope{ExcludeTypes: []string{"human"}, Confirmed: ConfirmedRewrite},
			stepType: TypeHybrid,
			want:     Scope{ExcludeTypes: []string{"human"}, Confirmed: ConfirmedRewrite},
		},
		{name: "unknown confirmed value", in: Scope{Confirmed: "approve"}, stepType: TypeAI, wantMsg: `unknown value "approve"`},
		{name: "a human step cannot send confirmed segments", in: Scope{Confirmed: ConfirmedScore}, stepType: TypeHuman, wantMsg: "only an AI step can send confirmed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, msg := tc.in.Normalize(tc.stepType)
			if tc.wantMsg != "" {
				if !strings.Contains(msg, tc.wantMsg) {
					t.Fatalf("msg = %q, want it to contain %q", msg, tc.wantMsg)
				}
				return
			}
			if msg != "" {
				t.Fatalf("unexpected refusal: %s", msg)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

// The first-step scope the built-in and default steps carry must be a scope
// Normalize keeps as it is.
func TestFirstStepScopeIsNormalized(t *testing.T) {
	sc, err := ParseScope([]byte(systemworkflow.FirstStepScope))
	if err != nil {
		t.Fatal(err)
	}
	norm, msg := sc.Normalize(TypeHuman)
	if msg != "" || !reflect.DeepEqual(norm, sc) {
		t.Fatalf("FirstStepScope %s normalizes to %+v (%q)", systemworkflow.FirstStepScope, norm, msg)
	}
	if string(norm.JSON()) != systemworkflow.FirstStepScope {
		t.Fatalf("JSON() = %s, want %s", norm.JSON(), systemworkflow.FirstStepScope)
	}
}
