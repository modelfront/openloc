package config

import (
	"maps"
	"testing"
)

func TestParseSignInClients(t *testing.T) {
	for raw, want := range map[string]map[string]string{
		"":                       {},
		"acme=abc.def":           {"acme": "abc.def"},
		" acme = a==, other=b, ": {"acme": "a==", "other": "b"},
	} {
		got, err := ParseSignInClients(raw)
		if err != nil || !maps.Equal(got, want) {
			t.Errorf("%q = %v, %v; want %v", raw, got, err, want)
		}
	}
	for _, raw := range []string{"acme", "=abc", "acme=", "acme=a,acme=b"} {
		if _, err := ParseSignInClients(raw); err == nil {
			t.Errorf("%q is accepted", raw)
		}
	}
}
