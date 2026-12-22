package appstore_test

import (
	"testing"

	"openloc/internal/appstore"
)

func TestDeveloperURL(t *testing.T) {
	for _, tc := range []struct{ store, want string }{
		{"", ""},
		{"https://store.example.com", "https://store.example.com/developer"},
		{"https://store.example.com/", "https://store.example.com/developer"},
	} {
		if got := appstore.DeveloperURL(tc.store); got != tc.want {
			t.Errorf("DeveloperURL(%q) = %q, want %q", tc.store, got, tc.want)
		}
	}
	var nilService *appstore.Service
	if got := nilService.DeveloperURL(); got != "" {
		t.Errorf("nil Service DeveloperURL = %q, want empty", got)
	}
}
