package cms

import (
	"testing"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// The form asks for the address only when nothing else tells the host where
// to send requests: a sign-in host is no place to send them.
func TestNeedsBaseURL(t *testing.T) {
	signIn := &extsdk.SignIn{Logins: []extsdk.Login{{Label: "Production", URL: "https://login.example.com"}}}
	address := []extsdk.Setting{{Key: extsdk.SettingToken}, {Key: extsdk.SettingBaseURL}}
	for name, c := range map[string]struct {
		m    extsdk.Manifest
		want bool
	}{
		"only the address":              {extsdk.Manifest{Settings: address, AllowedHosts: []string{extension.BaseURLHost}}, true},
		"the address and a login":       {extsdk.Manifest{Settings: address, AllowedHosts: []string{extension.BaseURLHost, "login.example.com"}, SignIn: signIn}, true},
		"the same host without sign_in": {extsdk.Manifest{Settings: address, AllowedHosts: []string{extension.BaseURLHost, "login.example.com"}}, false},
		"a host of its own":             {extsdk.Manifest{Settings: address, AllowedHosts: []string{extension.BaseURLHost, "api.example.com", "login.example.com"}, SignIn: signIn}, false},
		"no address setting":            {extsdk.Manifest{Settings: address[:1], AllowedHosts: []string{"login.example.com"}, SignIn: signIn}, false},
		"a default address": {extsdk.Manifest{
			Settings:     []extsdk.Setting{{Key: extsdk.SettingBaseURL, Default: "https://api.example.com"}},
			AllowedHosts: []string{extension.BaseURLHost},
		}, false},
	} {
		if got := needsBaseURL(c.m); got != c.want {
			t.Errorf("%s: needsBaseURL = %t, want %t", name, got, c.want)
		}
	}
}
