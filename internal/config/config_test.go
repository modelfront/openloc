// Pins that bool env vars (RUN_SCHEDULER and any other env using
// parseBoolOr) accept every strconv.ParseBool form, so RUN_SCHEDULER=False
// turns the scheduler off.

package config

import (
	"encoding/base64"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
)

func TestParseBoolOr_AcceptsAllStandardForms(t *testing.T) {
	cases := []struct {
		envValue string
		want     bool
	}{
		// Truthy
		{"1", true},
		{"t", true},
		{"T", true},
		{"true", true},
		{"True", true},
		{"TRUE", true},
		// Falsy
		{"0", false},
		{"f", false},
		{"F", false},
		{"false", false},
		{"False", false},
		{"FALSE", false},
	}
	for _, c := range cases {
		t.Run(c.envValue, func(t *testing.T) {
			t.Setenv("FOO_BOOL", c.envValue)
			// fallback is the OPPOSITE of want, so a no-op parser would
			// return the wrong value — anti-tautology baked in.
			got := parseBoolOr("FOO_BOOL", !c.want)
			if got != c.want {
				t.Errorf("parseBoolOr(%q) = %t, want %t", c.envValue, got, c.want)
			}
		})
	}
}

func TestParseBoolOr_FallsBackOnEmpty(t *testing.T) {
	t.Setenv("FOO_BOOL", "")
	if got := parseBoolOr("FOO_BOOL", true); got != true {
		t.Errorf("empty env should use fallback (true), got %t", got)
	}
	if got := parseBoolOr("FOO_BOOL", false); got != false {
		t.Errorf("empty env should use fallback (false), got %t", got)
	}
}

func TestParseBoolOr_FallsBackOnGarbage(t *testing.T) {
	// Operator typo like "yes" or "on" — strconv.ParseBool rejects these.
	// We log + fall back rather than silently inheriting the default,
	// so the warning line tells ops their value didn't take.
	t.Setenv("FOO_BOOL", "yes")
	if got := parseBoolOr("FOO_BOOL", true); got != true {
		t.Errorf("garbage env should use fallback, got %t", got)
	}
}

// Error reporting needs both HONEYBADGER_ENABLED=true and the key. Staging
// mounts the same key as production, so the switch alone keeps it silent.
// Blanking the key in Load disables backend notices, the browser proxy, AND
// the /api/config error_reporting flag in one move. ENV plays no part.
func TestLoad_HoneybadgerNeedsSwitchAndKey(t *testing.T) {
	for _, c := range []struct{ name, env, enabled, key, want string }{
		{"switch and key", "production", "true", "hb-test-key", "hb-test-key"},
		{"switch and key outside production", "staging", "true", "hb-test-key", "hb-test-key"},
		{"switch without key", "production", "true", "", ""},
		{"key without switch in production", "production", "", "hb-test-key", ""},
		{"key with switch off", "production", "false", "hb-test-key", ""},
		{"key with garbage switch", "production", "yes-please", "hb-test-key", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("ENV", c.env)
			t.Setenv("HONEYBADGER_ENABLED", c.enabled)
			t.Setenv("HONEYBADGER_API_KEY", c.key)
			if got := Load().HoneybadgerAPIKey; got != c.want {
				t.Errorf("HoneybadgerAPIKey = %q, want %q", got, c.want)
			}
		})
	}
}

// DEMO_ORG defaults on everywhere but production, and the variable wins either
// way.
func TestLoad_DemoOrgDefault(t *testing.T) {
	for _, c := range []struct {
		env, flag string
		want      bool
	}{
		{"development", "", true},
		{"staging", "", true},
		{"production", "", false},
		{"production", "true", true},
		{"development", "false", false},
	} {
		t.Run(c.env+"/"+c.flag, func(t *testing.T) {
			t.Setenv("ENV", c.env)
			t.Setenv("DEMO_ORG", c.flag)
			if got := Load().DemoOrg; got != c.want {
				t.Errorf("ENV=%s DEMO_ORG=%q: DemoOrg = %v, want %v", c.env, c.flag, got, c.want)
			}
		})
	}
}

// AI_SECRETS_KEY falls back to the dev key only in development. Anywhere else
// a missing key is a startup error, because the fallback is a public string.
func TestLoad_AISecretsKeyRequiredOutsideDevelopment(t *testing.T) {
	for _, env := range []string{"production", "staging", "prod"} {
		t.Run(env, func(t *testing.T) {
			t.Setenv("ENV", env)
			t.Setenv("AI_SECRETS_KEY", "")
			cfg := Load()
			if cfg.AISecretsKey != "" {
				t.Errorf("AISecretsKey = %q, want empty (no fallback outside development)", cfg.AISecretsKey)
			}
			if err := cfg.Validate(); err == nil {
				t.Error("Validate() = nil, want an error for a missing AI_SECRETS_KEY")
			}
		})
	}
}

func TestLoad_AISecretsKeySetIsAccepted(t *testing.T) {
	for _, key := range []string{"a-real-key", DevAISecretsKey} {
		t.Run(key, func(t *testing.T) {
			t.Setenv("ENV", "production")
			t.Setenv("AI_SECRETS_KEY", key)
			t.Setenv("JWT_SECRET", strongJWTSecret)
			cfg := Load()
			if cfg.AISecretsKey != key {
				t.Errorf("AISecretsKey = %q, want %q", cfg.AISecretsKey, key)
			}
			if err := cfg.Validate(); err != nil {
				t.Errorf("Validate() = %v, want nil", err)
			}
		})
	}
}

func TestLoad_AISecretsKeyDevFallback(t *testing.T) {
	t.Setenv("ENV", "")
	t.Setenv("AI_SECRETS_KEY", "")
	cfg := Load()
	if cfg.AISecretsKey != DevAISecretsKey {
		t.Errorf("AISecretsKey = %q, want the dev fallback %q", cfg.AISecretsKey, DevAISecretsKey)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil in development", err)
	}
}

// The localhost defaults are the dev stack's ports (the Makefile's
// *_PORT values), so a bare ./server reaches `make dev`'s services and no two
// services share a port.
func TestLoad_LocalDefaultsUseTheDevStackPorts(t *testing.T) {
	for _, k := range []string{"DATABASE_URL", "REDIS_ADDR", "S3_ENDPOINT", "BASE_URL", "PARSER_SIDECAR_URL", "SPELLCHECK_LT_URL", "ELASTICSEARCH_URL"} {
		t.Setenv(k, "")
	}
	cfg := Load()
	want := map[string]struct{ got, port string }{
		"BASE_URL":           {cfg.BaseURL, "9000"},
		"DATABASE_URL":       {cfg.DatabaseURL, "9002"},
		"REDIS_ADDR":         {"redis://" + cfg.RedisAddr, "9003"},
		"S3_ENDPOINT":        {cfg.S3Endpoint, "9004"},
		"PARSER_SIDECAR_URL": {cfg.ParserSidecarURL, "9007"},
		"SPELLCHECK_LT_URL":  {cfg.SpellcheckLTURL, "9008"},
		"ELASTICSEARCH_URL":  {cfg.ElasticsearchURL, "9010"},
	}
	seen := map[string]string{}
	for name, w := range want {
		u, err := url.Parse(w.got)
		if err != nil || !strings.HasPrefix(u.Host, "localhost:") {
			t.Fatalf("%s default %q is not a localhost URL", name, w.got)
		}
		if u.Port() != w.port {
			t.Errorf("%s default %q: port %s, want the dev stack's %s", name, w.got, u.Port(), w.port)
		}
		if other, dup := seen[u.Port()]; dup {
			t.Errorf("%s and %s both default to port %s", name, other, u.Port())
		}
		seen[u.Port()] = name
	}
}

// The TM search index name defaults to the one alias every stack shares; a
// test or a second deployment on the same cluster sets its own.
func TestLoad_ElasticsearchSettings(t *testing.T) {
	t.Setenv("ELASTICSEARCH_INDEX", "")
	t.Setenv("ELASTICSEARCH_PASSWORD", "")
	cfg := Load()
	if cfg.ElasticsearchIndex != "openloc-tm" || cfg.ElasticsearchPassword != "" {
		t.Errorf("defaults: index %q password %q, want openloc-tm and none", cfg.ElasticsearchIndex, cfg.ElasticsearchPassword)
	}
	t.Setenv("ELASTICSEARCH_INDEX", "acme-tm")
	t.Setenv("ELASTICSEARCH_PASSWORD", "s3cret")
	cfg = Load()
	if cfg.ElasticsearchIndex != "acme-tm" || cfg.ElasticsearchPassword != "s3cret" {
		t.Errorf("set: index %q password %q", cfg.ElasticsearchIndex, cfg.ElasticsearchPassword)
	}
}

func TestLoad_SMTPSettings(t *testing.T) {
	t.Setenv("SMTP_HOST", "smtp.example.com")
	t.Setenv("SMTP_PORT", "2525")
	t.Setenv("SMTP_USERNAME", "mailer")
	t.Setenv("SMTP_PASSWORD", "s3cret")
	t.Setenv("SMTP_TLS", "tls")
	c := Load()
	if c.SMTPHost != "smtp.example.com" || c.SMTPPort != 2525 || c.SMTPUsername != "mailer" || c.SMTPPassword != "s3cret" || c.SMTPTLS != "tls" {
		t.Errorf("SMTP settings = %q %d %q %q %q", c.SMTPHost, c.SMTPPort, c.SMTPUsername, c.SMTPPassword, c.SMTPTLS)
	}

	t.Setenv("SMTP_PORT", "")
	if got := Load().SMTPPort; got != 587 {
		t.Errorf("SMTPPort default = %d, want 587", got)
	}
}

// TRUSTED_PROXY_HOPS defaults to 0 (trust no forwarding header); a typo falls
// back to 0 too, and a negative count stops the server.
func TestLoad_TrustedProxyHops(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want int
	}{{"", 0}, {"1", 1}, {"2", 2}, {"one", 0}} {
		t.Run(c.raw, func(t *testing.T) {
			t.Setenv("TRUSTED_PROXY_HOPS", c.raw)
			if got := Load().TrustedProxyHops; got != c.want {
				t.Errorf("TRUSTED_PROXY_HOPS=%q: got %d, want %d", c.raw, got, c.want)
			}
		})
	}
	t.Setenv("ENV", "development")
	t.Setenv("TRUSTED_PROXY_HOPS", "-1")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXY_HOPS") {
		t.Errorf("Validate with -1 = %v, want a TRUSTED_PROXY_HOPS error", err)
	}
}

// EXTENSION_UPDATES is "on" unless set to "off"; any other value is refused
// rather than read as one of the two.
func TestLoad_ExtensionUpdates(t *testing.T) {
	t.Setenv("ENV", "development")
	for _, c := range []struct{ raw, want string }{{"", "on"}, {"on", "on"}, {"off", "off"}} {
		t.Setenv("EXTENSION_UPDATES", c.raw)
		cfg := Load()
		if cfg.ExtensionUpdates != c.want || cfg.Validate() != nil {
			t.Errorf("EXTENSION_UPDATES=%q: got %q (%v), want %q", c.raw, cfg.ExtensionUpdates, cfg.Validate(), c.want)
		}
	}
	t.Setenv("EXTENSION_UPDATES", "false")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "EXTENSION_UPDATES") {
		t.Errorf("Validate with false = %v, want an EXTENSION_UPDATES error", err)
	}
}

// DELETE_MACHINE_ONLY_PROJECTS is off unless set to true.
func TestLoad_DeleteMachineOnlyProjects(t *testing.T) {
	for _, c := range []struct {
		raw  string
		want bool
	}{{"", false}, {"true", true}, {"false", false}, {"yes", false}} {
		t.Setenv("DELETE_MACHINE_ONLY_PROJECTS", c.raw)
		if got := Load().DeleteMachineOnlyProjects; got != c.want {
			t.Errorf("DELETE_MACHINE_ONLY_PROJECTS=%q: got %t, want %t", c.raw, got, c.want)
		}
	}
}

// EXTENSION_DEV_MODE is off unless set to "on"; only "on" and "off" are
// accepted.
func TestLoad_ExtensionDevMode(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("EXTENSION_DEV_MODE", "")
	cfg := Load()
	if cfg.ExtensionDevMode != "off" || cfg.Validate() != nil {
		t.Fatalf("default = %q (%v); want off", cfg.ExtensionDevMode, cfg.Validate())
	}
	t.Setenv("EXTENSION_DEV_MODE", "on")
	cfg = Load()
	if cfg.ExtensionDevMode != "on" || cfg.Validate() != nil {
		t.Fatalf("set = %q (%v); want on", cfg.ExtensionDevMode, cfg.Validate())
	}
	t.Setenv("EXTENSION_DEV_MODE", "true")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "EXTENSION_DEV_MODE") {
		t.Errorf("Validate with true = %v, want an EXTENSION_DEV_MODE error", err)
	}
}

// Outside development the JWT secret must be a real one: not the built-in
// default, not the env.example placeholder, and at least 32 bytes.
func TestValidate_RejectsWeakJWTSecretOutsideDevelopment(t *testing.T) {
	for _, secret := range []string{"", "dev-secret-change-me", "CHANGE_ME", "change_me", "CHANGE_ME_0123456789abcdef0123456789abcdef", "short-secret"} {
		t.Run(secret, func(t *testing.T) {
			t.Setenv("ENV", "production")
			t.Setenv("AI_SECRETS_KEY", "a-real-key")
			t.Setenv("JWT_SECRET", secret)
			if err := Load().Validate(); err == nil {
				t.Errorf("Validate() = nil, want an error for JWT_SECRET %q", secret)
			}
		})
	}
}

func TestValidate_AcceptsStrongJWTSecretOutsideDevelopment(t *testing.T) {
	t.Setenv("ENV", "staging")
	t.Setenv("AI_SECRETS_KEY", "a-real-key")
	t.Setenv("JWT_SECRET", strongJWTSecret)
	if err := Load().Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil", err)
	}
}

func TestValidate_DevelopmentAllowsDefaultJWTSecret(t *testing.T) {
	t.Setenv("ENV", "")
	t.Setenv("AI_SECRETS_KEY", "")
	t.Setenv("JWT_SECRET", "")
	cfg := Load()
	if cfg.JWTSecret != DevJWTSecret {
		t.Fatalf("JWTSecret = %q, want the dev default", cfg.JWTSecret)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil in development", err)
	}
}

const strongJWTSecret = "0123456789abcdef0123456789abcdef" // gitleaks:allow

// TRACKER_URL: unset is the default tracker, empty is none, and a remote
// origin must be https so the instance key never travels in clear.
func TestLoad_TrackerURL(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("TRACKER_URL", "") // restored after the test
	if err := os.Unsetenv("TRACKER_URL"); err != nil {
		t.Fatal(err)
	}
	if got := Load().TrackerURL; got != DefaultTrackerURL {
		t.Errorf("TrackerURL default = %q, want %q", got, DefaultTrackerURL)
	}
	for _, c := range []struct {
		value, want string
		ok          bool
	}{
		{"", "", true},
		{"https://tracker.example.com/", "https://tracker.example.com", true},
		{"http://localhost:9054", "http://localhost:9054", true},
		{"http://tracker.example.com", "http://tracker.example.com", false},
		{"http://localhost.example.com", "http://localhost.example.com", false},
	} {
		t.Setenv("TRACKER_URL", c.value)
		cfg := Load()
		if cfg.TrackerURL != c.want {
			t.Errorf("TRACKER_URL=%q: TrackerURL = %q, want %q", c.value, cfg.TrackerURL, c.want)
		}
		if err := cfg.Validate(); c.ok != (err == nil) {
			t.Errorf("TRACKER_URL=%q: Validate() = %v, want ok=%v", c.value, err, c.ok)
		}
	}
}

// The metrics listener defaults to its own port on every interface, so
// Prometheus reaches it on the pod's address; METRICS_ADDR moves it.
func TestLoad_MetricsAddr(t *testing.T) {
	t.Setenv("METRICS_ADDR", "")
	if got := Load().MetricsAddr; got != ":9091" {
		t.Errorf("MetricsAddr default = %q, want :9091", got)
	}
	t.Setenv("METRICS_ADDR", "127.0.0.1:9049")
	if got := Load().MetricsAddr; got != "127.0.0.1:9049" {
		t.Errorf("MetricsAddr = %q, want METRICS_ADDR's value", got)
	}
}

// A malformed EXTENSION_TRUSTED_KEYS stops the server rather than trusting
// nothing without a word.
func TestValidate_ExtensionTrustedKeys(t *testing.T) {
	t.Setenv("ENV", "")
	t.Setenv("EXTENSION_TRUSTED_KEYS", "mp1:not-a-key")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "EXTENSION_TRUSTED_KEYS") {
		t.Errorf("Validate() = %v, want an EXTENSION_TRUSTED_KEYS error", err)
	}
	t.Setenv("EXTENSION_TRUSTED_KEYS", "mp1:"+base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err := Load().Validate(); err != nil {
		t.Errorf("Validate() = %v, want nil for a valid key", err)
	}
}

func TestValidate_AppStore(t *testing.T) {
	t.Setenv("ENV", "")
	if err := Load().Validate(); err != nil {
		t.Fatalf("defaults: %v", err)
	}
	t.Setenv("APP_STORE_INSTANCE_ID", "iid")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "APP_STORE_INSTANCE_SECRET") {
		t.Errorf("an id without a secret: %v, want an error", err)
	}
	t.Setenv("APP_STORE_INSTANCE_SECRET", "secret")
	// The daily report names an admin email, which a server whose access comes
	// from its deployment takes from the platform admins.
	t.Setenv("PLATFORM_ADMIN_EMAILS", "")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "PLATFORM_ADMIN_EMAILS") {
		t.Errorf("instance credentials without platform admins: %v, want an error", err)
	}
	t.Setenv("PLATFORM_ADMIN_EMAILS", "ops@example.com")
	if err := Load().Validate(); err != nil {
		t.Errorf("both: %v", err)
	}
	t.Setenv("APP_STORE_URL", "http://store.example.com")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "APP_STORE_URL") {
		t.Errorf("plain http: %v, want an error", err)
	}
	t.Setenv("APP_STORE_URL", "http://localhost:8090/")
	if c := Load(); c.Validate() != nil || c.AppStoreURL != "http://localhost:8090" {
		t.Errorf("local store: %q %v", c.AppStoreURL, c.Validate())
	}
}

// WORKER_LONG_TENANT_LIMIT is off unless set; a negative limit stops the server.
func TestLoad_WorkerLongTenantLimit(t *testing.T) {
	t.Setenv("ENV", "development")
	for raw, want := range map[string]int{"": 0, "0": 0, "2": 2} {
		t.Setenv("WORKER_LONG_TENANT_LIMIT", raw)
		cfg := Load()
		if cfg.WorkerLongTenantLimit != want {
			t.Errorf("WORKER_LONG_TENANT_LIMIT=%q: got %d, want %d", raw, cfg.WorkerLongTenantLimit, want)
		}
		if err := cfg.Validate(); err != nil {
			t.Errorf("Validate with %q = %v", raw, err)
		}
	}
	t.Setenv("WORKER_LONG_TENANT_LIMIT", "-1")
	if err := Load().Validate(); err == nil || !strings.Contains(err.Error(), "WORKER_LONG_TENANT_LIMIT") {
		t.Errorf("Validate with -1 = %v, want a WORKER_LONG_TENANT_LIMIT error", err)
	}
}

func TestLoad_DatabaseMaxConns(t *testing.T) {
	t.Setenv("DATABASE_MAX_CONNS", "")
	if got := Load().DatabaseMaxConns; got != 20 {
		t.Errorf("default DatabaseMaxConns = %d, want 20", got)
	}
	t.Setenv("DATABASE_MAX_CONNS", "25")
	if got := Load().DatabaseMaxConns; got != 25 {
		t.Errorf("DatabaseMaxConns = %d, want 25", got)
	}
}

func TestValidate_DatabaseMaxConnsMustBePositive(t *testing.T) {
	t.Setenv("ENV", "development")
	t.Setenv("DATABASE_MAX_CONNS", "0")
	err := Load().Validate()
	if err == nil || !strings.Contains(err.Error(), "DATABASE_MAX_CONNS") {
		t.Fatalf("Validate() = %v, want a DATABASE_MAX_CONNS error", err)
	}
}

// HOST_NAME and RELEASE_VERSION are trimmed; blank means unset, which the
// About page shows as self-hosted and as the commit hash alone.
func TestLoad_HostNameAndReleaseVersion(t *testing.T) {
	for _, c := range []struct{ env, want string }{
		{"", ""},
		{"   ", ""},
		{" Acme ", "Acme"},
	} {
		t.Run(c.env, func(t *testing.T) {
			t.Setenv("HOST_NAME", c.env)
			t.Setenv("RELEASE_VERSION", c.env)
			cfg := Load()
			if cfg.HostName != c.want || cfg.ReleaseVersion != c.want {
				t.Errorf("env %q: HostName = %q, ReleaseVersion = %q, want %q", c.env, cfg.HostName, cfg.ReleaseVersion, c.want)
			}
		})
	}
}

// HOST_URL becomes a link on the About page, so only an http(s) URL starts.
func TestValidate_HostURL(t *testing.T) {
	for _, c := range []struct {
		url string
		ok  bool
	}{
		{"", true},
		{"https://example.com", true},
		{"http://example.com/about", true},
		{"javascript:alert(1)", false},
		{"example.com", false},
		{"https://", false},
	} {
		t.Run(c.url, func(t *testing.T) {
			t.Setenv("ENV", "")
			t.Setenv("AI_SECRETS_KEY", "")
			t.Setenv("HOST_URL", c.url)
			err := Load().Validate()
			if (err == nil) != c.ok {
				t.Errorf("HOST_URL=%q: Validate() = %v, want ok=%v", c.url, err, c.ok)
			}
		})
	}
}

// HOSTING_REGION names the instance on the sign-in page, so a typo stops the
// start instead of showing a wrong or missing label.
func TestHostingRegion(t *testing.T) {
	for _, c := range []struct {
		env, want string
		ok        bool
	}{
		{"", "", true},
		{"  ", "", true},
		{"us", "us", true},
		{" EU ", "eu", true},
		{"apac-2", "apac-2", true},
		{"e", "e", false},
		{"e u", "e u", false},
		{"eu/us", "eu/us", false},
		{"thirteen-long", "thirteen-long", false},
	} {
		t.Run(c.env, func(t *testing.T) {
			t.Setenv("ENV", "")
			t.Setenv("AI_SECRETS_KEY", "")
			t.Setenv("HOSTING_REGION", c.env)
			cfg := Load()
			if cfg.HostingRegion != c.want {
				t.Errorf("HOSTING_REGION=%q: HostingRegion = %q, want %q", c.env, cfg.HostingRegion, c.want)
			}
			if err := cfg.Validate(); (err == nil) != c.ok {
				t.Errorf("HOSTING_REGION=%q: Validate() = %v, want ok=%v", c.env, err, c.ok)
			}
		})
	}
}

// An old name of the API docs' host answers 301 to it, so naming the host
// itself would send it to itself forever.
func TestValidate_DeveloperHostAliases(t *testing.T) {
	for _, c := range []struct {
		host, aliases string
		ok            bool
		want          []string
	}{
		{"developers.example.com", "", true, nil},
		{"developers.example.com", " Developer.example.com , old.example.com,", true, []string{"developer.example.com", "old.example.com"}},
		{"developers.example.com", "developer.example.com,DEVELOPERS.example.com", false, nil},
	} {
		t.Run(c.aliases, func(t *testing.T) {
			t.Setenv("ENV", "")
			t.Setenv("AI_SECRETS_KEY", "")
			t.Setenv("DEVELOPER_HOST", c.host)
			t.Setenv("DEVELOPER_HOST_ALIASES", c.aliases)
			cfg := Load()
			err := cfg.Validate()
			if (err == nil) != c.ok {
				t.Fatalf("DEVELOPER_HOST_ALIASES=%q: Validate() = %v, want ok=%v", c.aliases, err, c.ok)
			}
			if c.ok && !slices.Equal(cfg.DeveloperHostAliases, c.want) {
				t.Errorf("DeveloperHostAliases = %q, want %q", cfg.DeveloperHostAliases, c.want)
			}
		})
	}
}

func TestValidate_PortalHost(t *testing.T) {
	for _, c := range []struct {
		host string
		ok   bool
		want string
	}{
		{"", true, ""},
		{" Portal.example.com ", true, "portal.example.com"},
		{"https://portal.example.com", false, ""},
		{"portal.example.com:8443", false, ""},
		{"portal.example.com/portal", false, ""},
		{"app.example.com", false, ""},
		{"docs.example.com", false, ""},
		{"developers.example.com", false, ""},
	} {
		t.Run(c.host, func(t *testing.T) {
			t.Setenv("ENV", "")
			t.Setenv("AI_SECRETS_KEY", "")
			t.Setenv("BASE_URL", "https://APP.example.com")
			t.Setenv("DOCS_HOST", "docs.example.com")
			t.Setenv("DEVELOPER_HOST", "developers.example.com")
			t.Setenv("PORTAL_HOST", c.host)
			cfg := Load()
			if err := cfg.Validate(); (err == nil) != c.ok {
				t.Fatalf("PORTAL_HOST=%q: Validate() = %v, want ok=%v", c.host, err, c.ok)
			}
			if c.ok && cfg.PortalHost != c.want {
				t.Errorf("PortalHost = %q, want %q", cfg.PortalHost, c.want)
			}
		})
	}
}
