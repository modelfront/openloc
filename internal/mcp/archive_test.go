package mcp

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"openloc/internal/projectarchive"
)

// ArchiveUpload is embedded by value in archiveInput, as tool inputs embed
// UploadRef; its id field is promoted.
type ArchiveUpload struct {
	FileID *int64 `json:"file_id,omitempty"`
}

// ArchiveRef is embedded by pointer, so it may be nil.
type ArchiveRef struct {
	JobID int64 `json:"job_id"`
}

type archiveInput struct {
	Confirm
	ArchiveUpload
	*ArchiveRef
	ProjectID     int64   `json:"project_id"`
	JobIDs        []int64 `json:"job_ids"`
	TranslationID int64   `json:"translation_id,omitempty"`
	// Not ids that reach a project.
	UserID    int64   `json:"user_id"`
	TMID      int64   `json:"tm_id"`
	Name      string  `json:"name"`
	ValueIDs  []int64 `json:"label_value_ids"`
	ProjectNo int64   `json:"project"`
}

func TestArchiveTarget_ReadsEveryIDField(t *testing.T) {
	fields := archiveFieldsOf[archiveInput]("openloc_test_tool")
	fileID := int64(30)
	in := archiveInput{
		ArchiveUpload: ArchiveUpload{FileID: &fileID},
		ArchiveRef:    &ArchiveRef{JobID: 40},
		ProjectID:     10,
		JobIDs:        []int64{41, 42},
		TranslationID: 50,
		UserID:        90, TMID: 91, Name: "x", ValueIDs: []int64{92}, ProjectNo: 93,
	}
	got := archiveTarget(fields, in)
	want := projectarchive.Target{
		ProjectIDs:     []int64{10},
		FileIDs:        []int64{30},
		JobIDs:         []int64{40, 41, 42},
		TranslationIDs: []int64{50},
	}
	if !reflect.DeepEqual(sorted(got), sorted(want)) {
		t.Errorf("target = %+v, want %+v", got, want)
	}
}

// Unset ids name nothing: a zero int64, a nil *int64, a nil or empty slice,
// a nil embedded pointer and a zero id behind a set one.
func TestArchiveTarget_UnsetIDsNameNothing(t *testing.T) {
	fields := archiveFieldsOf[archiveInput]("openloc_test_tool")
	for name, in := range map[string]archiveInput{
		"zero value":        {},
		"empty slice":       {JobIDs: []int64{}},
		"only other fields": {UserID: 1, TMID: 2, Name: "x", ValueIDs: []int64{3}, ProjectNo: 4},
		"zero embedded id":  {ArchiveRef: &ArchiveRef{JobID: 0}},
	} {
		if got := archiveTarget(fields, in); !got.Empty() {
			t.Errorf("%s: target = %+v, want empty", name, got)
		}
	}
}

func TestArchiveFieldsOf_NoIDFields(t *testing.T) {
	type noIDs struct {
		UserID int64  `json:"user_id"`
		Name   string `json:"name"`
	}
	if got := archiveFieldsOf[noIDs]("openloc_test_tool"); len(got) != 0 {
		t.Errorf("fields = %d, want 0", len(got))
	}
	if got := archiveFieldsOf[map[string]any]("openloc_test_tool"); len(got) != 0 {
		t.Errorf("fields of a map = %d, want 0", len(got))
	}
}

// An id field of a type the check cannot read stops the server at
// registration, so no write tool skips the check silently.
func TestArchiveFieldsOf_PanicsOnUnreadableIDType(t *testing.T) {
	type stringProject struct {
		ProjectID string `json:"project_id"`
	}
	type int32File struct {
		FileID int32 `json:"file_id"`
	}
	type stringJobs struct {
		JobIDs []string `json:"job_ids"`
	}
	type pointerSliceTranslation struct {
		TranslationID *[]int64 `json:"translation_id,omitempty"`
	}
	for name, register := range map[string]func(){
		"project_id string":       func() { archiveFieldsOf[stringProject]("openloc_bad_tool") },
		"file_id int32":           func() { archiveFieldsOf[int32File]("openloc_bad_tool") },
		"job_ids []string":        func() { archiveFieldsOf[stringJobs]("openloc_bad_tool") },
		"translation_id *[]int64": func() { archiveFieldsOf[pointerSliceTranslation]("openloc_bad_tool") },
	} {
		msg := panicMessage(register)
		if !strings.Contains(msg, "openloc_bad_tool") {
			t.Errorf("%s: panic %q, want one naming the tool", name, msg)
		}
	}
}

func panicMessage(f func()) (msg string) {
	defer func() {
		if r := recover(); r != nil {
			msg, _ = r.(string)
		}
	}()
	f()
	return ""
}

// sorted orders each id list, so the comparison does not depend on field
// order.
func sorted(t projectarchive.Target) projectarchive.Target {
	for _, ids := range [][]int64{t.ProjectIDs, t.FileIDs, t.JobIDs, t.TranslationIDs} {
		slices.Sort(ids)
	}
	return t
}
