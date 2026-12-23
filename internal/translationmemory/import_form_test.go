package translationmemory_test

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"openloc/internal/translationmemory"
)

func formRequest(query string, parts ...string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/import"+query, strings.NewReader(strings.Join(parts, "")+"--x--\r\n"))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	return r
}

func fieldPart(name, value string) string {
	return fmt.Sprintf("--x\r\nContent-Disposition: form-data; name=%q\r\n\r\n%s\r\n", name, value)
}

// longParts are n empty parts, each with a long name of its own.
func longParts(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString(fieldPart(fmt.Sprintf("%s%d", strings.Repeat("n", 1000), i), ""))
	}
	return b.String()
}

// A form keeps the first value of each field the import knows. Other fields
// are ignored and take no memory.
func TestReadImportForm_KeepsOnlyTheKnownFields(t *testing.T) {
	fields, err := translationmemory.ReadImportFields(formRequest("?units=all&other=1",
		longParts(900), fieldPart("units", "confirmed"), fieldPart("on_conflict", "both"), fieldPart("on_conflict", "newest"), fieldPart("surprise", "x")))
	if err != nil {
		t.Fatal(err)
	}
	if want := (url.Values{"units": {"all"}, "on_conflict": {"both"}}); !maps.EqualFunc(fields, want, slices.Equal[[]string]) {
		t.Errorf("the form holds %d fields, want %v", len(fields), want)
	}
}

func TestReadImportForm_RefusesTooManyParts(t *testing.T) {
	if _, err := translationmemory.ReadImportFields(formRequest("", longParts(1000))); err != nil {
		t.Errorf("1000 parts = %v, want them read", err)
	}
	if _, err := translationmemory.ReadImportFields(formRequest("", longParts(1001))); !errors.Is(err, translationmemory.ErrBadImportForm) {
		t.Errorf("1001 parts = %v, want a bad form", err)
	}
}
