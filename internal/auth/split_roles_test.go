package auth_test

import (
	"slices"
	"testing"

	"openloc/internal/auth"
)

func TestSplitRoles(t *testing.T) {
	for _, tc := range []struct {
		in     []string
		main   string
		extras []string
		ok     bool
	}{
		{[]string{"linguist"}, "linguist", []string{}, true},
		{[]string{"requester"}, "customer", []string{}, true},
		{[]string{"linguist", "admin"}, "admin", []string{"linguist"}, true},
		{[]string{"owner", "linguist", "owner"}, "owner", []string{"linguist"}, true},
		{[]string{"linguist", "customer"}, "", nil, false},
		{[]string{"admin", "owner"}, "", nil, false},
		{[]string{"project_manager", "admin"}, "", nil, false},
		{[]string{"project_manager", "customer"}, "", nil, false},
		{[]string{""}, "", nil, false},
		{[]string{}, "", nil, false},
		{[]string{"boss"}, "", nil, false},
	} {
		main, extras, err := auth.SplitRoles(tc.in)
		if (err == nil) != tc.ok {
			t.Errorf("SplitRoles(%v) err = %v, want ok=%v", tc.in, err, tc.ok)
			continue
		}
		if tc.ok && (main != tc.main || !slices.Equal(extras, tc.extras)) {
			t.Errorf("SplitRoles(%v) = %s %v, want %s %v", tc.in, main, extras, tc.main, tc.extras)
		}
	}
}
