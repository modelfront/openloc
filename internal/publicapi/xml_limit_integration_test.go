package publicapi_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

const limitStrings = `<strings>
  <string id="save" maxlen="30">Save the file. Then close it.</string>
  <string id="cancel">Cancel. Or go back.</string>
</strings>`

// The customer API uploads a generic XML file with a character limit like the
// app does: an element with a limit is one segment, and the file carries the
// answer.
func TestIntegrationV1_UploadXMLWithLimit(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "XMLLimitV1")
	key := f.key(t, "owner")

	rec := f.client.do(http.MethodPost, "/api/v1/projects", map[string]any{
		"name": "Strings", "source_language": "en", "target_languages": []string{"fr"},
		"workflow_id": f.ids["workflowID"],
	}, key)
	wantStatus(t, rec, http.StatusCreated)
	p := testutil.DecodeData[publicapi.Project](t, rec)
	path := fmt.Sprintf("/api/v1/projects/%d/files", p.ID)

	// Without an answer both strings are split by sentence, and the file
	// carries no answer.
	rec = f.client.upload(path, "plain.xml", limitStrings, key)
	wantStatus(t, rec, http.StatusCreated)
	plain := testutil.DecodeData[publicapi.File](t, rec)
	if plain.SegmentCount != 4 {
		t.Errorf("segment_count without a limit = %d, want 4", plain.SegmentCount)
	}
	if string(plain.XMLLimit) != "null" && len(plain.XMLLimit) != 0 {
		t.Errorf("xml_limit without an answer = %s, want null", plain.XMLLimit)
	}

	answer := `{"kind":"attribute","name":"maxlen"}`
	rec = f.client.uploadWith(path, "limited.xml", []byte(limitStrings), map[string]string{"xml_limit": answer}, key)
	wantStatus(t, rec, http.StatusCreated)
	got := testutil.DecodeData[publicapi.File](t, rec)
	if got.SegmentCount != 3 {
		t.Errorf("segment_count = %d, want 3 (the string with a limit is one segment)", got.SegmentCount)
	}
	if string(got.XMLLimit) != answer {
		t.Errorf("xml_limit = %s, want %s", got.XMLLimit, answer)
	}

	// A limit that is neither an attribute nor a tag is refused.
	rec = f.client.uploadWith(path, "bad.xml", []byte(limitStrings), map[string]string{"xml_limit": `{"kind":"xpath","name":"//string/@maxlen"}`}, key)
	wantStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "in an attribute or in a tag") {
		t.Errorf("body = %s, want the kind refusal", rec.Body.String())
	}
}
