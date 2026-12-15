package mcp

import (
	"context"
	"errors"
	"fmt"

	"openloc/internal/auth"
)

// A vendor organization's member reaches the MCP server like any member, and
// gets the vendor tier of their role: only the tools that say a vendor org
// may call them. A tool that says nothing is closed, so a tool added later
// stays closed to vendor orgs until it opts in, as a route stays closed
// until it joins the vendor barrier (auth/vendororg.go).

// vendorAccess is how a vendor org's member may call a tool.
type vendorAccess int

const (
	// vendorNone: never. The tool is not on a vendor tier's list and is
	// refused at call time.
	vendorNone vendorAccess = iota
	// vendorOwn: in the vendor org itself, on the member's own claims (their
	// profile, notifications, docs, issues, appearance).
	vendorOwn
	// vendorActing: on the client's job. The input names the target
	// (vendorTargeted); the call runs as the client's linguist on the same
	// grant as the CAT editor (vendorwork.TargetGrant), checked per call.
	vendorActing
	// vendorOnly: a vendor org's own work (its queue, its view of the
	// client's projects), in the vendor org like vendorOwn. Listed on the
	// vendor tiers only and refused in any other org.
	vendorOnly
)

// vendorTargeted is the input of a vendorActing tool: what in the client's
// org the call reaches.
type vendorTargeted interface {
	vendorTarget() auth.VendorTarget
}

const (
	vendorNoEdits = "the organization you work for doesn't allow changes to its jobs through AI tools; " +
		"you can still read them"
	vendorRestricted = "vendor organizations can't use this tool"
	vendorOnlineOnly = "the organization you work for allows online work only: " +
		"open the task in the CAT editor; files can't be downloaded"
	vendorTaskRequired = "you can reach this only while you have an open task on it; " +
		"openloc_list_my_tasks lists yours"
)

// registers reports whether the tier lists the tool: on the customer tier
// only a customer tool, a manager tool only on a manager tier, a portal tool
// on no linguist tier, and on a vendor tier only a tool a vendor org may call.
func (t tier) registers(spec toolSpec) bool {
	if t.customer {
		return spec.customer
	}
	if (spec.requireManager || spec.requirePortalUser) && !t.manager {
		return false
	}
	if spec.vendor == vendorOnly {
		return t.vendor
	}
	return !t.vendor || spec.vendor != vendorNone
}

// mustTargetVendorWork stops the server from starting with a vendorActing
// tool whose input names no target: the grant would have nothing to check.
func mustTargetVendorWork[In any](spec toolSpec) {
	if spec.vendor != vendorActing {
		return
	}
	var in In
	if _, ok := any(in).(vendorTargeted); !ok {
		panic("mcp: vendor-acting tool " + spec.name + " has an input without vendorTarget")
	}
}

// vendorCall readies ctx for a tool call from a vendor org's member: the
// vendor org's own ctx for a vendorOwn tool, the client's linguist acting for
// the vendor for a vendorActing one, an errDenied refusal otherwise. Any
// other caller's ctx is returned as it is.
func (s *Server) vendorCall(ctx context.Context, spec toolSpec, in any) (context.Context, error) {
	v, ok := auth.VendorOrgFromContext(ctx)
	if !ok {
		if spec.vendor == vendorOnly {
			return ctx, fmt.Errorf("%w: only a vendor organization has this", errDenied)
		}
		return ctx, nil
	}
	switch spec.vendor {
	case vendorOwn, vendorOnly:
		return ctx, nil
	case vendorActing:
	default:
		return ctx, fmt.Errorf("%w: %s", errDenied, vendorRestricted)
	}
	if spec.download && v.OnlineOnly {
		return ctx, fmt.Errorf("%w: %s", errDenied, vendorOnlineOnly)
	}
	// The client's switch: with AI edits off, these channels only read its jobs.
	if spec.requireWrite && !v.AI.Edits {
		return ctx, fmt.Errorf("%w: %s", errDenied, vendorNoEdits)
	}
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok || claims.Impersonated || claims.Demo || s.deps.VendorGrant == nil {
		return ctx, fmt.Errorf("%w: %s", errDenied, vendorTaskRequired)
	}
	target, ok := in.(vendorTargeted)
	if !ok {
		return ctx, fmt.Errorf("vendor-acting tool %s has no target", spec.name)
	}
	grant, err := s.deps.VendorGrant(ctx, v.VendorTenantID, claims.UserID, target.vendorTarget(), spec.requireWrite)
	if errors.Is(err, auth.ErrNoVendorWork) {
		return ctx, fmt.Errorf("%w: %s", errDenied, vendorTaskRequired)
	}
	if err != nil {
		return ctx, err
	}
	return auth.ActAsVendor(ctx, grant)
}

// --- What each vendor-acting tool reaches -------------------------------------

func jobTarget(id int64) auth.VendorTarget { return auth.VendorTarget{JobIDs: []int64{id}} }

func translationTarget(id int64) auth.VendorTarget {
	return auth.VendorTarget{TranslationID: &id}
}

func fileTarget(id int64) auth.VendorTarget { return auth.VendorTarget{FileID: &id} }

func projectTarget(id int64) auth.VendorTarget { return auth.VendorTarget{ProjectID: &id} }

func (in GetJobIn) vendorTarget() auth.VendorTarget          { return jobTarget(in.JobID) }
func (in ListSegmentsIn) vendorTarget() auth.VendorTarget    { return jobTarget(in.JobID) }
func (in SegmentSourceIn) vendorTarget() auth.VendorTarget   { return jobTarget(in.JobID) }
func (in SaveDraftsBatchIn) vendorTarget() auth.VendorTarget { return jobTarget(in.JobID) }
func (in FindReplaceJobIn) vendorTarget() auth.VendorTarget  { return jobTarget(in.JobID) }
func (in ExportJobIn) vendorTarget() auth.VendorTarget       { return jobTarget(in.JobID) }
func (in AdvanceStepIn) vendorTarget() auth.VendorTarget     { return jobTarget(in.JobID) }
func (in RejectStepIn) vendorTarget() auth.VendorTarget      { return jobTarget(in.JobID) }

func (in TranslationRefIn) vendorTarget() auth.VendorTarget {
	return translationTarget(in.TranslationID)
}
func (in SaveDraftIn) vendorTarget() auth.VendorTarget { return translationTarget(in.TranslationID) }
func (in ConfirmTranslationIn) vendorTarget() auth.VendorTarget {
	return translationTarget(in.TranslationID)
}
func (in AddCommentIn) vendorTarget() auth.VendorTarget  { return translationTarget(in.TranslationID) }
func (in LockSegmentIn) vendorTarget() auth.VendorTarget { return translationTarget(in.TranslationID) }
func (in IgnoreQAFindingIn) vendorTarget() auth.VendorTarget {
	return translationTarget(in.TranslationID)
}
func (in ClearSegmentIn) vendorTarget() auth.VendorTarget { return translationTarget(in.TranslationID) }
func (in DeleteCommentIn) vendorTarget() auth.VendorTarget {
	return translationTarget(in.TranslationID)
}
func (in ResolveCommentIn) vendorTarget() auth.VendorTarget {
	return translationTarget(in.TranslationID)
}

func (in FileRef) vendorTarget() auth.VendorTarget      { return fileTarget(in.FileID) }
func (in ExportFileIn) vendorTarget() auth.VendorTarget { return fileTarget(in.FileID) }
func (in SearchTMIn) vendorTarget() auth.VendorTarget   { return projectTarget(in.ProjectID) }
func (in LookupTermIn) vendorTarget() auth.VendorTarget { return projectTarget(in.ProjectID) }
