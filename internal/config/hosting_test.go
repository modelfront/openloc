package config

import (
	"slices"
	"testing"
)

func TestHostingInstances(t *testing.T) {
	us := HostingInstance{Region: "us", URL: "https://app.example.com"}
	apac := HostingInstance{Region: "apac", URL: "http://apac.example.com/login?a=b"}
	for _, c := range []struct {
		name, region, env string
		want              []HostingInstance
		ok                bool
	}{
		{"empty", "eu", "", nil, true},
		{"blank", "", "  ", nil, true},
		{"one", "eu", "us=https://app.example.com", []HostingInstance{us}, true},
		{"two, in order, trimmed and lower-cased", "eu", " APAC = http://apac.example.com/login?a=b , us=https://app.example.com ", []HostingInstance{apac, us}, true},
		{"a bad code", "eu", "u/s=https://app.example.com", nil, false},
		{"no url", "eu", "us", nil, false},
		{"not http", "eu", "us=javascript:alert(1)", nil, false},
		{"no scheme", "eu", "us=app.example.com", nil, false},
		{"an empty entry", "eu", "us=https://app.example.com,", nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ENV", "")
			t.Setenv("AI_SECRETS_KEY", "")
			t.Setenv("HOSTING_REGION", c.region)
			t.Setenv("HOSTING_OTHER_INSTANCES", c.env)
			cfg := Load()
			if err := cfg.Validate(); (err == nil) != c.ok {
				t.Fatalf("Validate() = %v, want ok=%v", err, c.ok)
			}
			if got, _ := cfg.HostingInstances(); !slices.Equal(got, c.want) {
				t.Errorf("HostingInstances() = %v, want %v", got, c.want)
			}
		})
	}
}
