package file_test

// A generic XML file's character limit: the upload's inspect step says where
// the file could store it, the uploader's answer (or the filter profile's
// setting) gives the segments their limits, and a draft may change it.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/filterprofile"
	"openloc/internal/parser"
	"openloc/internal/testutil"
)

// limitStringsXML has a limit attribute on its first two strings: a number
// and a word. The first and the last string hold two sentences.
const limitStringsXML = `<?xml version="1.0" encoding="UTF-8"?>
<strings>
  <string id="save" maxlen="30">Save the file. Then close it.</string>
  <string id="cancel" maxlen="none">Cancel</string>
  <string id="open">Open the file. Then read it.</string>
</strings>
`

const (
	// How limitStringsXML is segmented without a limit, and with maxlen.
	limitStringsSplit = "/strings/string[1]#1=Save the file.|/strings/string[1]#2=Then close it.|/strings/string[2]=Cancel|" +
		"/strings/string[3]#1=Open the file.|/strings/string[3]#2=Then read it."
	limitStringsWhole = "/strings/string[1]=Save the file. Then close it.|/strings/string[2]=Cancel|" +
		"/strings/string[3]#1=Open the file.|/strings/string[3]#2=Then read it."
	maxlenAnswer = `{"kind":"attribute","name":"maxlen"}`
)

type xmlLimitScan struct {
	Candidates []struct {
		Kind    string   `json:"kind"`
		Name    string   `json:"name"`
		Count   int      `json:"count"`
		Samples []string `json:"samples"`
		Likely  bool     `json:"likely"`
	} `json:"candidates"`
	Suggested  *parser.XMLLimit `json:"suggested"`
	Configured *parser.XMLLimit `json:"configured"`
}

func (f draftUploadFixture) inspectXML(t *testing.T, name, content string, fields map[string]string) xmlLimitScan {
	t.Helper()
	rec := testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files/inspect", f.draftID), name,
		[]byte(content), fields, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			XMLLimit *xmlLimitScan `json:"xml_limit"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.XMLLimit == nil {
		t.Fatalf("inspect %s = %s, want an xml_limit", name, rec.Body.String())
	}
	return *resp.Data.XMLLimit
}

// uploadXML uploads content with the given xml_limit answer ("" for none)
// and returns the response.
func (f draftUploadFixture) uploadXML(t *testing.T, name, content, answer string) *httptest.ResponseRecorder {
	t.Helper()
	var fields map[string]string
	if answer != "" {
		fields = map[string]string{"xml_limit": answer}
	}
	return testutil.DoMultipartUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", f.draftID), name,
		[]byte(content), fields, f.pm.ID, f.tenant.ID, "project_manager")
}

func (f draftUploadFixture) xmlLimitPath(fileID int64) string {
	return fmt.Sprintf("/api/projects/%d/files/%d/xml-limit", f.draftID, fileID)
}

func (f draftUploadFixture) setXMLLimit(t *testing.T, fileID int64, answer string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, "PUT", f.xmlLimitPath(fileID), json.RawMessage(answer), f.pm.ID, f.tenant.ID, "project_manager")
}

// storedXMLLimit is the file row's xml_limit; "" for NULL.
func (f draftUploadFixture) storedXMLLimit(t *testing.T, fileID int64) string {
	t.Helper()
	var raw *string
	if err := f.pool.QueryRow(context.Background(), `SELECT xml_limit::text FROM files WHERE id = $1`, fileID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw == nil {
		return ""
	}
	return *raw
}

func TestIntegrationXMLLimitInspect(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitInspect")

	got := f.inspectXML(t, "strings.xml", limitStringsXML, nil)
	if len(got.Candidates) != 1 {
		t.Fatalf("candidates = %+v, want maxlen only (id holds words)", got.Candidates)
	}
	if c := got.Candidates[0]; c.Kind != "attribute" || c.Name != "maxlen" || c.Count != 1 || strings.Join(c.Samples, ",") != "30" || !c.Likely {
		t.Errorf("candidate = %+v, want the maxlen attribute, 1 limit, sample 30, likely", c)
	}
	if got.Suggested == nil || *got.Suggested != (parser.XMLLimit{Kind: "attribute", Name: "maxlen"}) {
		t.Errorf("suggested = %v, want the maxlen attribute", got.Suggested)
	}
	if got.Configured != nil {
		t.Errorf("configured = %v, want none: the Default configuration names no limit", got.Configured)
	}
	// Nothing is stored.
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1`, f.draftID); n != 0 {
		t.Errorf("inspect stored %d files", n)
	}

	// A number attribute whose name does not suggest a limit is offered, and
	// nothing is suggested: the upload does not ask.
	ids := f.inspectXML(t, "ids.xml", `<strings><string id="1">Save</string><string id="2">Cancel</string></strings>`, nil)
	if len(ids.Candidates) != 1 || ids.Candidates[0].Name != "id" || ids.Candidates[0].Likely || ids.Suggested != nil {
		t.Errorf("ids = %+v, want the id attribute as an unlikely candidate and no suggestion", ids)
	}

	// Android string resources are another format: nothing to ask.
	android := f.inspectXML(t, "strings.xml", `<resources><string name="ok" maxlen="5">OK</string></resources>`, nil)
	if len(android.Candidates) != 0 || android.Suggested != nil {
		t.Errorf("android = %+v, want nothing to choose from", android)
	}

	path := fmt.Sprintf("/api/projects/%d/files/inspect", f.draftID)
	rec := testutil.DoMultipartUpload(t, f.router, path, "broken.xml", []byte(`<doc><p>Open</doc>`), nil, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	linguist := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "ling@xmllimitinspect.test", "pass", "linguist")
	rec = testutil.DoMultipartUpload(t, f.router, path, "strings.xml", []byte(limitStringsXML), nil, linguist.ID, f.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	other := testutil.SeedTenant(t, f.q, "XMLLimitInspectOther")
	otherPM := testutil.SeedUserWithRole(t, f.q, other.ID, "pm@xmllimitinspectother.test", "pass", "project_manager")
	rec = testutil.DoMultipartUpload(t, f.router, path, "strings.xml", []byte(limitStringsXML), nil, otherPM.ID, other.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}

// The uploader's answer gives the segments their limits and keeps a text
// with a limit whole, through publish and export; without an answer the file
// has no limits and its texts are split into sentences.
func TestIntegrationXMLLimitUpload(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitUpload")

	rec := f.uploadXML(t, "plain.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	plainID := uploadID(t, rec)
	if got := f.segmentKeys(t, plainID); got != limitStringsSplit {
		t.Errorf("segments without an answer = %q, want %q", got, limitStringsSplit)
	}
	if got := f.maxLengths(t, plainID); len(got) != 0 {
		t.Errorf("limits without an answer = %v, want none", got)
	}
	if got := f.storedXMLLimit(t, plainID); got != "" {
		t.Errorf("stored xml_limit without an answer = %s, want NULL", got)
	}

	rec = f.uploadXML(t, "strings.xml", limitStringsXML, `{"kind":"attribute","name":" maxlen "}`)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data struct {
			ID       int64            `json:"id"`
			XMLLimit *parser.XMLLimit `json:"xml_limit"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	fileID := resp.Data.ID
	if resp.Data.XMLLimit == nil || *resp.Data.XMLLimit != (parser.XMLLimit{Kind: "attribute", Name: "maxlen"}) {
		t.Errorf("upload response xml_limit = %v, want the answer as JSON, its name trimmed", resp.Data.XMLLimit)
	}
	check := func(when string) {
		t.Helper()
		if got := f.segmentKeys(t, fileID); got != limitStringsWhole {
			t.Fatalf("segments %s = %q, want %q", when, got, limitStringsWhole)
		}
		// "none" is not a number: that string has no limit and is still read.
		if got := f.maxLengths(t, fileID); len(got) != 1 || got["/strings/string[1]"] != 30 {
			t.Errorf("limits %s = %v, want 30 on the first string only", when, got)
		}
	}
	check("after upload")
	f.publish(t)
	check("after publish")

	out := string(f.exportApproved(t, fileID, "de"))
	for _, want := range []string{
		`<string id="save" maxlen="30">de:Save the file. Then close it.</string>`,
		`<string id="cancel" maxlen="none">de:Cancel</string>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export lacks %q:\n%s", want, out)
		}
	}
}

func TestIntegrationXMLLimitRefusedUploads(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitRefused")
	for name, c := range map[string]struct{ file, content, answer, want string }{
		"not JSON":        {"strings.xml", limitStringsXML, `maxlen`, "not valid JSON"},
		"unknown kind":    {"strings.xml", limitStringsXML, `{"kind":"xpath","name":"maxlen"}`, "in an attribute or in a tag"},
		"kind, no name":   {"strings.xml", limitStringsXML, `{"kind":"tag","name":""}`, "Name the tag"},
		"name, no kind":   {"strings.xml", limitStringsXML, `{"kind":"","name":"maxlen"}`, "an attribute or a tag"},
		"not a name":      {"strings.xml", limitStringsXML, `{"kind":"attribute","name":"max len"}`, "is not an attribute name"},
		"another format":  {"strings.json", `{"a": "Hello"}`, maxlenAnswer, "generic .xml files only"},
		"android strings": {"strings.xml", `<resources><string name="ok">OK</string></resources>`, maxlenAnswer, "generic .xml files only"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.uploadXML(t, c.file, c.content, c.answer)
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("body %s, want %q", rec.Body.String(), c.want)
			}
		})
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1`, f.draftID); n != 0 {
		t.Errorf("refused uploads stored %d files", n)
	}
}

// A filter profile that names the limit applies it with no answer, and says
// so at the inspect step; the uploader's answer, "no limit" included, wins.
func TestIntegrationXMLLimitFromFilterProfile(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitProfile")
	ctx := testutil.Ctx()
	withLimit := parser.DefaultXMLOptions()
	withLimit.Limit = parser.XMLLimit{Kind: parser.XMLLimitAttribute, Name: "maxlen"}
	profile, err := filterprofile.NewService(f.q, f.pool).Create(ctx, f.tenant.ID, 0, filterprofile.Input{
		Name: "Strings with maxlen", Format: "xml", Options: &filterprofile.Options{XML: &withLimit},
	})
	if err != nil {
		t.Fatal(err)
	}
	pick := map[string]string{"filter_profile_id": strconv.FormatInt(profile.ID, 10)}

	got := f.inspectXML(t, "strings.xml", limitStringsXML, pick)
	if got.Configured == nil || *got.Configured != withLimit.Limit {
		t.Errorf("configured with the profile picked = %v, want its maxlen attribute", got.Configured)
	}
	// A file without the attribute is not covered by the profile.
	if got := f.inspectXML(t, "other.xml", `<strings><string limit="9">Save</string></strings>`, pick); got.Configured != nil || got.Suggested == nil {
		t.Errorf("a file without maxlen: %+v, want no configured limit and a suggestion", got)
	}

	project, err := f.q.GetProject(ctx, db.GetProjectParams{ID: f.draftID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := filterprofile.SetChoices(ctx, f.q, f.tenant.ID, project.SettingsProfileID, map[string]*int64{"xml": &profile.ID}); err != nil {
		t.Fatal(err)
	}
	if got := f.inspectXML(t, "strings.xml", limitStringsXML, nil); got.Configured == nil {
		t.Error("configured with the project's pick = none, want its maxlen attribute")
	}

	rec := f.uploadXML(t, "strings.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	fileID := uploadID(t, rec)
	if got := f.segmentKeys(t, fileID); got != limitStringsWhole {
		t.Errorf("segments with the profile = %q, want %q", got, limitStringsWhole)
	}
	if got := f.maxLengths(t, fileID); len(got) != 1 || got["/strings/string[1]"] != 30 {
		t.Errorf("limits with the profile = %v, want 30 on the first string", got)
	}
	if got := f.storedXMLLimit(t, fileID); got != "" {
		t.Errorf("stored xml_limit = %s, want NULL: nobody answered", got)
	}

	rec = f.uploadXML(t, "none.xml", limitStringsXML, `{"kind":"","name":""}`)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	noneID := uploadID(t, rec)
	if got := f.segmentKeys(t, noneID); got != limitStringsSplit {
		t.Errorf("segments with the answer \"no limit\" = %q, want %q", got, limitStringsSplit)
	}
	if got := f.maxLengths(t, noneID); len(got) != 0 {
		t.Errorf("limits with the answer \"no limit\" = %v, want none", got)
	}
	// The answer holds at publish too, where the file is parsed again.
	f.publish(t)
	if got := f.maxLengths(t, noneID); len(got) != 0 {
		t.Errorf("limits after publish with the answer \"no limit\" = %v, want none", got)
	}
}

// While the project is a draft the answer can change: the file is segmented
// again. Bad answers and files of another format are refused.
func TestIntegrationXMLLimitChange(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitChange")
	rec := f.uploadXML(t, "strings.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	fileID := uploadID(t, rec)

	read := func() (parser.XMLLimit, []string) {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, f.router, "GET", f.xmlLimitPath(fileID), nil, f.pm.ID, f.tenant.ID, "project_manager")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var got struct {
			Data struct {
				Limit      parser.XMLLimit `json:"limit"`
				Candidates []struct {
					Name string `json:"name"`
				} `json:"candidates"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &got)
		names := make([]string, len(got.Data.Candidates))
		for i, c := range got.Data.Candidates {
			names[i] = c.Name
		}
		return got.Data.Limit, names
	}
	if limit, names := read(); !limit.IsZero() || strings.Join(names, ",") != "maxlen" {
		t.Errorf("before the change: limit %+v, candidates %v; want no limit and maxlen to choose", limit, names)
	}

	rec = f.setXMLLimit(t, fileID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var updated struct {
		Data struct {
			SegmentCount int `json:"segment_count"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &updated)
	if updated.Data.SegmentCount != 4 {
		t.Errorf("segment_count after the change = %d, want 4", updated.Data.SegmentCount)
	}
	if got := f.segmentKeys(t, fileID); got != limitStringsWhole {
		t.Errorf("segments after the change = %q, want %q", got, limitStringsWhole)
	}
	if got := f.maxLengths(t, fileID); len(got) != 1 || got["/strings/string[1]"] != 30 {
		t.Errorf("limits after the change = %v, want 30 on the first string", got)
	}
	if limit, _ := read(); limit != (parser.XMLLimit{Kind: "attribute", Name: "maxlen"}) {
		t.Errorf("limit read back = %+v, want the maxlen attribute", limit)
	}

	for name, c := range map[string]struct{ body, want string }{
		"unknown kind":  {`{"kind":"xpath","name":"maxlen"}`, "in an attribute or in a tag"},
		"no name":       {`{"kind":"attribute"}`, "Name the attribute"},
		"not an object": {`"maxlen"`, "invalid request body"},
	} {
		t.Run(name, func(t *testing.T) {
			rec := f.setXMLLimit(t, fileID, c.body)
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("body %s, want %q", rec.Body.String(), c.want)
			}
		})
	}
	if got := f.segmentKeys(t, fileID); got != limitStringsWhole {
		t.Errorf("segments after the refused changes = %q, want %q", got, limitStringsWhole)
	}

	// "No limit" reads the file as it was first.
	rec = f.setXMLLimit(t, fileID, `{"kind":"","name":""}`)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.segmentKeys(t, fileID); got != limitStringsSplit {
		t.Errorf("segments after \"no limit\" = %q, want %q", got, limitStringsSplit)
	}

	jsonID := f.upload(t, "strings.json", `{"a": "Hello"}`)
	rec = f.setXMLLimit(t, jsonID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	rec = testutil.DoRequestWithRole(t, f.router, "GET", f.xmlLimitPath(jsonID), nil, f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// Once the project is live, or the file has jobs, the answer is fixed: a new
// one would drop the segments the translations hang on.
func TestIntegrationXMLLimitRefusedOnceLive(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitLive")
	rec := f.uploadXML(t, "strings.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	fileID := uploadID(t, rec)

	if _, err := f.pool.Exec(context.Background(), `INSERT INTO jobs (file_id, target_language) VALUES ($1, 'fr')`, fileID); err != nil {
		t.Fatal(err)
	}
	rec = f.setXMLLimit(t, fileID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if _, err := f.pool.Exec(context.Background(), `DELETE FROM jobs WHERE file_id = $1`, fileID); err != nil {
		t.Fatal(err)
	}

	f.publish(t)
	rec = f.setXMLLimit(t, fileID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "only while the project is a draft") {
		t.Errorf("body %s, want the draft-only refusal", rec.Body.String())
	}
	if got := f.segmentKeys(t, fileID); got != limitStringsSplit {
		t.Errorf("segments after the refused changes = %q, want %q", got, limitStringsSplit)
	}
	if got := f.storedXMLLimit(t, fileID); got != "" {
		t.Errorf("stored xml_limit after the refused changes = %s, want NULL", got)
	}
}

// A change of the limit reads the whole file again, so it waits for room like
// every read of an XML file: while the server is busy reading other large
// files it answers 503 and changes nothing, and it works once there is room.
func TestIntegrationXMLLimitChangeBusyIs503(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitBusy")
	rec := f.uploadXML(t, "strings.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	fileID := uploadID(t, rec)

	release := parser.HoldParseBudgetForTesting(50 * time.Millisecond)
	defer release()
	rec = f.setXMLLimit(t, fileID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusServiceUnavailable)
	if !strings.Contains(rec.Body.String(), "Try again in a moment") {
		t.Errorf("body %s, want the busy message", rec.Body.String())
	}
	if got := f.segmentKeys(t, fileID); got != limitStringsSplit {
		t.Errorf("segments after the busy change = %q, want %q", got, limitStringsSplit)
	}
	if got := f.storedXMLLimit(t, fileID); got != "" {
		t.Errorf("stored xml_limit after the busy change = %s, want NULL", got)
	}

	release()
	rec = f.setXMLLimit(t, fileID, maxlenAnswer)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

func TestIntegrationXMLLimitRolesAndTenantScope(t *testing.T) {
	f := newDraftUploadFixture(t, "XMLLimitScope")
	rec := f.uploadXML(t, "strings.xml", limitStringsXML, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	fileID := uploadID(t, rec)
	path := f.xmlLimitPath(fileID)

	other := testutil.SeedTenant(t, f.q, "XMLLimitScopeOther")
	otherPM := testutil.SeedUserWithRole(t, f.q, other.ID, "pm@xmllimitscopeother.test", "pass", "project_manager")
	otherProject := testutil.SeedProject(t, f.q, other.ID, "Other", "en", []string{"fr"})
	sameTenantProject := testutil.SeedProject(t, f.q, f.tenant.ID, "Second", "en", []string{"fr"})
	linguist := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "ling@xmllimitscope.test", "pass", "linguist")

	for name, c := range map[string]struct {
		path             string
		userID, tenantID int64
		role             string
		want             int
	}{
		"another tenant":                   {path, otherPM.ID, other.ID, "project_manager", http.StatusNotFound},
		"another tenant's project in path": {fmt.Sprintf("/api/projects/%d/files/%d/xml-limit", otherProject.ID, fileID), otherPM.ID, other.ID, "project_manager", http.StatusNotFound},
		"another project of the tenant":    {fmt.Sprintf("/api/projects/%d/files/%d/xml-limit", sameTenantProject.ID, fileID), f.pm.ID, f.tenant.ID, "project_manager", http.StatusNotFound},
		"a linguist":                       {path, linguist.ID, f.tenant.ID, "linguist", http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			rec := testutil.DoRequestWithRole(t, f.router, "GET", c.path, nil, c.userID, c.tenantID, c.role)
			testutil.AssertStatus(t, rec, c.want)
			rec = testutil.DoRequestWithRole(t, f.router, "PUT", c.path, json.RawMessage(maxlenAnswer), c.userID, c.tenantID, c.role)
			testutil.AssertStatus(t, rec, c.want)
		})
	}
	if got := f.segmentKeys(t, fileID); got != limitStringsSplit {
		t.Errorf("segments after the refused requests = %q, want %q", got, limitStringsSplit)
	}
	if got := f.storedXMLLimit(t, fileID); got != "" {
		t.Errorf("stored xml_limit after the refused requests = %s, want NULL", got)
	}

	// The write itself is scoped: another tenant's id finds no file.
	_, err := f.q.UpdateFileXMLLimit(context.Background(), db.UpdateFileXMLLimitParams{ID: fileID, XmlLimit: []byte(maxlenAnswer), TenantID: other.ID})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("UpdateFileXMLLimit as another tenant: err = %v, want no rows", err)
	}
	if got := f.storedXMLLimit(t, fileID); got != "" {
		t.Errorf("stored xml_limit after another tenant's write = %s, want NULL", got)
	}

	// An owner may, like a project manager.
	owner := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "owner@xmllimitscope.test", "pass", "owner")
	rec = testutil.DoRequestWithRole(t, f.router, "PUT", path, json.RawMessage(maxlenAnswer), owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.storedXMLLimit(t, fileID); !strings.Contains(got, `"maxlen"`) {
		t.Errorf("stored xml_limit after the owner's change = %s, want the maxlen attribute", got)
	}
}
