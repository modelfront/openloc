package publicapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// specOp is one operation of the spec.
type specOp struct {
	method, path string
	op           *openapi3.Operation
}

func specOps(t *testing.T) []specOp {
	t.Helper()
	doc := apptest.APISpec().Doc
	var out []specOp
	for _, path := range doc.Paths.InMatchingOrder() {
		for method, op := range doc.Paths.Value(path).Operations() {
			out = append(out, specOp{method: method, path: path, op: op})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].op.OperationID < out[j].op.OperationID })
	if len(out) < 70 {
		t.Fatalf("only %d operations in the spec", len(out))
	}
	return out
}

func (o specOp) name() string { return o.method + " " + o.path }

func (o specOp) roles() []string {
	raw, _ := o.op.Extensions["x-roles"].([]any)
	out := make([]string, 0, len(raw))
	for _, r := range raw {
		out = append(out, fmt.Sprint(r))
	}
	return out
}

// handlerChecked marks an operation whose handler narrows the route gate
// further (a live project's delete is owner/admin even though managers pass
// the route), so only the route gate's refusals are asserted for it.
func (o specOp) handlerChecked() bool {
	v, _ := o.op.Extensions["x-handler-check"].(bool)
	return v
}

// sampleBody is a valid body for each writing operation, so a refusal in the
// tests below comes from the gate under test and not from validation.
func sampleBody(f *fixture, operationID string) any {
	switch operationID {
	case "translatePortalText":
		return map[string]any{"text": "Gate probe.", "source": "en", "targets": []string{"de"}}
	case "createProject":
		return map[string]any{"name": "Gate probe", "source_language": "en", "target_languages": []string{"de"}, "workflow_id": f.ids["workflowID"]}
	case "updateProject":
		return map[string]any{"name": "Renamed"}
	case "assignJob":
		return map[string]any{"user_id": f.users["linguist"].ID}
	case "createView":
		return map[string]any{"task_ids": []int64{f.ids["freeTaskID"]}, "tasks": []map[string]any{{"kind": "repetitions"}}}
	case "updateViewTask":
		return map[string]any{"assigned_to": f.users["linguist"].ID, "deadline": nil}
	case "answerVendorDeadline":
		return map[string]any{"approve": false}
	case "saveJobToTM", "saveFileToTM":
		return map[string]any{"include_unconfirmed": true}
	case "saveSegmentDraft":
		return map[string]any{"text": "Hallo Welt."}
	case "confirmSegment":
		return map[string]any{"text": "Hallo Welt."}
	case "splitSegment":
		return map[string]any{"offset": 5}
	case "joinSegments":
		return map[string]any{"segments": []map[string]any{{"id": f.ids["translationID"]}, {"id": f.ids["secondPieceID"]}}}
	case "sendPortalDraft":
		return map[string]any{"source": "en", "targets": []string{"de"}}
	case "addComment":
		return map[string]any{"content": "Looks fine."}
	case "createTM":
		return map[string]any{"name": "Probe memory", "source_language": "en", "target_languages": []string{"de"}}
	case "renameTM", "updateGlossary", "renamePortalRequest":
		return map[string]any{"name": "Renamed"}
	case "createGlossary":
		return map[string]any{"name": "Probe glossary", "source_language": "en"}
	case "createConcept":
		return map[string]any{"terms": []map[string]any{{"language": "en", "text": "hello"}, {"language": "de", "text": "hallo"}}}
	case "createWorkflow", "replaceWorkflow":
		return map[string]any{"name": "Probe workflow", "steps": []map[string]any{{"step_definition_id": f.ids["stepDefinitionID"]}}}
	case "createWorkflowStep", "replaceWorkflowStep":
		return map[string]any{"name": "Proofread", "type": "human"}
	case "createLabel":
		return map[string]any{"name": "Region", "values": []string{"EU"}}
	case "addLabelValue":
		return map[string]any{"value": "Low"}
	case "setProjectLabels":
		return map[string]any{"value_ids": []int64{f.ids["valueID"]}}
	case "changeMemberRole":
		return map[string]any{"role": "project_manager"}
	case "setMemberLimits", "setVendorOrgLimits":
		return map[string]any{"step_definition_ids": []int64{f.ids["stepDefinitionID"]}, "domain_value_ids": []int64{}}
	case "createInvite":
		return map[string]any{"email": fmt.Sprintf("probe-%d@example.com", f.tenant.ID), "role": "linguist"}
	case "createAIPrompt", "replaceAIPrompt":
		return map[string]any{"name": "Probe prompt", "mode": "qe", "prompt_text": "Check the translation."}
	case "createAIEngine", "replaceAIEngine":
		return map[string]any{"name": "Probe engine", "token_id": f.ids["tokenID"], "model": apptest.MockExtensionID}
	case "createSegmentationProfile":
		return map[string]any{"name": "Probe rules", "source_language": "en", "definition": sampleSegmentationDefinition}
	case "replaceSegmentationProfile":
		tenantID := f.tenant.ID
		cur, err := f.q.GetSegmentationProfile(context.Background(), db.GetSegmentationProfileParams{ID: f.ids["profileID"], TenantID: &tenantID})
		if err != nil {
			panic(err)
		}
		return map[string]any{"name": "Probe rules v2", "source_language": "en", "definition": sampleSegmentationDefinition,
			"updated_at": cur.UpdatedAt.Time.Format(time.RFC3339Nano)}
	case "createFilterProfile":
		return map[string]any{"name": "Probe sheet", "format": "xlsx", "options": map[string]any{"xlsx": map[string]any{"columns": []string{"B"}}}}
	case "setFilterProfileDefault":
		return map[string]any{"format": "xlsx", "filter_profile_id": nil}
	case "replaceFilterProfile":
		tenantID := f.tenant.ID
		cur, err := f.q.GetFilterProfile(context.Background(), db.GetFilterProfileParams{ID: f.ids["filterProfileID"], TenantID: &tenantID})
		if err != nil {
			panic(err)
		}
		return map[string]any{"name": "Probe sheet v2", "options": map[string]any{}, "updated_at": cur.UpdatedAt.Time.Format(time.RFC3339Nano)}
	}
	return nil
}

var sampleSegmentationDefinition = map[string]any{
	"mode": "sentence", "rules": []map[string]any{{"before": `[.!?]`, "after": `\s`, "break": true}},
	"abbreviations": []string{"Dr"}, "number_abbreviations": []string{},
}

// sampleUpload is the file each upload operation sends in its `file` field.
func sampleUpload(operationID string) (name, content string, ok bool) {
	switch operationID {
	case "uploadFile":
		return "probe.txt", "Probe sentence.\n", true
	case "importTMX":
		return "probe.tmx", sampleTMX, true
	case "importGlossary":
		return "probe.tbx", sampleTBX, true
	case "createPortalRequest", "addPortalRequestFiles":
		return "probe.txt", "Gate probe.\n", true
	}
	return "", "", false
}

// sampleUploadFields are the form fields an upload operation sends next to
// its file.
func sampleUploadFields(operationID string) map[string]string {
	if operationID == "createPortalRequest" {
		return map[string]string{"source": "en", "targets": "de"}
	}
	return nil
}

const sampleTBX = `<?xml version="1.0" encoding="UTF-8"?>
<tbx style="dca" type="TBX-Basic" xml:lang="en" xmlns="urn:iso:std:iso:30042:ed-2">
  <text><body>
    <conceptEntry id="c1">
      <langSec xml:lang="en"><termSec><term>probe</term></termSec></langSec>
      <langSec xml:lang="de"><termSec><term>Sonde</term></termSec></langSec>
    </conceptEntry>
  </body></text>
</tbx>`

// call sends the operation as the holder of key, without spec validation:
// these probes are about the status, and the flow tests check the shapes.
func call(f *fixture, o specOp, key string) int {
	return send(f, o.method, f.path(o.path)+sampleQuery(f, o.op.OperationID), o.op.OperationID, key)
}

// sampleQuery is the required query string of operationID, filled from the
// fixture.
func sampleQuery(f *fixture, operationID string) string {
	switch operationID {
	case "downloadPortalRequestsArchive":
		return fmt.Sprintf("?ids=%d", f.ids["requestID"])
	case "listAssignCandidates":
		return fmt.Sprintf("?task_ids=%d", f.ids["stepID"])
	}
	return ""
}

// send is call for an explicit method and path, with operationID's sample
// body or upload.
func send(f *fixture, method, path, operationID, key string) int {
	body, contentType := "{}", "application/json"
	if b := sampleBody(f, operationID); b != nil {
		raw, err := json.Marshal(b)
		if err != nil {
			panic(err)
		}
		body = string(raw)
	}
	if name, content, ok := sampleUpload(operationID); ok {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		var err error
		for k, v := range sampleUploadFields(operationID) {
			if err == nil {
				err = mw.WriteField(k, v)
			}
		}
		fw, ferr := mw.CreateFormFile("file", name)
		if err == nil {
			err = ferr
		}
		if err == nil {
			_, err = io.WriteString(fw, content)
		}
		if err == nil {
			err = mw.Close()
		}
		if err != nil {
			panic(err)
		}
		body, contentType = buf.String(), mw.FormDataContentType()
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Authorization", "Bearer "+key)
	return serve(f.router, req).Code
}

// successCode is the operation's documented 2xx status.
func (o specOp) successCode() int {
	best := 0
	for code := range o.op.Responses.Map() {
		if n, err := strconv.Atoi(code); err == nil && n >= 200 && n < 300 && (best == 0 || n < best) {
			best = n
		}
	}
	if best == 0 {
		panic(o.name() + " documents no 2xx response")
	}
	return best
}

// wrote reports whether a call may have changed the fixture: a write that was
// not refused. The role tests share one fixture per operation until then, so a
// refused call or a read runs on the same items as the next role.
func wrote(o specOp, code int) bool {
	return o.method != http.MethodGet && code != http.StatusForbidden
}

// prepare makes the fixture's items usable by role for operation o: a comment
// can only be deleted by its author, so deleteComment gets one of role's own.
// It reports whether it changed the fixture in a way the next role must not
// see; the role tests then drop the fixture after the call.
func prepare(t *testing.T, f *fixture, o specOp, role string) (changed bool) {
	t.Helper()
	if o.op.OperationID == "answerVendorDeadline" {
		f.proposeVendorDeadline(t)
		return
	}
	if strings.Contains(o.path, "{viewID}") {
		f.filteredView(t)
		return
	}
	if o.op.OperationID == "createView" {
		// A task of its own, so the view the call creates leaves the
		// fixture's task alone.
		f.ids["freeTaskID"] = f.repeatedTask(t)
		return
	}
	if o.op.OperationID == "joinSegments" {
		// A join puts the pieces of a split back: split the fixture's segment.
		split := f.path("/jobs/{jobID}/segments/{translationID}/split")
		if code := send(f, http.MethodPost, split, "splitSegment", f.keys["owner"]); code != http.StatusOK {
			t.Fatalf("split before the join: %d", code)
		}
		rows, err := f.q.ListEditorIndex(context.Background(), db.ListEditorIndexParams{
			TargetLanguage: "de", FileIds: []int64{f.file.ID}, TenantID: f.tenant.ID,
		})
		if err != nil || len(rows) != 2 {
			t.Fatalf("pieces after the split: %d (%v)", len(rows), err)
		}
		f.ids["secondPieceID"] = rows[1].TranslationID
		return true
	}
	if role == "customer" && slices.Contains(o.roles(), role) && (strings.Contains(o.path, "{projectID}") || strings.Contains(o.path, "{fileID}")) {
		// A customer reaches a project only when it is their own portal
		// request: the operation runs on one of theirs.
		id := f.portalRequest(t, role)
		jobs, err := f.q.ListPortalProjectJobs(context.Background(), id)
		if err != nil || len(jobs) == 0 {
			t.Fatalf("the customer's request jobs: %d (%v)", len(jobs), err)
		}
		f.project.ID, f.file.ID = id, jobs[0].FileID
		return true
	}
	if strings.Contains(o.path, "{requestID}") || o.op.OperationID == "downloadPortalRequestsArchive" {
		// The caller's own request; a role the portal refuses cannot make
		// one, so it is sent the owner's.
		maker := role
		if !slices.Contains(o.roles(), role) {
			maker = "owner"
		}
		if o.op.OperationID == "sendPortalDraft" {
			f.ids["requestID"] = f.portalDraft(t, maker)
		} else {
			f.ids["requestID"] = f.portalRequest(t, maker)
		}
		return
	}
	if o.op.OperationID != "deleteComment" {
		return
	}
	author := f.users[role].ID
	c, err := f.q.CreateComment(context.Background(), db.CreateCommentParams{TranslationID: f.ids["translationID"], UserID: &author, Content: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	f.ids["commentID"] = c.ID
	return false
}

// Every route mounted under /api/v1 is in the spec, and every operation in
// the spec is mounted: an undocumented endpoint or a documented ghost fails.
func TestIntegrationV1_SpecMatchesRoutes(t *testing.T) {
	_, router, cleanup := newRouter(t)
	defer cleanup()

	mounted := map[string]bool{}
	err := chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		rest, ok := strings.CutPrefix(route, "/api/v1/")
		if !ok {
			return nil
		}
		path := "/" + strings.TrimSuffix(rest, "/")
		mounted[method+" "+path] = true
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, o := range specOps(t) {
		documented[o.name()] = true
		if !mounted[o.name()] {
			t.Errorf("%s is in the spec but not mounted", o.name())
		}
	}
	for route := range mounted {
		if !documented[route] {
			t.Errorf("%s is mounted but not in the spec", route)
		}
	}
}

// A key from one organization finds nothing in another: every operation that
// names an item answers 404 for another organization's ids. The same request
// with the owner's own key then succeeds, so the 404 comes from the
// organization check and not from a bad id or body, and the attack changed
// nothing the owner relies on.
func TestIntegrationV1_OtherOrganizationIs404(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	attacker := newFixture(t, q, router, "Attacker")

	probed := 0
	for i, o := range specOps(t) {
		if !strings.Contains(o.path, "{") {
			continue
		}
		probed++
		// A fresh victim per operation: the control call may delete the item.
		victim := newFixture(t, q, router, fmt.Sprintf("Victim%d", i))
		prepare(t, victim, o, "owner")
		// A key per call: one key sending every probe would hit its rate limit.
		if code := call(victim, o, attacker.key(t, "owner")); code != http.StatusNotFound {
			t.Errorf("%s with another organization's ids = %d, want 404", o.name(), code)
		}
		if code := call(victim, o, victim.key(t, "owner")); code != o.successCode() {
			t.Errorf("%s with the organization's own key = %d, want %d", o.name(), code, o.successCode())
		}
	}
	if probed == 0 {
		t.Fatal("no operation with path parameters probed")
	}
}

// A list shows only the caller's organization: every list operation returns
// the victim's items to the victim and none of them to another organization.
func TestIntegrationV1_ListsShowOnlyOwnOrganization(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	victim := newFixture(t, q, router, "ListVictim")
	attacker := newFixture(t, q, router, "ListAttacker")
	// The portal lists only the caller's own requests: one for each owner.
	victim.portalRequest(t, "owner")
	attacker.portalRequest(t, "owner")

	ids := func(f *fixture, o specOp, key string) map[float64]bool {
		t.Helper()
		rec := serve(f.router, httpRequest(http.MethodGet, "/api/v1"+o.path, key))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", o.name(), rec.Code, rec.Body.String())
		}
		var body struct {
			Data []map[string]any `json:"data"`
		}
		decodeJSON(t, rec, &body)
		out := map[float64]bool{}
		for _, item := range body.Data {
			// A built-in segmentation or filter profile is shared by every
			// organization; only the organization's own items count.
			if item["builtin"] == true {
				continue
			}
			id, ok := item["id"].(float64)
			if !ok {
				t.Fatalf("%s: an item has no numeric id: %v", o.name(), item)
			}
			out[id] = true
		}
		return out
	}

	lists := 0
	for _, o := range specOps(t) {
		// Every GET without a path parameter is a list, except the spec itself,
		// the portal's configuration, its draft and its zip of named requests
		// (whose ownership the portal's own tests probe) and the assign
		// candidates, which judge named tasks (assignlimit's tests probe
		// another org's).
		if o.method != http.MethodGet || strings.Contains(o.path, "{") ||
			o.op.OperationID == "getOpenAPISpec" || o.op.OperationID == "getPortalConfig" ||
			o.op.OperationID == "getPortalDraft" ||
			o.op.OperationID == "downloadPortalRequestsArchive" || o.op.OperationID == "listAssignCandidates" {
			continue
		}
		lists++
		own := ids(victim, o, victim.key(t, "owner"))
		if len(own) == 0 {
			t.Errorf("%s: the victim sees none of its own items, so the probe proves nothing", o.name())
			continue
		}
		for id := range ids(victim, o, attacker.key(t, "owner")) {
			if own[id] {
				t.Errorf("%s: another organization sees item %v", o.name(), id)
			}
		}
	}
	if lists < 10 {
		t.Fatalf("only %d list operations probed", lists)
	}
}

// A read-only key reads, and every other method is refused.
func TestIntegrationV1_ReadOnlyKeyCannotWrite(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "ReadOnly")

	reads, writes := 0, 0
	for _, o := range specOps(t) {
		// A key per operation: one key reading every operation would hit its
		// rate limit.
		readKey := testutil.SeedAPIToken(t, f.q, f.tenant.ID, f.users["owner"].ID, "read", time.Hour)
		prepare(t, f, o, "owner")
		code := call(f, o, readKey)
		if o.method == http.MethodGet {
			reads++
			if code != o.successCode() {
				t.Errorf("read-only key on %s = %d, want %d", o.name(), code, o.successCode())
			}
			continue
		}
		writes++
		req := httpRequest(o.method, f.path(o.path), readKey)
		rec := serve(router, req)
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "read_only_key" {
			t.Errorf("read-only key on %s = %d %s, want 403 read_only_key", o.name(), rec.Code, rec.Body.String())
		}
	}
	if reads == 0 || writes == 0 {
		t.Fatalf("probed %d reading and %d writing operations; want both", reads, writes)
	}
}

// Each operation lets in exactly the roles its x-roles names: the others get
// 403, the named ones get the documented success status. An operation marked
// x-handler-check narrows further in the handler: on the fixture's live
// project only owner and admin pass it, so other named roles get 403 there.
func TestIntegrationV1_RolesMatchSpec(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()

	n := 0
	for _, o := range specOps(t) {
		allowed := o.roles()
		var f *fixture
		for _, role := range roles {
			if f == nil {
				n++
				f = newFixture(t, q, router, fmt.Sprintf("Roles%d", n))
			}
			changed := prepare(t, f, o, role)
			code := call(f, o, f.keys[role])
			want := o.successCode()
			if !slices.Contains(allowed, role) || (o.handlerChecked() && role != "owner" && role != "admin") {
				want = http.StatusForbidden
			}
			if code != want {
				t.Errorf("%s as %s = %d, want %d (x-roles %v)", o.name(), role, code, want, allowed)
			}
			if changed || wrote(o, code) {
				f = nil
			}
		}
	}
}

// appTwin maps each v1 operation to the app route it mirrors. Every v1
// operation must be listed (the spec itself is the only exception), so a new
// one cannot skip the parity check.
var appTwin = map[string]string{
	"listProjects":         "GET /api/projects",
	"createProject":        "POST /api/projects",
	"getProject":           "GET /api/projects/{projectID}",
	"updateProject":        "PATCH /api/projects/{projectID}",
	"deleteProject":        "DELETE /api/projects/{projectID}",
	"archiveProject":       "POST /api/projects/{projectID}/archive",
	"unarchiveProject":     "POST /api/projects/{projectID}/unarchive",
	"listProjectJobs":      "GET /api/projects/{projectID}/jobs",
	"listFiles":            "GET /api/projects/{projectID}/files",
	"uploadFile":           "POST /api/projects/{projectID}/files",
	"getFile":              "GET /api/projects/{projectID}/files/{fileID}",
	"deleteFile":           "DELETE /api/projects/{projectID}/files/{fileID}",
	"downloadSourceFile":   "GET /api/files/{fileID}/download",
	"getJob":               "GET /api/jobs/{jobID}",
	"deleteJob":            "DELETE /api/jobs/{jobID}",
	"exportJob":            "GET /api/jobs/{jobID}/export",
	"assignJob":            "POST /api/jobs/{jobID}/assign",
	"answerVendorDeadline": "POST /api/jobs/{jobID}/workflow/steps/{stepID}/vendor-deadline",
	"saveJobToTM":          "POST /api/jobs/{jobID}/save-to-tm",
	"saveFileToTM":         "POST /api/files/{fileID}/save-to-tm",

	"listSegments":     "GET /api/jobs/{jobID}/translations",
	"saveSegmentDraft": "PUT /api/files/{fileID}/translations/{translationID}/draft",
	"confirmSegment":   "PUT /api/files/{fileID}/translations/{translationID}",
	"splitSegment":     "POST /api/jobs/{jobID}/segments/split",
	"joinSegments":     "POST /api/jobs/{jobID}/segments/join",
	"listComments":     "GET /api/translations/{translationID}/comments",
	"addComment":       "POST /api/translations/{translationID}/comments",
	"deleteComment":    "DELETE /api/translations/{translationID}/comments/{commentID}",
	"resolveComment":   "POST /api/translations/{translationID}/comments/{commentID}/resolve",
	"reopenComment":    "POST /api/translations/{translationID}/comments/{commentID}/reopen",

	"listTMs":       "GET /api/tms",
	"createTM":      "POST /api/tms",
	"getTM":         "GET /api/tms/{tmID}",
	"renameTM":      "PATCH /api/tms/{tmID}",
	"deleteTM":      "DELETE /api/tms/{tmID}",
	"listTMEntries": "GET /api/tms/{tmID}/entries",
	"importTMX":     "POST /api/tms/{tmID}/import",
	"listTMImports": "GET /api/tms/{tmID}/imports",
	"exportTMX":     "GET /api/tms/{tmID}/export",

	"listGlossaries": "GET /api/terminology",
	"createGlossary": "POST /api/terminology",
	"getGlossary":    "GET /api/terminology/{glossaryID}",
	"updateGlossary": "PATCH /api/terminology/{glossaryID}",
	"deleteGlossary": "DELETE /api/terminology/{glossaryID}",
	"listConcepts":   "GET /api/terminology/{glossaryID}/concepts",
	"createConcept":  "POST /api/terminology/{glossaryID}/concepts",
	"deleteConcept":  "DELETE /api/terminology/{glossaryID}/concepts/{conceptID}",
	"importGlossary": "POST /api/terminology/{glossaryID}/import-tbx",
	"exportGlossary": "GET /api/terminology/{glossaryID}/export-tbx",

	"listTemplates":     "GET /api/templates",
	"getTemplate":       "GET /api/templates/{templateID}",
	"duplicateTemplate": "POST /api/templates/{templateID}/duplicate",
	"deleteTemplate":    "DELETE /api/templates/{templateID}",

	"listWorkflows":       "GET /api/workflows",
	"createWorkflow":      "POST /api/workflows",
	"getWorkflow":         "GET /api/workflows/{workflowID}",
	"replaceWorkflow":     "PUT /api/workflows/{workflowID}",
	"deleteWorkflow":      "DELETE /api/workflows/{workflowID}",
	"listWorkflowSteps":   "GET /api/step-definitions",
	"createWorkflowStep":  "POST /api/step-definitions",
	"getWorkflowStep":     "GET /api/step-definitions/{stepDefinitionID}",
	"replaceWorkflowStep": "PUT /api/step-definitions/{stepDefinitionID}",
	"deleteWorkflowStep":  "DELETE /api/step-definitions/{stepDefinitionID}",

	"listLabels":        "GET /api/labels",
	"createLabel":       "POST /api/labels",
	"deleteLabel":       "DELETE /api/labels/{labelID}",
	"addLabelValue":     "POST /api/labels/{labelID}/values",
	"deleteLabelValue":  "DELETE /api/labels/{labelID}/values/{valueID}",
	"listProjectLabels": "GET /api/projects/{projectID}/labels",
	"setProjectLabels":  "PUT /api/projects/{projectID}/labels",

	"getPortalConfig":               "GET /api/portal/config",
	"listPortalSetups":              "GET /api/portal/setups",
	"listPortalRequests":            "GET /api/portal/requests",
	"createPortalRequest":           "POST /api/portal/requests",
	"getPortalRequest":              "GET /api/portal/requests/{requestID}",
	"renamePortalRequest":           "PATCH /api/portal/requests/{requestID}",
	"deletePortalRequest":           "DELETE /api/portal/requests/{requestID}",
	"translatePortalText":           "POST /api/portal/translate",
	"downloadPortalRequest":         "GET /api/portal/requests/{requestID}/download",
	"downloadPortalRequestsArchive": "GET /api/portal/requests/archive",
	"getPortalDraft":                "GET /api/portal/draft",
	"addPortalRequestFiles":         "POST /api/portal/requests/{requestID}/files",
	"sendPortalDraft":               "POST /api/portal/requests/{requestID}/send",

	"listMembers":          "GET /api/members",
	"changeMemberRole":     "PUT /api/members/{userID}/role",
	"removeMember":         "DELETE /api/members/{userID}",
	"listInvites":          "GET /api/invites",
	"createInvite":         "POST /api/invites",
	"revokeInvite":         "DELETE /api/invites/{inviteID}",
	"setMemberLimits":      "PUT /api/members/{userID}/limits",
	"setVendorOrgLimits":   "PUT /api/vendor-orgs/{vendorID}/limits",
	"listAssignCandidates": "GET /api/assign-candidates?task_ids={stepID}",

	"listAIPrompts":   "GET /api/ai/prompts",
	"createAIPrompt":  "POST /api/ai/prompts",
	"replaceAIPrompt": "PATCH /api/ai/prompts/{promptID}",
	"deleteAIPrompt":  "DELETE /api/ai/prompts/{promptID}",
	"listAIEngines":   "GET /api/ai/engines",
	"createAIEngine":  "POST /api/ai/engines",
	"replaceAIEngine": "PATCH /api/ai/engines/{engineID}",
	"deleteAIEngine":  "DELETE /api/ai/engines/{engineID}",

	"listSegmentationProfiles":   "GET /api/segmentation-profiles",
	"createSegmentationProfile":  "POST /api/segmentation-profiles",
	"getSegmentationProfile":     "GET /api/segmentation-profiles/{profileID}",
	"replaceSegmentationProfile": "PUT /api/segmentation-profiles/{profileID}",
	"deleteSegmentationProfile":  "DELETE /api/segmentation-profiles/{profileID}",
	"exportSegmentationSRX":      "GET /api/segmentation-profiles/{profileID}/srx",
	"listFilterProfiles":         "GET /api/filter-profiles",
	"createFilterProfile":        "POST /api/filter-profiles",
	"getFilterProfile":           "GET /api/filter-profiles/{filterProfileID}",
	"replaceFilterProfile":       "PUT /api/filter-profiles/{filterProfileID}",
	"deleteFilterProfile":        "DELETE /api/filter-profiles/{filterProfileID}",
	"setFilterProfileDefault":    "PUT /api/filter-profiles/defaults",

	"listViews":        "GET /api/projects/{projectID}/views",
	"createView":       "POST /api/projects/{projectID}/views",
	"getView":          "GET /api/views/{viewID}",
	"rollBackView":     "POST /api/views/{viewID}/rollback",
	"updateViewTask":   "PATCH /api/views/{viewID}/tasks/{taskID}",
	"completeViewTask": "POST /api/views/{viewID}/tasks/{taskID}/complete",
	"reopenViewTask":   "POST /api/views/{viewID}/tasks/{taskID}/reopen",
}

// Every v1 route refuses exactly the roles its app twin refuses, so the two
// surfaces cannot drift apart when a gate changes on one of them.
func TestIntegrationV1_GatesMatchAppRoutes(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()

	n := 0
	for _, o := range specOps(t) {
		if o.op.OperationID == "getOpenAPISpec" {
			continue
		}
		twin, ok := appTwin[o.op.OperationID]
		if !ok {
			t.Errorf("%s (%s) has no app twin listed in appTwin", o.name(), o.op.OperationID)
			continue
		}
		method, appPath, _ := strings.Cut(twin, " ")
		var f *fixture
		for _, role := range roles {
			if f == nil {
				n++
				f = newFixture(t, q, router, fmt.Sprintf("Twin%d", n))
			}
			changed := prepare(t, f, o, role)
			appCode := send(f, method, f.fill(appPath), o.op.OperationID, f.keys[role])
			// A twin path that does not exist (401 from an unmatched route's
			// auth, 404, 405) would never return 403 and pass for any gate.
			if appCode == http.StatusUnauthorized || appCode == http.StatusNotFound || appCode == http.StatusMethodNotAllowed {
				t.Errorf("%s as %s: app twin %s = %d; the twin route is wrong", o.name(), role, twin, appCode)
				f = nil
				continue
			}
			v1Code := call(f, o, f.keys[role])
			if changed || wrote(o, appCode) || wrote(o, v1Code) {
				f = nil
			}
			if (appCode == http.StatusForbidden) != (v1Code == http.StatusForbidden) {
				t.Errorf("%s as %s: v1 = %d, app %s = %d — the gates differ", o.name(), role, v1Code, twin, appCode)
			}
		}
	}
}

// Each key has its own budget; a burst past it is refused with Retry-After,
// another key is unaffected, and a browser session is not limited.
func TestIntegrationV1_RateLimitPerKey(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "Limits")
	const burst = 40

	limited := 0
	for i := 0; i < burst+20; i++ {
		rec := serve(router, httpRequest(http.MethodGet, "/api/v1/openapi.json", f.keys["owner"]))
		if i < burst && rec.Code != http.StatusOK {
			t.Fatalf("call %d inside the burst = %d", i+1, rec.Code)
		}
		if rec.Code == http.StatusTooManyRequests {
			limited++
			if rec.Header().Get("Retry-After") == "" || errorCode(t, rec) != "rate_limited" {
				t.Fatalf("429 without Retry-After or code: %v %s", rec.Header(), rec.Body.String())
			}
		}
	}
	if limited == 0 {
		t.Fatal("no request was limited past the burst")
	}

	if rec := serve(router, httpRequest(http.MethodGet, "/api/v1/openapi.json", f.keys["admin"])); rec.Code != http.StatusOK {
		t.Fatalf("another key was throttled by the first: %d", rec.Code)
	}

	owner := f.users["owner"]
	for i := 0; i < burst+20; i++ {
		req := httpRequest(http.MethodGet, "/api/v1/openapi.json", "")
		req.Header.Set("Authorization", testutil.AuthHeaderWithRole(owner.ID, f.tenant.ID, "owner"))
		if rec := serve(router, req); rec.Code != http.StatusOK {
			t.Fatalf("browser session call %d = %d; sessions are not limited", i+1, rec.Code)
		}
	}
}
