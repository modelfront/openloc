package cms_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
)

// A connector with manifest auth: the token field holds a client secret,
// the client id comes from the connection's config, and the host trades
// them for the access token the content system accepts. A refused secret is
// a 400 on the token field; a good one saves the connection.
func TestIntegrationCMSConnectionOAuth(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "oauth")

	installOAuthConnector(t, f)

	bad := f.input("Site")
	bad["token"] = "wrong-secret"
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", bad, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if body := rec.Body.String(); !strings.Contains(body, `"field":"token"`) || !strings.Contains(body, "client ID or secret was refused") {
		t.Errorf("a refused secret is not reported on the token field: %s", body)
	}

	good := f.input("Site")
	good["token"] = goodClientSecret
	rec = f.do(t, http.MethodPost, "/api/integrations/connections", good, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if body := rec.Body.String(); strings.Contains(body, goodClientSecret) || strings.Contains(body, goodToken) {
		t.Fatalf("the create response carries a secret: %s", body)
	}
	if f.cms.lastSpace != "site" {
		t.Errorf("check_key reached the content system with space %q, want site", f.cms.lastSpace)
	}
}

// A connector that reaches only the address the admin sets needs that
// address. An empty one, or one where nothing answers, is an error on the
// address field, never on the token: the secret is not what is wrong.
func TestIntegrationCMSConnectionAddressErrors(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "address")
	zip := exttest.ConnectorZipWith(t, func(m map[string]any) {
		m["allowed_hosts"] = []string{"{settings.base_url}"}
		m["auth"] = map[string]string{"type": "oauth_client_credentials", "token_url": "{settings.base_url}/token", "client_id_field": "space"}
	})
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := extension.NewService(f.q, f.store, enc, extension.NewRuntime(nil, nil)).Install(context.Background(), f.tenantID, nil, zip, extension.Details{}); err != nil {
		t.Fatalf("install the connector: %v", err)
	}

	for _, c := range []struct{ address, want string }{
		{"", "Enter the address"},
		{"https://nothing-here.invalid", "Nothing answered at this address"},
		// A server answers there, but has no token address (a 404).
		{f.cms.srv.URL + "/wrong", "This address answered, but not as expected"},
	} {
		in := f.input("Site")
		in["token"] = goodClientSecret
		in["base_url"] = c.address
		rec := f.do(t, http.MethodPost, "/api/integrations/connections", in, f.owner, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if body := rec.Body.String(); !strings.Contains(body, `"field":"base_url"`) || !strings.Contains(body, c.want) {
			t.Errorf("address %q: %s; want %q on the base_url field", c.address, body, c.want)
		}
	}

	// At the right address, a wrong secret is still the secret's error.
	bad := f.input("Site")
	bad["token"] = "wrong-secret"
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", bad, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if body := rec.Body.String(); !strings.Contains(body, `"field":"token"`) || !strings.Contains(body, "client ID or secret was refused") {
		t.Errorf("a refused secret at the right address: %s; want it on the token field", body)
	}

	good := f.input("Site")
	good["token"] = goodClientSecret
	testutil.AssertStatus(t, f.do(t, http.MethodPost, "/api/integrations/connections", good, f.owner, "owner"), http.StatusCreated)
}

// A 401 from the content system on a connector with auth means its access
// token was refused before it expired. The host drops the token, so the
// delivery is tried again later with a new one instead of failing for good.
func TestIntegrationCMSDeliveryRefusedTokenIsRetried(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "oauth-retry")
	installOAuthConnector(t, f)
	for _, id := range []string{"a", "b", "c"} {
		f.cms.set(id, jsonItem("en/"+id+".json", "v1", id))
	}
	in := f.input("Site")
	in["token"] = goodClientSecret
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", in, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	c := testutil.DecodeData[connResp](t, rec)
	if run := f.syncNow(t, c.ID); run.ProjectID == nil {
		t.Fatalf("the sync created no project: %+v", run)
	}
	jobs := frJobs(t, f, c.ID)
	for _, id := range jobs {
		f.setJobStatus(t, id, "completed")
	}

	f.cms.mu.Lock()
	f.cms.pushStatus = http.StatusUnauthorized
	f.cms.mu.Unlock()
	f.sweep(t)

	if got, attempts := f.deliveryStatus(t, jobs["a"]); got != "pending" || attempts != 1 {
		t.Fatalf("after a refused token the delivery is %s (attempts %d), want pending for a retry", got, attempts)
	}
	var stored string
	if err := pool.QueryRow(context.Background(), `SELECT error FROM cms_deliveries WHERE job_id = $1`, jobs["a"]).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(stored, "It is tried again later.") {
		t.Errorf("the retried row's error = %q, want it to say it is tried again", stored)
	}
}

// installOAuthConnector replaces the mock connector with one whose manifest
// has auth: the token field holds a client secret, the client id is the
// space config field, and the fake content system's /token trades them.
func installOAuthConnector(t *testing.T, f *fixture) {
	t.Helper()
	u, err := url.Parse(f.cms.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	zip := exttest.ConnectorZipWith(t, func(m map[string]any) {
		m["allowed_hosts"] = []string{"{settings.base_url}", u.Host}
		m["auth"] = map[string]string{"type": "oauth_client_credentials", "token_url": f.cms.srv.URL + "/token", "client_id_field": "space"}
	})
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := extension.NewService(f.q, f.store, enc, extension.NewRuntime(nil, nil)).Install(context.Background(), f.tenantID, nil, zip, extension.Details{}); err != nil {
		t.Fatalf("install the connector with auth: %v", err)
	}
}

// frJobs maps each synced item of the connection to its fr job, one each.
func frJobs(t *testing.T, f *fixture, connID int64) map[string]int64 {
	t.Helper()
	jobs := map[string]int64{}
	rows, err := f.pool.Query(context.Background(), `
		SELECT cf.external_id, j.id FROM jobs j
		JOIN cms_files cf ON cf.file_id = j.file_id
		WHERE j.target_language = 'fr' AND cf.connection_id = $1`, connID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var ext string
		var id int64
		if err := rows.Scan(&ext, &id); err != nil {
			t.Fatal(err)
		}
		jobs[ext] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 3 {
		t.Fatalf("fr jobs = %v, want one per item", jobs)
	}
	return jobs
}
