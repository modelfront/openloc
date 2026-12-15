package assignlimit

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Value is one entry of a limit: a step definition or a Domain value.
type Value struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// View is an owner's limits as the lists show them: an empty list means any.
type View struct {
	Steps   []Value `json:"steps"`
	Domains []Value `json:"domains"`
}

// Lists is one owner's live limits.
type Lists struct {
	view           View
	steps, domains list
}

// View is the lists as the API shows them.
func (l Lists) View() View {
	v := l.view
	if v.Steps == nil {
		v.Steps = []Value{}
	}
	if v.Domains == nil {
		v.Domains = []Value{}
	}
	return v
}

func (l *Lists) add(kind string, v Value) {
	switch kind {
	case "step":
		if l.steps == nil {
			l.steps = list{}
		}
		l.steps[v.ID] = true
		l.view.Steps = append(l.view.Steps, v)
	case "domain":
		if l.domains == nil {
			l.domains = list{}
		}
		l.domains[v.ID] = true
		l.view.Domains = append(l.view.Domains, v)
	}
}

// Limits holds the live lists of several people of one org and several
// vendor orgs of one client.
type Limits struct {
	users, vendors map[int64]*Lists
}

// User is a person's lists; empty (any) when they have none.
func (l Limits) User(id int64) Lists { return deref(l.users[id]) }

// Vendor is a vendor org's lists; empty (any) when it has none.
func (l Limits) Vendor(id int64) Lists { return deref(l.vendors[id]) }

func deref(l *Lists) Lists {
	if l == nil {
		return Lists{}
	}
	return *l
}

// LoadLimits reads, in one query, the lists of the people userIDs of
// userTenantID and of the vendor orgs vendorIDs of clientTenantID.
func LoadLimits(ctx context.Context, q db.Querier, userTenantID int64, userIDs []int64, clientTenantID int64, vendorIDs []int64) (Limits, error) {
	out := Limits{users: map[int64]*Lists{}, vendors: map[int64]*Lists{}}
	if len(userIDs) == 0 && len(vendorIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListAssigneeLimits(ctx, db.ListAssigneeLimitsParams{
		UserTenantID: userTenantID, UserIds: nonNil(userIDs), ClientTenantID: clientTenantID, VendorIds: nonNil(vendorIDs),
	})
	if err != nil {
		return out, fmt.Errorf("list assignee limits: %w", err)
	}
	for _, r := range rows {
		owners, id := out.users, r.UserID
		if r.VendorTenantID != nil {
			owners, id = out.vendors, r.VendorTenantID
		}
		if id == nil {
			continue
		}
		l := owners[*id]
		if l == nil {
			l = &Lists{}
			owners[*id] = l
		}
		l.add(r.Kind, Value{ID: r.ValueID, Name: r.Name})
	}
	return out, nil
}

func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{}
	}
	return ids
}

// NewPerson is a person's subject: their role, their pairs and every list
// they must pass: their own first, then their vendor org's for a vendor
// member.
func NewPerson(name, role string, pairs []Pair, lists ...Lists) Subject {
	s := Subject{Name: name, person: true, exempt: exemptRoles[role], customer: customerRoles[role], pairs: pairs}
	if len(lists) > 0 {
		s.ownDomains = lists[0].domains
	}
	for _, l := range lists {
		s.steps = append(s.steps, l.steps)
		s.domains = append(s.domains, l.domains)
	}
	return s
}

// NewVendor is a vendor org's subject: its steps and domains, no pair rule.
func NewVendor(name string, l Lists) Subject {
	return Subject{Name: name, steps: []list{l.steps}, domains: []list{l.domains}}
}

// LoadSubject reads the target's limits for tasks of tenantID.
func LoadSubject(ctx context.Context, q db.Querier, tenantID int64, to Target) (Subject, error) {
	if to.UserID == 0 {
		t, err := q.GetTenant(ctx, to.VendorID)
		if err != nil {
			return Subject{}, fmt.Errorf("get vendor org: %w", err)
		}
		lim, err := LoadLimits(ctx, q, tenantID, nil, tenantID, []int64{to.VendorID})
		if err != nil {
			return Subject{}, err
		}
		return NewVendor(t.Name, lim.Vendor(to.VendorID)), nil
	}
	org := tenantID
	var vendors []int64
	if to.VendorID != 0 {
		org, vendors = to.VendorID, []int64{to.VendorID}
	}
	p, err := q.GetLimitPerson(ctx, db.GetLimitPersonParams{UserID: to.UserID, TenantID: org})
	if err != nil {
		return Subject{}, fmt.Errorf("get assignee: %w", err)
	}
	rows, err := q.ListUserLanguagePairs(ctx, db.ListUserLanguagePairsParams{UserID: to.UserID, TenantID: org})
	if err != nil {
		return Subject{}, fmt.Errorf("list language pairs: %w", err)
	}
	pairs := make([]Pair, len(rows))
	for i, r := range rows {
		pairs[i] = Pair{r.SourceLang, r.TargetLang}
	}
	lim, err := LoadLimits(ctx, q, org, []int64{to.UserID}, tenantID, vendors)
	if err != nil {
		return Subject{}, err
	}
	lists := []Lists{lim.User(to.UserID)}
	if to.VendorID != 0 {
		lists = append(lists, lim.Vendor(to.VendorID))
	}
	return NewPerson(p.Name, p.Role, pairs, lists...), nil
}

// LoadTasks reads what the limits look at for the tasks ids of tenantID's
// projects, in one query; a task of another org is left out.
func LoadTasks(ctx context.Context, q db.Querier, tenantID int64, ids []int64) ([]Task, error) {
	rows, err := q.ListLimitTasks(ctx, db.ListLimitTasksParams{Ids: nonNil(ids), TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list tasks for limits: %w", err)
	}
	out := make([]Task, len(rows))
	for i, r := range rows {
		out[i] = Task{ID: r.ID, Source: r.SourceLanguage, Target: r.TargetLanguage, StepName: r.StepName, ProjectName: r.ProjectName,
			StepDefinitionID: r.StepDefinitionID, DomainID: r.DomainValueID, DomainName: r.DomainValue}
	}
	return out, nil
}

// DraftKey is a task not written yet: a job and a workflow step.
type DraftKey struct{ JobID, StepID int64 }

// LoadDrafts reads what the limits look at for the tasks each of jobIDs
// would get for each of stepIDs, in one query.
func LoadDrafts(ctx context.Context, q db.Querier, tenantID int64, jobIDs, stepIDs []int64) (map[DraftKey]Task, error) {
	out := map[DraftKey]Task{}
	if len(jobIDs) == 0 || len(stepIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListLimitDrafts(ctx, db.ListLimitDraftsParams{JobIds: jobIDs, StepIds: stepIDs, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list draft tasks for limits: %w", err)
	}
	for _, r := range rows {
		out[DraftKey{r.JobID, r.WorkflowStepID}] = Task{Source: r.SourceLanguage, Target: r.TargetLanguage, StepName: r.StepName,
			ProjectName: r.ProjectName, StepDefinitionID: r.StepDefinitionID, DomainID: r.DomainValueID, DomainName: r.DomainValue}
	}
	return out, nil
}

// Check is, for each of the tasks taskIDs of tenantID that the target may not
// take, the reasons. Tasks of another org are left out; the caller checked
// them. Four queries whatever the number of tasks.
func Check(ctx context.Context, q db.Querier, tenantID int64, to Target, taskIDs []int64) ([]Refusal, error) {
	_, refused, err := check(ctx, q, tenantID, to, taskIDs)
	return refused, err
}

func check(ctx context.Context, q db.Querier, tenantID int64, to Target, taskIDs []int64) (Subject, []Refusal, error) {
	if len(taskIDs) == 0 {
		return Subject{}, nil, nil
	}
	s, err := LoadSubject(ctx, q, tenantID, to)
	if err != nil {
		return s, nil, err
	}
	tasks, err := LoadTasks(ctx, q, tenantID, taskIDs)
	if err != nil {
		return s, nil, err
	}
	var out []Refusal
	for _, t := range tasks {
		if r := s.Reasons(t); len(r) > 0 {
			out = append(out, Refusal{Task: t, Reasons: r})
		}
	}
	return s, out, nil
}

// Enforce refuses, as a client error, an assignment of the tasks taskIDs to
// the target when its limits refuse any one of them: one refused task
// refuses the whole request. Run it in the assignment's transaction, after
// the membership or vendor check.
func Enforce(ctx context.Context, q db.Querier, tenantID int64, to Target, taskIDs []int64) error {
	s, refused, err := check(ctx, q, tenantID, to, taskIDs)
	if err != nil {
		return err
	}
	if len(refused) > 0 {
		return httputil.NewClientError(refused[0].Message(s.Name))
	}
	return nil
}

// Refused is the set of the tasks taskIDs the target may not take: where a
// default is applied, those are skipped and stay with nobody.
func Refused(ctx context.Context, q db.Querier, tenantID int64, to Target, taskIDs []int64) (map[int64]bool, error) {
	_, refused, err := check(ctx, q, tenantID, to, taskIDs)
	if err != nil {
		return nil, err
	}
	out := make(map[int64]bool, len(refused))
	for _, r := range refused {
		out[r.Task.ID] = true
	}
	return out, nil
}

// CheckStep refuses, as a client error, a target as a step's default when
// its step lists refuse the step definition stepDefID (nil: the step has
// none). Pairs and domains are per job, so they are checked when the default
// is applied.
func CheckStep(ctx context.Context, q db.Querier, tenantID int64, to Target, stepDefID *int64, stepName string) error {
	s, err := LoadSubject(ctx, q, tenantID, to)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if r, ok := s.StepReason(stepDefID, stepName); !ok {
		return httputil.NewClientError(s.Name + " may not take " + stepName + ": " + r.Text + ".")
	}
	return nil
}

// PairsOf reads the language pairs of the people userIDs of tenantID, in one
// query.
func PairsOf(ctx context.Context, q db.Querier, tenantID int64, userIDs []int64) (map[int64][]Pair, error) {
	out := map[int64][]Pair{}
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := q.ListLanguagePairsForMembers(ctx, db.ListLanguagePairsForMembersParams{TenantID: tenantID, UserIds: userIDs})
	if err != nil {
		return nil, fmt.Errorf("list language pairs: %w", err)
	}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], Pair{r.SourceLang, r.TargetLang})
	}
	return out, nil
}

// Verdict is what a picker shows for one candidate: whether they may take
// every one of the tasks, and each distinct reason (notes included).
type Verdict struct {
	Qualified bool     `json:"qualified"`
	Reasons   []Reason `json:"reasons"`
}

// Judge is the subject's verdict on every one of tasks: all or nothing, like
// the assignment itself.
func Judge(s Subject, tasks []Task) Verdict {
	v := Verdict{Qualified: true, Reasons: []Reason{}}
	seen := map[string]bool{}
	for _, t := range tasks {
		for _, r := range s.Reasons(t) {
			v.Qualified = false
			if !seen[r.Text] {
				seen[r.Text] = true
				v.Reasons = append(v.Reasons, r)
			}
		}
	}
	return v
}

// CoversAll reports whether the subject has every task's pair, whatever their
// role: the picker marks an exempt manager without them "other pair".
func (s Subject) CoversAll(tasks []Task) bool { return s.PairMatchAll(tasks).Covers() }

// NobodyFor notes each pair of tasks none of pairs covers (base languages):
// on a vendor org, "nobody for en→de". A note, never a refusal.
func NobodyFor(pairs []Pair, tasks []Task) []Reason {
	s := Subject{pairs: pairs}
	var out []Reason
	seen := map[string]bool{}
	for _, t := range tasks {
		text := "nobody for " + PairText(t)
		if !seen[text] && !s.CoversPair(t) {
			seen[text] = true
			out = append(out, Reason{CodeNobodyForPair, text})
		}
	}
	return out
}
