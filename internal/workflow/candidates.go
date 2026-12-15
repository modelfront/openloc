package workflow

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/assignrank"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// maxCandidateTasks caps the tasks one candidates request judges.
const maxCandidateTasks = 200

// MemberCandidate is a member the assign pickers offer, whether they may
// take the tasks (or the step), and how well they fit the tasks.
type MemberCandidate struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role string `json:"role"`
	assignlimit.Verdict
	assignrank.Ranked
}

// VendorCandidate is a vendor org the assign pickers offer. Its reasons may
// hold notes ("nobody for en→de") that leave it qualified.
type VendorCandidate struct {
	ID            int64        `json:"id"`
	Name          string       `json:"name"`
	LanguagePairs []VendorPair `json:"language_pairs"`
	assignlimit.Verdict
}

// AssignCandidates is everyone a task may go to, with a verdict each.
type AssignCandidates struct {
	Members    []MemberCandidate `json:"members"`
	VendorOrgs []VendorCandidate `json:"vendor_orgs"`
}

// HandleAssignCandidates — GET /api/assign-candidates?task_ids=1,2 (up to
// 200 tasks of the org) or ?step_definition_id=N (a step's default, judged on
// the step limits alone): the org's members and vendor orgs, each with
// whether they may take every task and why not. Judged on tasks, the members
// come best match first. Customers take no tasks and are left out.
// Manager-level, like assigning.
func (h *Handler) HandleAssignCandidates(w http.ResponseWriter, r *http.Request) {
	ids, err := httputil.ParseIDList(r, "task_ids", maxCandidateTasks)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	var stepDefID int64
	if raw := r.URL.Query().Get("step_definition_id"); raw != "" {
		if _, err := fmt.Sscan(raw, &stepDefID); err != nil || stepDefID <= 0 {
			httputil.BadRequest(w, "step_definition_id must be a positive id")
			return
		}
	}
	if (len(ids) == 0) == (stepDefID == 0) {
		httputil.BadRequest(w, "give task_ids or step_definition_id")
		return
	}
	out, err := ListAssignCandidates(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), ids, stepDefID)
	if httputil.ServiceError(w, err, "list", "assign candidates") {
		return
	}
	httputil.Data(w, out)
}

// ListAssignCandidates judges the org's members and vendor orgs on the tasks
// taskIDs, or on the step definition stepDefID when there are none.
// pgx.ErrNoRows when a task or the step is not the org's.
func ListAssignCandidates(ctx context.Context, q db.Querier, tenantID int64, taskIDs []int64, stepDefID int64) (AssignCandidates, error) {
	taskIDs, _ = httputil.DistinctIDs(taskIDs, maxCandidateTasks)
	var tasks []assignlimit.Task
	var step db.StepDefinition
	if len(taskIDs) > 0 {
		var err error
		if tasks, err = assignlimit.LoadTasks(ctx, q, tenantID, taskIDs); err != nil {
			return AssignCandidates{}, err
		}
		if len(tasks) != len(taskIDs) {
			return AssignCandidates{}, pgx.ErrNoRows
		}
	} else {
		var err error
		if step, err = q.GetStepDefinition(ctx, db.GetStepDefinitionParams{ID: stepDefID, TenantID: tenantID}); err != nil {
			return AssignCandidates{}, err
		}
	}
	judge := func(s assignlimit.Subject) assignlimit.Verdict {
		if tasks != nil {
			return assignlimit.Judge(s, tasks)
		}
		v := assignlimit.Verdict{Qualified: true, Reasons: []assignlimit.Reason{}}
		if reason, ok := s.StepReason(&step.ID, step.Name); !ok {
			v = assignlimit.Verdict{Reasons: []assignlimit.Reason{reason}}
		}
		return v
	}

	all, err := q.ListMembersByTenant(ctx, db.ListMembersByTenantParams{TenantID: tenantID})
	if err != nil {
		return AssignCandidates{}, fmt.Errorf("list members: %w", err)
	}
	// A disabled member gets no work (CheckAssignee refuses them), and a
	// customer takes no task (assignlimit refuses them).
	members := make([]db.ListMembersByTenantRow, 0, len(all))
	for _, m := range all {
		if !m.Disabled && auth.NormalizeRole(m.Role) != auth.RoleCustomer {
			members = append(members, m)
		}
	}
	vendors, err := ListAssignableVendors(ctx, q, tenantID)
	if err != nil {
		return AssignCandidates{}, err
	}
	memberIDs := make([]int64, len(members))
	for i, m := range members {
		memberIDs[i] = m.ID
	}
	vendorIDs := make([]int64, len(vendors))
	for i, v := range vendors {
		vendorIDs[i] = v.ID
	}
	// A step's default is judged on the step lists alone: no pairs to read,
	// and nothing to rank on.
	pairs := map[int64][]assignlimit.Pair{}
	var activeJobs map[int64]int
	if tasks != nil {
		var err error
		if pairs, err = assignlimit.PairsOf(ctx, q, tenantID, memberIDs); err != nil {
			return AssignCandidates{}, err
		}
		if activeJobs, err = assignrank.ActiveJobs(ctx, q, tenantID, nil, memberIDs); err != nil {
			return AssignCandidates{}, err
		}
	}
	limits, err := assignlimit.LoadLimits(ctx, q, tenantID, memberIDs, tenantID, vendorIDs)
	if err != nil {
		return AssignCandidates{}, err
	}

	out := AssignCandidates{Members: make([]MemberCandidate, len(members)), VendorOrgs: make([]VendorCandidate, len(vendors))}
	for i, m := range members {
		role := auth.NormalizeRole(m.Role)
		s := assignlimit.NewPerson(m.Name, role, pairs[m.ID], limits.User(m.ID))
		out.Members[i] = MemberCandidate{ID: m.ID, Name: m.Name, Role: role, Verdict: judge(s)}
		if tasks != nil {
			out.Members[i].Ranked = assignrank.Rank(s, role, tasks, activeJobs[m.ID])
		}
	}
	if tasks != nil {
		assignrank.Sort(assignrank.BestMatch, out.Members, func(m MemberCandidate) assignrank.Entry { return m.Entry(m.Name, m.Qualified) })
	}
	for i, v := range vendors {
		verdict := judge(assignlimit.NewVendor(v.Name, limits.Vendor(v.ID)))
		vp := make([]assignlimit.Pair, len(v.LanguagePairs))
		for k, p := range v.LanguagePairs {
			vp[k] = assignlimit.Pair{Source: p.SourceLang, Target: p.TargetLang}
		}
		verdict.Reasons = append(verdict.Reasons, assignlimit.NobodyFor(vp, tasks)...)
		out.VendorOrgs[i] = VendorCandidate{ID: v.ID, Name: v.Name, LanguagePairs: v.LanguagePairs, Verdict: verdict}
	}
	return out, nil
}
