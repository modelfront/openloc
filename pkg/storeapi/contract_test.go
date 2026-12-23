package storeapi

import (
	"encoding/json"
	"flag"
	"os"
	"testing"
	"time"
)

var update = flag.Bool("update", false, "rewrite testdata/contract.json")

// The integrations store (its own repository) keeps a copy of this package. Both copies
// pin the same wire format in testdata/contract.json, an identical file in
// both repositories: a change to the API changes it in both, or one side's
// test fails.
func TestContract(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	// Every optional field set, so each wire name is pinned.
	access := &Access{State: StateTrial, Reason: "reason", Since: &at, LicenseEndsAt: &at, AccessEndsAt: &at,
		Limits: &Limits{Period: LimitsPerYear, ProcessedWords: 1, NewHumanWords: 1, StorageBytes: 1, ProcessedWordsPerDayOver: 1}}
	usage := &Usage{WordsExact: 1, WordsFuzzy: 1, WordsRepetitions: 1, WordsNoMatch: 1, NewHumanWords: 1, ProcessedWords: 1,
		MTWords: 1, AIWords: 1, Users: 1, EmailDomains: 1, Memories: 1, MemoryEntries: 1, Projects: 1, Files: 1, StorageBytes: 1}
	one := int64(1)
	orgAccess := OrganizationAccess{Access: *access, DeleteAt: &at, AICreditCents: 1, AICreditTranslationCents: &one}
	accepted := []AcceptedPaper{{ID: PaperStoreTerms, Version: "2026-11-27", AcceptedAt: at}}
	snapshot := map[string]any{
		"paths": []string{PathConnect, PathExchange, PathHeartbeat, PathSignup, PathCatalog, DownloadPath("acme qe", "1.0.0"),
			PathPreinstalled, PreinstalledDownloadPath("acme qe", "1.0.0"), PathTerms, PathSyncRequest, PathDisconnect, IconPath("acme qe", "1.0.0"), LatestIconPath("acme qe"), ListingPath("acme qe"), PathOrganizationsDeleted, PathFindOrganization},
		"connect_query":      []string{QueryEmail},
		"statuses":           []string{StatusConnected, StatusSales, StatusCancelled},
		"plans":              []string{PlanOwnContent, PlanHosted, PlanTrial, PlanTeam, PlanBusiness, PlanEnterprise},
		"states":             []string{StateTrial, StateActive, StateExpired, StateRevoked},
		"papers":             []string{PaperStoreTerms, PaperHostedTerms, PaperHostedDPA, PaperStorePrivacy, PaperHostedPrivacy},
		"limits":             map[string]int{"report_organizations": MaxReportOrganizations, "report_bytes": MaxReportBytes, "report_text": MaxReportText},
		"errors":             []string{ErrInvalidCode, ErrUnknown, ErrRevoked, ErrInvalidReport, ErrKeyExpired, ErrKeyInvalid, ErrExpired, ErrSecondServer, ErrTrialUsed, ErrNotShared, ErrBlocked, ErrHosted},
		"key_lifetime_hours": KeyLifetime.Hours(),
		"code_challenge":     CodeChallenge("verifier-0123456789-0123456789-0123456789"),
		"exchange":           ExchangeRequest{},
		"disconnect":         DisconnectRequest{},
		"credentials":        Credentials{KeyExpiresAt: at, Access: access},
		"heartbeat_request": HeartbeatRequest{Report: Report{
			Extensions: []ReportExtension{{}}, UsageDay: "2026-01-01", LastDay: usage, Total: usage, OrganizationCount: 1,
			Organizations: []ReportOrganization{{EmailDomain: "acme.example", LastDay: usage, Total: usage, TestOf: "1", Papers: accepted, AICreditSpentCents: 1,
				AICreditAssistantSpentCents: 1, AICreditTranslationSpentCents: 1, AICreditOn: true, AICreditTranslationOn: true,
				FeatureUses: map[string]int64{"editor": 1}, ActiveUsers: 1,
				FirstSteps:   &FirstSteps{Project: "2026-01-01", File: "2026-01-01", ConfirmedSegment: "2026-01-01", AIKey: "2026-01-01", Invite: "2026-01-01"},
				StepsLastDay: &StepCounts{ConfirmedSegments: 1, AIKeys: 1, Invites: 1}, StepsTotal: &StepCounts{ConfirmedSegments: 1, AIKeys: 1, Invites: 1}}},
		}},
		"heartbeat_response": HeartbeatResponse{Access: access, Organizations: []OrganizationAccess{orgAccess}, Preinstalled: []Preinstalled{{}}, Shared: true,
			TrialsWaiting: []string{"1"}, OrganizationRecords: []string{"1"}, Papers: []Paper{{ID: PaperHostedTerms, Name: "Hosted Terms", URL: "https://store.example.com/hosted-terms", Version: "2026-12-11", Accept: true}}},
		"signup":                SignupRequest{TermsAccepted: true, Waiting: true, Papers: accepted},
		"organization":          orgAccess,
		"organizations_deleted": OrganizationsDeletedRequest{Organizations: []string{"1"}},
		"find_organization":     FindOrganizationRequest{},
		"found_organization":    FindOrganizationResponse{ServerHosts: []string{"app.example.com"}},
		"preinstalled":          PreinstalledList{Integrations: []Preinstalled{{SDKLevel: 1}}},
		"terms":                 Terms{},
		"error":                 Error{Access: access},
		"catalog": Catalog{Apps: []CatalogApp{{
			SourceReviewed: true, Preinstalled: true, SDKLevel: 1, IconURL: "/icons/acme-qe/1.0.0", PricingNote: "Free", Homepage: "https://example.com",
			SupportEmail: "support@example.com", SourceURL: "https://example.com/src",
		}}},
	}
	got, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.WriteFile("testdata/contract.json", got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("the store API changed; change it in the store repository too, then run go test -update and copy testdata/contract.json there.\ngot:\n%s", got)
	}
}
