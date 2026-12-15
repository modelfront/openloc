package extension_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

func edKey(seed byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{seed}, ed25519.SeedSize))
}

// signedMock is the mock extension zip at version, signed by dev and, when
// tier is set, counter-signed by mp under key id "mp1" (an old level too).
// mutate runs on the files after signing.
func signedMock(t *testing.T, version string, dev, mp ed25519.PrivateKey, tier string, mutate func(map[string][]byte)) []byte {
	t.Helper()
	var manifest map[string]any
	if err := json.Unmarshal(exttest.Manifest(t), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["version"] = version
	mj, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"manifest.json": mj, "extension.wasm": exttest.Wasm(t)}
	digest, err := extsign.Digest(files)
	if err != nil {
		t.Fatal(err)
	}
	sig := extsign.Sign(digest, dev)
	if tier != "" {
		exttest.Countersign(t, &sig, digest, extsign.Statement{ExtID: apptest.MockExtensionID, Version: version, Tier: tier}, "mp1", mp)
	}
	if mutate != nil {
		mutate(files)
	}
	zip, err := extsign.WriteZip(files, sig)
	if err != nil {
		t.Fatal(err)
	}
	return zip
}

type trustResp struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	Tier      string `json:"tier"`
	Developer string `json:"developer"`
}

func upload(t *testing.T, router http.Handler, zip []byte, userID, tenantID int64) (int, trustResp, string) {
	t.Helper()
	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "ext.zip", string(zip), userID, tenantID, "owner")
	var out struct {
		Data  trustResp `json:"data"`
		Error struct {
			Message string `json:"message"`
			Field   string `json:"field"`
		} `json:"error"`
	}
	testutil.DecodeJSON(t, rec, &out)
	if rec.Code == http.StatusBadRequest && out.Error.Field != "file" {
		t.Fatalf("400 on field %q, want file: %s", out.Error.Field, out.Error.Message)
	}
	return rec.Code, out.Data, out.Error.Message
}

func liveVersion(t *testing.T, router http.Handler, userID, tenantID int64) string {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions", nil, userID, tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []trustResp `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	for _, e := range out.Data {
		if e.ID == apptest.MockExtensionID {
			return e.Version
		}
	}
	return ""
}

// A trusted counter-signature gives the trust level; an untrusted one, a
// developer signature alone or no signature give sideloaded; a tampered zip
// is refused.
func TestIntegrationExtensionTrustLevels(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dev, mp, stranger := edKey(1), edKey(2), edKey(3)
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(),
		map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})
	tenant := testutil.SeedTenant(t, q, "ExtTrustCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@exttrust.test", "pass", "owner")

	code, got, msg := upload(t, router, signedMock(t, "1.0.0", dev, mp, extsign.TierVerified, nil), owner.ID, tenant.ID)
	if code != http.StatusCreated || got.Tier != extsign.TierVerified || got.Developer == "" {
		t.Fatalf("trusted counter-signature: %d %+v %s", code, got, msg)
	}
	devFingerprint := got.Developer

	code, got, msg = upload(t, router, signedMock(t, "1.0.1", dev, stranger, extsign.TierVerified, nil), owner.ID, tenant.ID)
	if code != http.StatusBadRequest || !strings.Contains(msg, "marketplace signature") {
		t.Fatalf("wrong key under a trusted id: %d %+v %s", code, got, msg)
	}

	code, got, msg = upload(t, router, signedMock(t, "1.0.2", dev, nil, "", nil), owner.ID, tenant.ID)
	if code != http.StatusCreated || got.Tier != extsign.TierSideloaded || got.Developer != devFingerprint {
		t.Fatalf("developer only: %d %+v %s", code, got, msg)
	}

	tampered := signedMock(t, "1.0.3", dev, nil, "", func(f map[string][]byte) {
		f["extension.wasm"] = append(append([]byte{}, f["extension.wasm"]...), 0x00, 0x02, 0x01, 'x')
	})
	code, _, msg = upload(t, router, tampered, owner.ID, tenant.ID)
	if code != http.StatusBadRequest || !strings.Contains(msg, "developer signature does not match") {
		t.Fatalf("tampered: %d %s", code, msg)
	}
	if v := liveVersion(t, router, owner.ID, tenant.ID); v != "1.0.2" {
		t.Fatalf("live version = %q after refused uploads, want 1.0.2", v)
	}

	// The vendor list carries the level too: it is where the extension shows.
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"tier":"sideloaded"`) {
		t.Errorf("vendor list has no tier: %s", rec.Body.String())
	}
}

// An installed extension signed by a developer is replaced only by a zip
// signed with the same key; an unsigned install takes any.
func TestIntegrationExtensionUpdateKeepsDeveloperKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dev, other := edKey(1), edKey(4)
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "ExtKeyCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@extkey.test", "pass", "owner")

	// Unsigned first, then signed: allowed, and the key is now pinned.
	if code, _, msg := upload(t, router, exttest.Zip(t, nil), owner.ID, tenant.ID); code != http.StatusCreated {
		t.Fatalf("unsigned install: %d %s", code, msg)
	}
	if code, _, msg := upload(t, router, signedMock(t, "1.1.0", dev, nil, "", nil), owner.ID, tenant.ID); code != http.StatusCreated {
		t.Fatalf("signed over unsigned: %d %s", code, msg)
	}
	for name, zip := range map[string][]byte{
		"other key": signedMock(t, "1.2.0", other, nil, "", nil),
		"unsigned":  exttest.Zip(t, nil),
	} {
		code, _, msg := upload(t, router, zip, owner.ID, tenant.ID)
		if code != http.StatusBadRequest || !strings.Contains(msg, "developer key of the version you have") {
			t.Fatalf("%s: %d %s", name, code, msg)
		}
	}
	if v := liveVersion(t, router, owner.ID, tenant.ID); v != "1.1.0" {
		t.Fatalf("live version = %q, want 1.1.0 kept", v)
	}
	if code, _, msg := upload(t, router, signedMock(t, "1.3.0", dev, nil, "", nil), owner.ID, tenant.ID); code != http.StatusCreated {
		t.Fatalf("same key update: %d %s", code, msg)
	}

	// Removing it frees the id for another developer.
	rec := testutil.DoRequestWithRole(t, router, "DELETE", "/api/ai/extensions/"+apptest.MockExtensionID, nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if code, _, msg := upload(t, router, signedMock(t, "2.0.0", other, nil, "", nil), owner.ID, tenant.ID); code != http.StatusCreated {
		t.Fatalf("other key after remove: %d %s", code, msg)
	}
}

type policyResp struct {
	AllowedTiers []string `json:"allowed_tiers"`
	Tiers        []string `json:"tiers"`
}

func getPolicy(t *testing.T, router http.Handler, userID, tenantID int64, role string) policyResp {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/policy", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data policyResp `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

// The org policy decides which trust levels may be installed: both are on by
// default, owner/admin change it, managers read it, old levels are refused,
// and one tenant's policy never touches another's. A zip with an old
// community statement is custom.
func TestIntegrationExtensionPolicy(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dev, mp := edKey(1), edKey(2)
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(),
		map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})
	tenant := testutil.SeedTenant(t, q, "ExtPolicyCo")
	other := testutil.SeedTenant(t, q, "ExtPolicyOther")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@extpolicy.test", "pass", "owner")
	manager := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@extpolicy.test", "pass", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@extpolicy.test", "pass", "linguist")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@extpolicyother.test", "pass", "owner")

	want := []string{extsign.TierVerified, extsign.TierSideloaded}
	if got := getPolicy(t, router, manager.ID, tenant.ID, "project_manager"); !slices.Equal(got.AllowedTiers, want) {
		t.Fatalf("default policy = %v, want %v", got.AllowedTiers, want)
	}
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions/policy", nil, linguist.ID, tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	community := signedMock(t, "1.0.0", dev, mp, "community", nil)

	put := func(userID int64, role string, body string) *http.Response {
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/ai/extensions/policy", json.RawMessage(body), userID, tenant.ID, role)
		return rec.Result()
	}
	if r := put(manager.ID, "project_manager", `{"allowed_tiers":["verified"]}`); r.StatusCode != http.StatusForbidden {
		t.Fatalf("manager PUT = %d, want 403", r.StatusCode)
	}
	for _, old := range []string{"official", "community"} {
		rec := testutil.DoRequestWithRole(t, router, "PUT", "/api/ai/extensions/policy", json.RawMessage(`{"allowed_tiers":["`+old+`"]}`), owner.ID, tenant.ID, "owner")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "verified and sideloaded") {
			t.Fatalf("old level %s PUT = %d %s, want 400 naming the levels", old, rec.Code, rec.Body)
		}
	}
	if r := put(owner.ID, "owner", `{}`); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing allowed_tiers PUT = %d, want 400", r.StatusCode)
	}
	if r := put(owner.ID, "owner", `{"allowed_tiers":["sideloaded","verified","sideloaded"]}`); r.StatusCode != http.StatusOK {
		t.Fatalf("owner PUT = %d, want 200", r.StatusCode)
	}
	if got := getPolicy(t, router, owner.ID, tenant.ID, "owner"); !slices.Equal(got.AllowedTiers, want) {
		t.Fatalf("saved policy = %v, want canonical %v", got.AllowedTiers, want)
	}
	if r := put(owner.ID, "owner", `{"allowed_tiers":["verified"]}`); r.StatusCode != http.StatusOK {
		t.Fatalf("verified-only PUT = %d, want 200", r.StatusCode)
	}

	// Sideloaded is now off: an unsigned zip and an old community statement
	// are refused here, but the other tenant still has the default.
	for name, zip := range map[string][]byte{"unsigned": exttest.Zip(t, nil), "community": community} {
		if code, _, msg := upload(t, router, zip, owner.ID, tenant.ID); code != http.StatusBadRequest || !strings.Contains(msg, "does not allow custom integrations") {
			t.Fatalf("%s after custom was turned off: %d %s", name, code, msg)
		}
	}
	if got := getPolicy(t, router, otherOwner.ID, other.ID, "owner"); !slices.Equal(got.AllowedTiers, want) {
		t.Fatalf("other tenant's policy = %v, want the default", got.AllowedTiers)
	}
	if code, got, msg := upload(t, router, community, otherOwner.ID, other.ID); code != http.StatusCreated || got.Tier != extsign.TierSideloaded {
		t.Fatalf("other tenant installs the community zip as custom: %d %+v %s", code, got, msg)
	}

	// The installed extension keeps working after the policy drops its
	// level: the policy decides installs, not runs.
	if code, _, msg := upload(t, router, signedMock(t, "1.1.0", dev, mp, extsign.TierVerified, nil), owner.ID, tenant.ID); code != http.StatusCreated {
		t.Fatalf("verified under the verified-only policy: %d %s", code, msg)
	}
	if r := put(owner.ID, "owner", `{"allowed_tiers":[]}`); r.StatusCode != http.StatusOK {
		t.Fatalf("empty policy PUT = %d", r.StatusCode)
	}
	if len(listExtensions(t, router, owner.ID, tenant.ID, "owner")) != 1 {
		t.Fatal("the installed extension disappeared when the policy changed")
	}
}

// A content connector installs through the same upload, so the signature,
// the trust level and the org policy apply to it, and the Integrations list
// carries its level.
func TestIntegrationExtensionConnectorTrust(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dev, mp := edKey(1), edKey(2)
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(),
		map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})
	tenant := testutil.SeedTenant(t, q, "ExtConnTrustCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@extconntrust.test", "pass", "owner")
	manager := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@extconntrust.test", "pass", "project_manager")

	files, err := extsign.ReadFiles(exttest.ConnectorZip(t), extsign.Limits{PerFile: 64 << 20, Total: 96 << 20})
	if err != nil {
		t.Fatal(err)
	}
	sign := func(tier string) []byte {
		digest, err := extsign.Digest(files)
		if err != nil {
			t.Fatal(err)
		}
		sig := extsign.Sign(digest, dev)
		exttest.Countersign(t, &sig, digest, extsign.Statement{ExtID: "mockcms", Version: "1.0.0", Tier: tier}, "mp1", mp)
		zip, err := extsign.WriteZip(files, sig)
		if err != nil {
			t.Fatal(err)
		}
		return zip
	}

	if _, err := q.UpsertExtensionPolicy(context.Background(), db.UpsertExtensionPolicyParams{
		TenantID: tenant.ID, AllowedTiers: []string{extsign.TierVerified},
	}); err != nil {
		t.Fatal(err)
	}
	code, _, msg := upload(t, router, sign("community"), owner.ID, tenant.ID)
	if code != http.StatusBadRequest || !strings.Contains(msg, "does not allow custom") {
		t.Fatalf("community connector under a verified-only policy: %d %s", code, msg)
	}
	code, got, msg := upload(t, router, sign("official"), owner.ID, tenant.ID)
	if code != http.StatusCreated || got.Tier != extsign.TierVerified {
		t.Fatalf("official connector: %d %+v %s", code, got, msg)
	}

	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/integrations/connectors", nil, manager.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []trustResp `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	if len(out.Data) != 1 || out.Data[0].ID != "mockcms" || out.Data[0].Tier != extsign.TierVerified || out.Data[0].Developer == "" {
		t.Fatalf("connectors = %+v, want mockcms, verified, with a developer", out.Data)
	}
}

// A zip that takes the id of a built-in provider's page is refused, and
// nothing is stored under that id.
func TestIntegrationExtensionReservedID(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithTrustedKeys(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "ExtReservedCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@extreserved.test", "pass", "owner")

	var manifest map[string]any
	if err := json.Unmarshal(exttest.Manifest(t), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["id"] = "deepl"
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	code, _, msg := upload(t, router, exttest.Zip(t, raw), owner.ID, tenant.ID)
	if code != http.StatusBadRequest || !strings.Contains(msg, `id "deepl" is reserved`) {
		t.Fatalf("reserved id: %d %s", code, msg)
	}
	rows, err := q.ListExtensions(context.Background(), tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Errorf("a refused zip left %d extension rows", len(rows))
	}
}
