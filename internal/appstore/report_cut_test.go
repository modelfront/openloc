package appstore

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"openloc/internal/reporoot"
	"openloc/pkg/storeapi"
)

func orgsNamed(n int) []storeapi.ReportOrganization {
	out := make([]storeapi.ReportOrganization, n)
	for i := range out {
		id := strconv.Itoa(i + 1)
		out[i] = storeapi.ReportOrganization{ID: id, Name: "Organization " + id, Total: &storeapi.Usage{Users: int64(n - i)}}
	}
	return out
}

// The report keeps the first organizations (the most users) up to the count
// limit, then drops from the end until the request fits the byte limit. The
// real count stays.
func TestFitRequest_CutsToCountThenBytes(t *testing.T) {
	req := storeapi.HeartbeatRequest{InstanceID: "iid", Report: storeapi.Report{OrganizationCount: 10, Organizations: orgsNamed(10)}}

	got, err := fitRequest(req, 6, storeapi.MaxReportBytes)
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got.Report.Organizations); n != 6 || got.Report.Organizations[5].ID != "6" || got.Report.OrganizationCount != 10 {
		t.Fatalf("count cut: %d organizations, last %q, count %d; want the first 6 and count 10", n, got.Report.Organizations[n-1].ID, got.Report.OrganizationCount)
	}

	// A limit that holds the request with exactly the first 3.
	three := req
	three.Report.Organizations = req.Report.Organizations[:3]
	body, err := json.Marshal(three)
	if err != nil {
		t.Fatal(err)
	}
	got, err = fitRequest(req, 6, len(body))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(got.Report.Organizations); n != 3 || got.Report.Organizations[2].ID != "3" {
		t.Fatalf("byte cut kept %d organizations, want the first 3", n)
	}
	if b, _ := json.Marshal(got); len(b) > len(body) {
		t.Fatalf("request is %d bytes, over the limit %d", len(b), len(body))
	}
	if got.Report.OrganizationCount != 10 {
		t.Fatalf("organization_count = %d, want 10", got.Report.OrganizationCount)
	}
}

// A word that looks like an email address is cut to its domain; a long name
// is cut to the text limit on a rune boundary.
func TestReportName(t *testing.T) {
	for in, want := range map[string]string{
		"Team of jane@acme.example":    "Team of acme.example",
		"jane@acme.example":            "acme.example",
		"Acme @home":                   "Acme @home",
		"Acme user@localhost":          "Acme user@localhost",
		"  Acme   Translations  ":      "Acme Translations",
		strings.Repeat("é", 150) + "x": strings.Repeat("é", storeapi.MaxReportText/2),
	} {
		got := reportName(in)
		if got != want {
			t.Errorf("reportName(%q) = %q, want %q", in, got, want)
		}
		if len(got) > storeapi.MaxReportText || !utf8.ValidString(got) {
			t.Errorf("reportName(%q) = %q: over the limit or not UTF-8", in, got)
		}
	}
}

// The license notice reads the same in AGENTS.md, in the top comment of the
// files that hold the key check, and in LicenseNotice.
func TestLicenseNotice_SameEverywhere(t *testing.T) {
	collapse := func(s string) string {
		s = strings.ReplaceAll(s, "//", " ")
		return strings.Join(strings.Fields(s), " ")
	}
	for _, path := range []string{reporoot.Join("AGENTS.md"), "catalog.go", "access.go"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.HasSuffix(path, ".go") {
			// Only the comment above the package clause, not the constant.
			text, _, _ = strings.Cut(text, "\npackage ")
		}
		if !strings.Contains(collapse(text), LicenseNotice) {
			t.Errorf("%s does not carry the license notice %q", path, LicenseNotice)
		}
	}
}
