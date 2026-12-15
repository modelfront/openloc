package vendorwork

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// The ids a vendor-work route names, by route family. The rules in
// auth/vendorwork.go decide which routes may go on at all; these only read
// what each one is about.
var (
	jobPath         = regexp.MustCompile(`^/api/jobs/(\d+)(/|$)`)
	projectEditPath = regexp.MustCompile(`^/api/projects/(\d+)/editor/`)
	filePath        = regexp.MustCompile(`^/api/files/(\d+)/`)
	translationPath = regexp.MustCompile(`^/api/translations/(\d+)/`)
	lookupPath      = regexp.MustCompile(`^/api/(terminology/lookup|tms/concordance)$`)
)

// maxIDList bounds an id list: the jobs one multi-file request names, the
// tasks of one assignment (a page of the Tasks list holds at most 200).
const maxIDList = 200

// NewGrant is the resolver auth.Middleware runs for a vendor member's editor
// request: the request may go on, as a linguist of the vendor's client, when
// the member holds an open task of every job it reaches for their vendor (a
// write: the job's current step). The vendor's admins and project managers
// need only the vendor to hold one. Anything else is auth.ErrNoVendorWork.
func NewGrant(q db.Querier) auth.VendorWorkResolver {
	grant := TargetGrant(q)
	return func(ctx context.Context, vendorID, userID int64, r *http.Request) (auth.ActingVendor, error) {
		t, ok := requestTarget(r)
		if !ok {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		return grant(ctx, vendorID, userID, t, r.Method != http.MethodGet && r.Method != http.MethodHead)
	}
}

// TargetGrant is the grant for one piece of vendor work, by what it reaches:
// the editor's requests (NewGrant) and the MCP tools a vendor member calls
// both ask it. The member holds an open task of every job of t.JobIDs (any
// one job of the file, translation or project) for their vendor, in the
// client's live project; a write needs that task to be the job's current
// step. The vendor's admins and project managers need only the vendor to
// hold the task.
func TargetGrant(q db.Querier) auth.VendorTargetGrant {
	return func(ctx context.Context, vendorID, userID int64, t auth.VendorTarget, write bool) (auth.ActingVendor, error) {
		vendor, err := q.GetTenant(ctx, vendorID)
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		if err != nil {
			return auth.ActingVendor{}, fmt.Errorf("get vendor org: %w", err)
		}
		if vendor.Kind != auth.TenantKindVendor || vendor.ClientTenantID == nil {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		member, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: vendorID})
		if errors.Is(err, pgx.ErrNoRows) {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		if err != nil {
			return auth.ActingVendor{}, fmt.Errorf("get vendor membership: %w", err)
		}
		manager := auth.IsManagerRole(member.Role)
		params := db.CountVendorGrantJobsParams{
			VendorTenantID: &vendorID, UserID: &userID, ClientTenantID: *vendor.ClientTenantID,
			Write: write, Manager: manager,
			ProjectID: t.ProjectID, FileID: t.FileID, TranslationID: t.TranslationID,
		}
		want := 0
		if len(t.JobIDs) > 0 {
			ids, ok := httputil.DistinctIDs(t.JobIDs, maxIDList)
			if !ok {
				return auth.ActingVendor{}, auth.ErrNoVendorWork
			}
			params.JobIds, want = ids, len(ids)
		} else if !t.AnyTask && t.ProjectID == nil && t.FileID == nil && t.TranslationID == nil {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		n, err := q.CountVendorGrantJobs(ctx, params)
		if err != nil {
			return auth.ActingVendor{}, fmt.Errorf("check vendor task: %w", err)
		}
		if n == 0 || (want > 0 && int(n) != want) {
			return auth.ActingVendor{}, auth.ErrNoVendorWork
		}
		return auth.ActingVendor{
			VendorTenantID: vendorID, ClientTenantID: *vendor.ClientTenantID, VendorName: vendor.Name,
			Manager: manager, Write: write,
			ClientComments: manager || vendor.LinguistCommentsAllowed,
		}, nil
	}
}

// requestTarget reads what an editor request reaches from its path; ok is
// false when it names nothing the member could hold.
func requestTarget(r *http.Request) (t auth.VendorTarget, ok bool) {
	path := r.URL.RawPath
	if path == "" {
		path = r.URL.Path
	}
	if m := jobPath.FindStringSubmatch(path); m != nil {
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return auth.VendorTarget{JobIDs: []int64{id}}, true
	}
	if m := projectEditPath.FindStringSubmatch(path); m != nil {
		pid, _ := strconv.ParseInt(m[1], 10, 64)
		ids, ok := parseIDList(r.URL.Query().Get("jobs"))
		if !ok {
			return t, false
		}
		return auth.VendorTarget{ProjectID: &pid, JobIDs: ids}, true
	}
	if m := filePath.FindStringSubmatch(path); m != nil {
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return auth.VendorTarget{FileID: &id}, true
	}
	if m := translationPath.FindStringSubmatch(path); m != nil {
		id, _ := strconv.ParseInt(m[1], 10, 64)
		return auth.VendorTarget{TranslationID: &id}, true
	}
	if lookupPath.MatchString(path) {
		pid, err := strconv.ParseInt(r.URL.Query().Get("project_id"), 10, 64)
		if err != nil || pid <= 0 {
			return t, false
		}
		return auth.VendorTarget{ProjectID: &pid}, true
	}
	// The spell check of the editor: any open task will do; with a job_id
	// in its body, the handler's own linguist gate checks that job.
	if path == "/api/spellcheck" {
		return auth.VendorTarget{AnyTask: true}, true
	}
	return t, false
}

// parseIDList reads a list of ids such as the multi-file editor's ?jobs=1,2,3:
// 1 to 200 distinct ids.
func parseIDList(raw string) ([]int64, bool) {
	if raw == "" {
		return nil, false
	}
	var parsed []int64
	for _, part := range strings.Split(raw, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil || id <= 0 {
			return nil, false
		}
		parsed = append(parsed, id)
	}
	return httputil.DistinctIDs(parsed, maxIDList)
}
