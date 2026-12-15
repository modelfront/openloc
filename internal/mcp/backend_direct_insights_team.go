package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/invite"
	"openloc/internal/notification"
	"openloc/internal/userpair"
)

// --- Me ---------------------------------------------------------------------

func (b *directBackend) GetMe(ctx context.Context, _ GetMeIn) (MeProfile, error) {
	tenantID, userID := scope(ctx)
	u, err := b.q.GetUser(ctx, userID)
	if err != nil {
		return MeProfile{}, fmt.Errorf("get user: %w", err)
	}
	t, err := b.q.GetTenant(ctx, tenantID)
	if err != nil {
		return MeProfile{}, fmt.Errorf("get tenant: %w", err)
	}
	pairs, err := userpair.List(ctx, b.q, tenantID, userID)
	if err != nil {
		return MeProfile{}, err
	}
	return MeProfile{
		ID: profileID(u.ID, t.ID), Nickname: u.Name + " — " + t.Name,
		UserID: u.ID, Name: u.Name, Email: u.Email, Role: insightRole(ctx),
		TenantID: t.ID, TenantName: t.Name, LanguagePairs: pairViews(pairs),
	}, nil
}

// profileID derives the profile id from (user, organization).
func profileID(userID, tenantID int64) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("openloc-profile|%d|%d", userID, tenantID)))
	return "prf_" + hex.EncodeToString(sum[:8])
}

func pairViews(pairs []userpair.Pair) []MemberLanguagePair {
	out := make([]MemberLanguagePair, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, MemberLanguagePair{SourceLang: p.SourceLang, TargetLang: p.TargetLang})
	}
	return out
}

// --- Invites ----------------------------------------------------------------

func inviteStatus(accepted, expires pgtype.Timestamptz, now time.Time) string {
	switch {
	case accepted.Valid:
		return "accepted"
	case expires.Valid && expires.Time.Before(now):
		return "expired"
	default:
		return "pending"
	}
}

func (b *directBackend) ListInvites(ctx context.Context, _ ListInvitesIn) (InviteList, error) {
	rows, err := invite.List(ctx, b.q, auth.ActorFromContext(ctx))
	if err != nil {
		return InviteList{}, err
	}
	now := time.Now()
	out := make([]InviteView, 0, len(rows))
	for _, r := range rows {
		out = append(out, inviteView(r, now))
	}
	return InviteList{Invites: out, Count: len(out)}, nil
}

// PreviewInviteMember runs the role rules and describes the invite. Duplicates
// and the email budget run on the confirmed call, inside invite.Service.Create.
// The tool has no vendor_org_name: creating a vendor org takes the app's
// Invite vendor form, never a model's call.
func (b *directBackend) PreviewInviteMember(ctx context.Context, in InviteMemberIn) (Preview, error) {
	checked, err := invite.CheckCreate(ctx, b.q, auth.ActorFromContext(ctx), memberInvite(in))
	if err := inviteRuleError(err); err != nil {
		return Preview{}, err
	}
	return Preview{
		Summary: fmt.Sprintf("Invite %s as %s.", checked.Email, checked.Role),
		Effects: []string{"They get an email with a link that is valid for 7 days."},
	}, nil
}

func (b *directBackend) InviteMember(ctx context.Context, in InviteMemberIn) (InviteView, error) {
	if b.insight.Invites == nil {
		return InviteView{}, errors.New("invites are not configured")
	}
	inv, err := b.insight.Invites.Create(ctx, auth.ActorFromContext(ctx), memberInvite(in))
	if err := inviteRuleError(err); err != nil {
		return InviteView{}, err
	}
	return inviteView(inv, time.Now()), nil
}

// memberInvite is the tool's input as a member invite: it never carries a
// vendor org name.
func memberInvite(in InviteMemberIn) invite.NewInvite {
	return invite.NewInvite{Email: in.Email, Role: in.Role}
}

// inviteView is an invite as the tools show it.
func inviteView(v invite.View, now time.Time) InviteView {
	return InviteView{
		ID: v.ID, Email: v.Email, Role: auth.NormalizeRole(v.Role), Kind: v.Kind, VendorOrgName: v.VendorOrgName,
		Status: inviteStatus(v.AcceptedAt, v.ExpiresAt, now), InvitedByName: v.InvitedByName,
		CreatedAt: tsString(v.CreatedAt), ExpiresAt: tsString(v.ExpiresAt), AcceptedAt: tsString(v.AcceptedAt),
	}
}

func (b *directBackend) PreviewRevokeInvite(ctx context.Context, in RevokeInviteIn) (Preview, error) {
	inv, err := invite.Get(ctx, b.q, auth.ActorFromContext(ctx), in.InviteID)
	if err != nil {
		return Preview{}, insightNotFound(err)
	}
	summary := fmt.Sprintf("Revoke the %s invite for %s.", inv.Role, inv.Email)
	effect := "The invite link stops working."
	if inv.VendorOrgName != nil {
		summary = fmt.Sprintf("Revoke the invite for %s to set up the vendor %s.", inv.Email, *inv.VendorOrgName)
	}
	switch {
	case inv.AcceptedAt.Valid && inv.VendorOrgName != nil:
		effect = "The invite was already accepted; the vendor organization stays. Only the invite record goes."
	case inv.AcceptedAt.Valid:
		effect = "The invite was already accepted; the person stays a member. Only the invite record goes."
	}
	return Preview{Summary: summary, Effects: []string{effect}}, nil
}

func (b *directBackend) RevokeInvite(ctx context.Context, in RevokeInviteIn) (InviteRevoked, error) {
	if err := invite.Revoke(ctx, b.q, auth.ActorFromContext(ctx), in.InviteID); err != nil {
		return InviteRevoked{}, insightNotFound(err)
	}
	return InviteRevoked{InviteID: in.InviteID, Revoked: true}, nil
}

// --- Members ----------------------------------------------------------------

func (b *directBackend) SetMemberLanguagePairs(ctx context.Context, in SetMemberLanguagePairsIn) (MemberLanguagePairs, error) {
	tenantID, _ := scope(ctx)
	pairs := make([]userpair.Pair, 0, len(in.Pairs))
	for _, p := range in.Pairs {
		pairs = append(pairs, userpair.Pair{SourceLang: p.SourceLang, TargetLang: p.TargetLang})
	}
	stored, err := userpair.Replace(ctx, b.q, b.pool, tenantID, in.UserID, pairs)
	var inputErr userpair.InputError
	if errors.As(err, &inputErr) {
		return MemberLanguagePairs{}, invalidf("%s", inputErr.Msg)
	}
	if err != nil {
		return MemberLanguagePairs{}, insightNotFound(err)
	}
	return MemberLanguagePairs{UserID: in.UserID, Pairs: pairViews(stored)}, nil
}

func (b *directBackend) SetMemberLimits(ctx context.Context, in SetMemberLimitsIn) (MemberLimits, error) {
	tenantID, _ := scope(ctx)
	view, err := assignlimit.SetMember(ctx, b.pool, tenantID, in.UserID, assignlimit.Input{StepIDs: in.StepIDs, DomainIDs: in.DomainIDs})
	if err != nil {
		return MemberLimits{}, limitError(err)
	}
	return MemberLimits{UserID: in.UserID, Limits: view}, nil
}

func (b *directBackend) SetVendorLimits(ctx context.Context, in SetVendorLimitsIn) (VendorLimits, error) {
	tenantID, _ := scope(ctx)
	view, err := assignlimit.SetVendor(ctx, b.pool, tenantID, in.VendorOrgID, assignlimit.Input{StepIDs: in.StepIDs, DomainIDs: in.DomainIDs})
	if err != nil {
		return VendorLimits{}, limitError(err)
	}
	return VendorLimits{VendorOrgID: in.VendorOrgID, Limits: view}, nil
}

// limitError maps a limit write's refusals onto MCP errors.
func limitError(err error) error {
	if msg, ok := httputil.AsClientError(err); ok {
		return invalidf("%s", msg)
	}
	return insightNotFound(err)
}

// memberError maps the shared membership rules onto MCP errors.
func memberError(err error) error {
	var rule auth.MemberRuleError
	switch {
	case errors.As(err, &rule):
		return invalidf("%s", rule.Msg)
	case errors.Is(err, auth.ErrNotMember):
		return errNotFound
	default:
		return err
	}
}

// memberName is the member's display name, for previews.
func (b *directBackend) memberName(ctx context.Context, userID int64) (string, error) {
	u, err := b.q.GetUser(ctx, userID)
	if err != nil {
		return "", fmt.Errorf("get user: %w", err)
	}
	return u.Name, nil
}

// activeJobCount is how many jobs have their current step assigned to the
// member and in progress — the same count openloc_list_members serves.
func (b *directBackend) activeJobCount(ctx context.Context, userID int64) (int64, error) {
	tenantID, _ := scope(ctx)
	members, err := b.q.ListMCPMembers(ctx, db.ListMCPMembersParams{TenantID: tenantID, UserID: userID, Lim: 1})
	if err != nil {
		return 0, fmt.Errorf("list members: %w", err)
	}
	if len(members) == 0 {
		return 0, nil
	}
	return members[0].ActiveJobs, nil
}

func (b *directBackend) PreviewChangeMemberRole(ctx context.Context, in ChangeMemberRoleIn) (Preview, error) {
	actor := auth.ActorFromContext(ctx)
	// Your own role kept as it is: the change only drops an extra role.
	if _, kept, err := auth.OwnMainRoleKept(ctx, b.q, actor, in.UserID, in.Role); err != nil {
		return Preview{}, memberError(err)
	} else if kept {
		return Preview{Summary: fmt.Sprintf("Keep your role %s, with no extra role.", auth.NormalizeRole(in.Role))}, nil
	}
	target, err := auth.CheckRoleChange(ctx, b.q, actor, in.UserID, in.Role)
	if err != nil {
		return Preview{}, memberError(err)
	}
	name, err := b.memberName(ctx, in.UserID)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{Summary: fmt.Sprintf("Change %s from %s to %s.", name, auth.NormalizeRole(target.Role), auth.NormalizeRole(in.Role))}
	switch {
	case in.Role == auth.RoleLinguist:
		p.Effects = append(p.Effects, "As a linguist they only see their own tasks and the jobs assigned to them.")
	case in.Role == auth.RoleProjectManager && target.Role != auth.RoleLinguist:
		p.Effects = append(p.Effects, "They can no longer change organization settings or member roles.")
	case in.Role == auth.RoleAdmin || in.Role == auth.RoleOwner:
		p.Effects = append(p.Effects, "They can change organization settings and member roles.")
	}
	n, err := b.activeJobCount(ctx, in.UserID)
	if err != nil {
		return Preview{}, err
	}
	if n > 0 {
		p.Effects = append(p.Effects, fmt.Sprintf("They are working on %d job(s) right now; those assignments stay.", n))
	}
	return p, nil
}

func (b *directBackend) ChangeMemberRole(ctx context.Context, in ChangeMemberRoleIn) (MemberRoleChanged, error) {
	if err := b.needPool("changing a member's role"); err != nil {
		return MemberRoleChanged{}, err
	}
	target, err := auth.ChangeMemberRole(ctx, b.pool, auth.ActorFromContext(ctx), in.UserID, in.Role)
	if err != nil {
		return MemberRoleChanged{}, memberError(err)
	}
	return MemberRoleChanged{UserID: in.UserID, PreviousRole: auth.NormalizeRole(target.Role), Role: in.Role}, nil
}

func (b *directBackend) PreviewRemoveMember(ctx context.Context, in RemoveMemberIn) (Preview, error) {
	target, err := auth.CheckRemoveMember(ctx, b.q, auth.ActorFromContext(ctx), in.UserID)
	if err != nil {
		return Preview{}, memberError(err)
	}
	name, err := b.memberName(ctx, in.UserID)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{
		Summary: fmt.Sprintf("Remove %s (%s) from this organization.", name, auth.NormalizeRole(target.Role)),
		Effects: []string{"They lose access to this organization. Their account and their other organizations stay."},
	}
	if _, vendor := auth.VendorOrgFromContext(ctx); vendor {
		p.Effects = append(p.Effects, "Their open tasks go back to your organization's queue.")
		return p, nil
	}
	n, err := b.activeJobCount(ctx, in.UserID)
	if err != nil {
		return Preview{}, err
	}
	if n > 0 {
		p.Effects = append(p.Effects, fmt.Sprintf("%d job(s) they are working on stay assigned to them and need a new assignee.", n))
	}
	return p, nil
}

func (b *directBackend) RemoveMember(ctx context.Context, in RemoveMemberIn) (MemberRemoved, error) {
	if err := b.needPool("removing a member"); err != nil {
		return MemberRemoved{}, err
	}
	if err := auth.RemoveMember(ctx, b.pool, auth.ActorFromContext(ctx), in.UserID); err != nil {
		return MemberRemoved{}, memberError(err)
	}
	return MemberRemoved{UserID: in.UserID, Removed: true}, nil
}

func (b *directBackend) PreviewDisableMember(ctx context.Context, in DisableMemberIn) (Preview, error) {
	clientID, err := auth.CheckDisableMember(ctx, b.q, auth.ActorFromContext(ctx), in.UserID)
	if err != nil {
		return Preview{}, memberError(err)
	}
	name, err := b.memberName(ctx, in.UserID)
	if err != nil {
		return Preview{}, err
	}
	work := "Their open tasks go back to the unassigned queue, and no workflow step keeps them as default assignee."
	if clientID != 0 {
		work = "Their open tasks go back to your organization's queue; a task they handed in still waits for delivery."
	}
	return Preview{
		Summary: fmt.Sprintf("Disable %s in this organization.", name),
		Effects: []string{
			"They lose access to this organization at once. Their account, their other organizations and their past work stay.",
			work,
			"They can be enabled again.",
		},
	}, nil
}

func (b *directBackend) DisableMember(ctx context.Context, in DisableMemberIn) (MemberDisabled, error) {
	if err := b.needPool("disabling a member"); err != nil {
		return MemberDisabled{}, err
	}
	n, err := auth.DisableMember(ctx, b.pool, auth.ActorFromContext(ctx), in.UserID)
	if err != nil {
		return MemberDisabled{}, memberError(err)
	}
	return MemberDisabled{UserID: in.UserID, Disabled: true, ReturnedTasks: n}, nil
}

func (b *directBackend) EnableMember(ctx context.Context, in EnableMemberIn) (MemberEnabled, error) {
	if err := b.needPool("enabling a member"); err != nil {
		return MemberEnabled{}, err
	}
	if err := auth.EnableMember(ctx, b.pool, auth.ActorFromContext(ctx), in.UserID); err != nil {
		return MemberEnabled{}, memberError(err)
	}
	return MemberEnabled{UserID: in.UserID, Enabled: true}, nil
}

// --- Notifications ----------------------------------------------------------

func notificationView(n db.Notification) NotificationView {
	return NotificationView{
		ID: n.ID, EventType: n.EventType, Subject: n.Subject, Preview: n.BodyPreview,
		ReferenceType: n.ReferenceType, ReferenceID: n.ReferenceID, Read: n.Read, CreatedAt: tsString(n.CreatedAt),
	}
}

func (b *directBackend) ListNotifications(ctx context.Context, in ListNotificationsIn) (NotificationList, error) {
	tenantID, userID := scope(ctx)
	page, err := notification.List(ctx, b.q, tenantID, userID, in.UnreadOnly, in.Cursor, in.Limit)
	if err != nil {
		return NotificationList{}, err
	}
	unread, err := notification.UnreadCount(ctx, b.q, tenantID, userID)
	if err != nil {
		return NotificationList{}, err
	}
	out := make([]NotificationView, 0, len(page.Notifications))
	for _, n := range page.Notifications {
		out = append(out, notificationView(n))
	}
	return NotificationList{
		Notifications: out, Count: len(out), UnreadCount: unread,
		NextCursor: page.NextCursor, HasMore: page.HasMore,
	}, nil
}

func (b *directBackend) GetNotificationPreferences(ctx context.Context, _ GetNotificationPreferencesIn) (notification.Preferences, error) {
	_, userID := scope(ctx)
	return notification.GetPreferences(ctx, b.q, userID)
}

func (b *directBackend) MarkNotificationsRead(ctx context.Context, in MarkNotificationsReadIn) (NotificationsMarked, error) {
	tenantID, userID := scope(ctx)
	switch {
	case in.All && len(in.IDs) > 0:
		return NotificationsMarked{}, invalidf("pass either ids or all=true, not both")
	case in.All:
		if err := notification.MarkAllRead(ctx, b.q, tenantID, userID); err != nil {
			return NotificationsMarked{}, err
		}
	case len(in.IDs) > 0:
		if len(in.IDs) > notification.MaxPageSize {
			return NotificationsMarked{}, invalidf("at most %d ids per call", notification.MaxPageSize)
		}
		if err := notification.MarkRead(ctx, b.q, tenantID, userID, in.IDs); err != nil {
			return NotificationsMarked{}, err
		}
	default:
		return NotificationsMarked{}, invalidf("pass ids from openloc_list_notifications, or all=true")
	}
	unread, err := notification.UnreadCount(ctx, b.q, tenantID, userID)
	if err != nil {
		return NotificationsMarked{}, err
	}
	return NotificationsMarked{UnreadCount: unread}, nil
}

func (b *directBackend) UpdateNotificationPreferences(ctx context.Context, in UpdateNotificationPreferencesIn) (notification.Preferences, error) {
	_, userID := scope(ctx)
	if in.EmailAssignment == nil && in.EmailRejection == nil && in.EmailCompletion == nil && in.EmailDeadline == nil && in.EmailIssueUpdates == nil && in.EmailComments == nil {
		return notification.Preferences{}, invalidf("set at least one preference")
	}
	return notification.UpdatePreferences(ctx, b.q, userID, notification.PreferencesPatch{
		EmailAssignment: in.EmailAssignment, EmailRejection: in.EmailRejection,
		EmailCompletion: in.EmailCompletion, EmailDeadline: in.EmailDeadline,
		EmailIssueUpdates: in.EmailIssueUpdates, EmailComments: in.EmailComments,
	})
}

// inviteRuleError maps an invite.RuleError onto the MCP error kinds; other
// errors pass through.
func inviteRuleError(err error) error {
	var rule invite.RuleError
	if errors.As(err, &rule) {
		if rule.Status == http.StatusTooManyRequests {
			return errLimited{rule.Msg}
		}
		return invalidf("%s", rule.Msg)
	}
	return err
}
