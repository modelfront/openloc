package getstarted

import (
	"strings"
	"testing"

	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
)

// The create tools take names of at most 200 bytes; a person's name may have
// 200 runes, so the prefix of a long multi-byte name is cut.
func TestPrefix(t *testing.T) {
	long := strings.Repeat("Ж", 200)
	wide := strings.Repeat("😀", 200)
	for _, tc := range []struct {
		name string
		u    db.User
		want string
	}{
		{"name", db.User{Name: " Ana Lee ", Email: "ana@test.com"}, "Ana Lee · "},
		{"no name", db.User{Email: "ana@test.com"}, "ana@test.com · "},
		{"long name", db.User{Name: long}, strings.Repeat("Ж", 45) + " · "},
		{"4-byte name", db.User{Name: wide}, strings.Repeat("😀", 45) + " · "},
	} {
		got := prefix(tc.u)
		if got != tc.want {
			t.Errorf("%s: prefix %q, want %q", tc.name, got, tc.want)
		}
		if n := len(got + aisetup.Name); n > 200 {
			t.Errorf("%s: a part's name has %d bytes", tc.name, n)
		}
	}
}
