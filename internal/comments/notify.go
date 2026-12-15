package comments

import (
	"context"
	"fmt"
	"time"
	"unicode/utf8"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/notification"
)

// excerptLength bounds the comment text a notice quotes, in characters.
const excerptLength = 300

// noticeLookupTimeout bounds the reads that decide who hears about a comment.
const noticeLookupTimeout = 10 * time.Second

// mentionNames looks up the names of the mentions in a set of comments: the
// tenant's people and its vendor orgs. An id outside them gets no name.
func (s *Service) mentionNames(ctx context.Context, tenantID int64, refs []mentionRef) (map[mentionRef]string, error) {
	names := map[mentionRef]string{}
	if len(refs) == 0 {
		return names, nil
	}
	var users, vendors []int64
	for _, r := range refs {
		if r.kind == MentionUser {
			users = append(users, r.id)
		} else {
			vendors = append(vendors, r.id)
		}
	}
	rows, err := s.queries.ListMentionNames(ctx, db.ListMentionNamesParams{UserIds: users, VendorIds: vendors, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list mention names: %w", err)
	}
	for _, r := range rows {
		names[mentionRef{kind: r.Kind, id: r.ID}] = r.Name
	}
	return names, nil
}

// mentionsOf is the mentions of one comment's text, with their names.
func mentionsOf(content string, names map[mentionRef]string) []Mention {
	refs := parseMentions(content)
	out := make([]Mention, len(refs))
	for i, r := range refs {
		out[i] = Mention{Kind: r.kind, ID: r.id, Name: names[r]}
	}
	return out
}

// allMentionable reports whether every mention is one of the candidates.
func allMentionable(mentioned []mentionRef, candidates []Mention) bool {
	ok := make(map[mentionRef]bool, len(candidates))
	for _, c := range candidates {
		ok[mentionRef{kind: c.Kind, id: c.ID}] = true
	}
	for _, m := range mentioned {
		if !ok[m] {
			return false
		}
	}
	return true
}

// notifyComment tells the people a new comment mentions, and, for a reply,
// the people who wrote in its thread and may still open the segment. Each
// person hears once: a mention wins over a reply notice. A vendor's people
// hear in the vendor org's bell, as long as the vendor holds an open task of
// the job. A reply only its author's vendor reads tells that vendor's people
// on the job, whether or not they wrote in the thread, so that an admin or
// project manager can pass it on, and nobody else. A failure is logged; the
// comment stands.
func (s *Service) notifyComment(ctx context.Context, tenantID int64, c db.SegmentComment, mentioned []mentionRef, candidates []Mention) {
	if s.notify == nil || c.UserID == nil || (len(mentioned) == 0 && c.ParentID == nil) {
		return
	}
	// The comment is saved: a client that leaves now must not cancel its
	// notices, as other post-commit notices are sent.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), noticeLookupTimeout)
	defer cancel()
	if err := s.sendCommentNotices(ctx, tenantID, c, mentioned, candidates); err != nil {
		logging.Warn(ctx, err, "comment notices not sent", "comment-notify-failed", logging.TranslationID(c.TranslationID))
	}
}

func (s *Service) sendCommentNotices(ctx context.Context, tenantID int64, c db.SegmentComment, mentioned []mentionRef, candidates []Mention) error {
	authorID := *c.UserID
	nc, err := s.queries.GetCommentNoticeContext(ctx, db.GetCommentNoticeContextParams{
		TranslationID: c.TranslationID, AuthorID: authorID, AuthorVendorID: c.VendorTenantID,
	})
	if err != nil {
		return fmt.Errorf("notice context: %w", err)
	}
	names := make(map[mentionRef]string, len(candidates))
	for _, m := range candidates {
		names[mentionRef{kind: m.Kind, id: m.ID}] = m.Name
	}
	excerpt := clipText(RenderMentions(c.Content, mentionsOf(c.Content, names)), excerptLength)

	// Who hears, by org: the tenant's people, and each vendor's.
	type recipient struct {
		tenantID, userID int64
	}
	notified := map[recipient]bool{{tenantID, authorID}: true}
	if c.VendorTenantID != nil {
		notified[recipient{*c.VendorTenantID, authorID}] = true
	}
	send := func(t notification.EventType, org, user int64) {
		r := recipient{org, user}
		if notified[r] {
			return
		}
		notified[r] = true
		actor := nc.AuthorName
		// The author's vendor is named to everyone but that vendor's own people.
		if nc.AuthorVendorName != nil && (c.VendorTenantID == nil || *c.VendorTenantID != org) {
			actor = *nc.AuthorVendorName
		}
		s.notify(ctx, notification.Event{
			Type: t, TenantID: org, RecipientID: user, ActorID: authorID, ActorName: actor,
			JobID: nc.JobID, ProjectID: nc.ProjectID, ProjectName: nc.ProjectName,
			FileName: nc.FileName, TargetLang: nc.TargetLanguage, CommentExcerpt: excerpt,
			LinkPath: fmt.Sprintf("/projects/%d/jobs/%d/edit?seg=%d&comment=%d", nc.ProjectID, nc.JobID, nc.SegmentID, c.ID),
		})
	}
	vendorPeople := map[int64][]int64{}
	vendorRecipients := func(vendorID int64) ([]int64, error) {
		if ids, ok := vendorPeople[vendorID]; ok {
			return ids, nil
		}
		ids, err := s.queries.ListVendorCommentRecipients(ctx, db.ListVendorCommentRecipientsParams{JobID: nc.JobID, VendorTenantID: vendorID})
		if err != nil {
			return nil, fmt.Errorf("vendor recipients: %w", err)
		}
		vendorPeople[vendorID] = ids
		return ids, nil
	}

	for _, m := range mentioned {
		if m.kind == MentionUser {
			send(notification.EventCommentMention, tenantID, m.id)
			continue
		}
		ids, err := vendorRecipients(m.id)
		if err != nil {
			return err
		}
		for _, id := range ids {
			send(notification.EventCommentMention, m.id, id)
		}
	}
	if c.ParentID == nil {
		return nil
	}
	if c.VendorOnly && c.VendorTenantID != nil {
		ids, err := vendorRecipients(*c.VendorTenantID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			send(notification.EventCommentReply, *c.VendorTenantID, id)
		}
		return nil
	}
	participants, err := s.queries.ListCommentThreadParticipants(ctx, *c.ParentID)
	if err != nil {
		return fmt.Errorf("thread participants: %w", err)
	}
	people := map[int64]bool{}
	for _, m := range candidates {
		if m.Kind == MentionUser {
			people[m.ID] = true
		}
	}
	for _, p := range participants {
		if p.VendorTenantID == nil {
			// Someone of the tenant who may still open the segment.
			if people[p.UserID] {
				send(notification.EventCommentReply, tenantID, p.UserID)
			}
			continue
		}
		ids, err := vendorRecipients(*p.VendorTenantID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			if id == p.UserID {
				send(notification.EventCommentReply, *p.VendorTenantID, id)
			}
		}
	}
	return nil
}

// clipText cuts s to at most n characters, with an ellipsis when it was cut.
func clipText(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}
