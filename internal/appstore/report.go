package appstore

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/storeterms"
	"openloc/internal/trialcredit"
	"openloc/pkg/storeapi"
)

// previewOrganizations is how many organizations the report preview lists.
const previewOrganizations = 5

// The Store's report check refuses more installed extensions than this. The
// report sends the first ones.
const maxReportExtensions = 1000

// Report builds what this server sends the store, and nothing more: apart
// from the admin's email no user addresses, no email domains of users (a
// shared server sends each organization's own), no names of people or files,
// no translation content. Each organization whose feature
// use the server counts (always on a shared server, else while its own Send
// feature use setting is on) also carries its feature use, first steps and
// step counts, as counts and days. The usage day is reportDay(now).
// It lists every organization; fitRequest cuts them to the Store's limits.
func (s *Service) Report(ctx context.Context, company, adminEmail string, now time.Time) (storeapi.Report, error) {
	return s.report(ctx, company, adminEmail, now, nil)
}

// report builds the report. With only set, its organizations and extensions
// are those of that one organization; the counts and totals stay the
// server's.
func (s *Service) report(ctx context.Context, company, adminEmail string, now time.Time, only *int64) (storeapi.Report, error) {
	dayStart := reportDay(now)
	dayEnd := dayStart.AddDate(0, 0, 1)
	day := pgtype.Date{Time: dayStart, Valid: true}

	users, err := s.q.CountReportUsers(ctx, db.CountReportUsersParams{DayStart: ts(dayStart), DayEnd: ts(dayEnd)})
	if err != nil {
		return storeapi.Report{}, fmt.Errorf("count users: %w", err)
	}
	exts, err := s.q.ListInstalledExtensionsForReport(ctx, only)
	if err != nil {
		return storeapi.Report{}, fmt.Errorf("list integrations: %w", err)
	}
	orgRows, err := s.q.ListReportOrganizations(ctx, db.ListReportOrganizationsParams{DayStart: ts(dayStart), DayEnd: ts(dayEnd), Day: day})
	if err != nil {
		return storeapi.Report{}, fmt.Errorf("list organizations: %w", err)
	}
	words, err := s.q.GetReportServerWords(ctx, day)
	if err != nil {
		return storeapi.Report{}, fmt.Errorf("sum words: %w", err)
	}

	if len(exts) > maxReportExtensions {
		exts = exts[:maxReportExtensions]
	}
	out := make([]storeapi.ReportExtension, len(exts))
	for i, e := range exts {
		out[i] = storeapi.ReportExtension{ID: e.ExtID, Version: e.Version, Tier: e.Tier}
	}
	total := &storeapi.Usage{WordsExact: words.WordsExact, WordsFuzzy: words.WordsFuzzy,
		WordsRepetitions: words.WordsRepetitions, WordsNoMatch: words.WordsNoMatch, NewHumanWords: words.NewHumanWords,
		ProcessedWords: words.ProcessedWords, MTWords: words.MtWords, AIWords: words.AiWords,
		Users: users.Total, EmailDomains: users.Domains, StorageBytes: words.StorageBytes}
	lastDay := &storeapi.Usage{WordsExact: words.DayWordsExact, WordsFuzzy: words.DayWordsFuzzy,
		WordsRepetitions: words.DayWordsRepetitions, WordsNoMatch: words.DayWordsNoMatch, NewHumanWords: words.DayNewHumanWords,
		ProcessedWords: words.DayProcessedWords, MTWords: words.DayMtWords, AIWords: words.DayAiWords,
		Users: users.Added, EmailDomains: users.DomainsAdded}
	shared, err := s.shared(ctx)
	if err != nil {
		return storeapi.Report{}, err
	}
	orgs := make([]storeapi.ReportOrganization, len(orgRows))
	for i, r := range orgRows {
		orgs[i] = organization(ctx, r)
		if domain := ptr.Deref(r.Domain); shared && validEmailDomain(domain) {
			orgs[i].EmailDomain = domain
		}
		// The server's things are those of every listed organization, before
		// any cut.
		total.Memories += r.Memories
		total.MemoryEntries += r.MemoryEntries
		total.Projects += r.Projects
		total.Files += r.Files
		lastDay.Memories += r.MemoriesAdded
		lastDay.MemoryEntries += r.MemoryEntriesAdded
		lastDay.Projects += r.ProjectsAdded
		lastDay.Files += r.FilesAdded
	}
	if only != nil {
		own := strconv.FormatInt(*only, 10)
		orgs = slices.DeleteFunc(orgs, func(o storeapi.ReportOrganization) bool { return o.ID != own })
	}
	// Feature use is best effort: without it the report still renews the
	// key and brings the organizations' state.
	if err := s.addFeatureUse(ctx, orgs, dayStart); err != nil {
		logging.Error(ctx, err, "feature use left out of the Store report", "app-store-report-feature-use-failed")
	}
	return storeapi.Report{
		Company: cutText(company, storeapi.MaxReportText), AdminEmail: adminEmail,
		Version:    cutText(s.cfg.Revision, storeapi.MaxReportText),
		Extensions: out,
		UsageDay:   dayStart.Format(time.DateOnly), LastDay: lastDay, Total: total,
		OrganizationCount: int64(len(orgRows)), Organizations: orgs,
	}, nil
}

// validEmailDomain reports whether the Store takes domain: it refuses a whole
// report for one it does not.
func validEmailDomain(domain string) bool {
	return strings.Contains(domain, ".") && len(domain) <= storeapi.MaxReportText && !strings.ContainsAny(domain, "@ ")
}

// organization is one listed organization's part of the report.
func organization(ctx context.Context, r db.ListReportOrganizationsRow) storeapi.ReportOrganization {
	id := strconv.FormatInt(r.ID, 10)
	name := reportName(r.Name)
	if name == "" {
		name = id
	}
	o := storeapi.ReportOrganization{
		ID: id, Name: name,
		Total: &storeapi.Usage{WordsExact: r.WordsExact, WordsFuzzy: r.WordsFuzzy, WordsRepetitions: r.WordsRepetitions,
			WordsNoMatch: r.WordsNoMatch, NewHumanWords: r.NewHumanWords, ProcessedWords: r.ProcessedWords,
			MTWords: r.MtWords, AIWords: r.AiWords, Users: r.Users, EmailDomains: r.EmailDomains,
			Memories: r.Memories, MemoryEntries: r.MemoryEntries, Projects: r.Projects, Files: r.Files,
			StorageBytes: r.StorageBytes},
		LastDay: &storeapi.Usage{WordsExact: r.DayWordsExact, WordsFuzzy: r.DayWordsFuzzy, WordsRepetitions: r.DayWordsRepetitions,
			WordsNoMatch: r.DayWordsNoMatch, NewHumanWords: r.DayNewHumanWords, ProcessedWords: r.DayProcessedWords,
			MTWords: r.DayMtWords, AIWords: r.DayAiWords, Users: r.UsersAdded, EmailDomains: r.EmailDomainsAdded,
			Memories: r.MemoriesAdded, MemoryEntries: r.MemoryEntriesAdded, Projects: r.ProjectsAdded, Files: r.FilesAdded},
		AICreditSpentCents:            trialcredit.SpentCents(r.AiCreditAssistantSpentMicros + r.AiCreditTranslationSpentMicros),
		AICreditAssistantSpentCents:   trialcredit.SpentCents(r.AiCreditAssistantSpentMicros),
		AICreditTranslationSpentCents: trialcredit.SpentCents(r.AiCreditTranslationSpentMicros),
		AICreditOn:                    r.AiCreditOn,
		AICreditTranslationOn:         r.AiCreditTranslationOn,
	}
	if r.TestOf != nil {
		o.TestOf = strconv.FormatInt(*r.TestOf, 10)
	}
	if r.Papers != nil {
		// A tick that does not read is left out of the report, which goes
		// without it.
		papers, err := storeterms.AcceptedPapers(r.Papers, r.PapersAcceptedAt.Time)
		if err != nil {
			logging.Error(ctx, err, "hosted papers tick unreadable", "app-store-report-papers-unreadable", logging.TenantID(r.ID))
		}
		o.Papers = papers
	}
	return o
}

// ReportPreview is the report as the next daily one sends it. A platform
// admin sees its first few organizations and the server's extensions. Anyone
// else sees only their own organization (tenantID, when it is listed) and its
// installed extensions. Both see the
// server's counts and totals. Before a connection it names the admin who
// would connect. It writes nothing.
func (s *Service) ReportPreview(ctx context.Context, admin Admin, platformAdmin bool, tenantID int64) (storeapi.Report, error) {
	a, err := s.access(ctx, time.Now())
	if err != nil {
		return storeapi.Report{}, err
	}
	company, email := admin.Company, admin.Email
	if h := s.cfg.Hosted; h != nil {
		company, email = h.Company, h.AdminEmail
	}
	if a.conn != nil {
		company, email = a.conn.Company, a.conn.AdminEmail
	}
	if !platformAdmin {
		return s.report(ctx, company, email, time.Now(), &tenantID)
	}
	r, err := s.report(ctx, company, email, time.Now(), nil)
	if len(r.Organizations) > previewOrganizations {
		r.Organizations = r.Organizations[:previewOrganizations]
	}
	return r, err
}

// utcDay is the start of t's UTC day.
func utcDay(t time.Time) time.Time {
	y, m, d := t.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
