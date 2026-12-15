package comments

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
)

// MaxLength bounds one comment, in characters, on every path that writes one.
const MaxLength = 5000

// ErrNotFound is returned for a translation or comment the caller cannot
// reach — absent, soft-deleted, in another tenant, or not theirs to delete.
var ErrNotFound = errors.New("not found")

// ErrInvalidContent is returned for a comment that is empty or longer than
// MaxLength once trimmed.
var ErrInvalidContent = fmt.Errorf("content is required and may be at most %d characters", MaxLength)

// ErrInvalidMention is returned for a comment that mentions someone who does
// not work on the segment, or more than MaxMentions people.
var ErrInvalidMention = fmt.Errorf("a comment may mention up to %d people who work on this segment", MaxMentions)

// ErrInternalMention is returned for a comment in a vendor's internal thread
// that mentions anyone but that vendor.
var ErrInternalMention = errors.New("an internal thread may mention only your own organization: share the thread with the client first")

// ErrVendorOnlyMention is returned for a reply only the author's vendor reads
// that mentions anyone but that vendor.
var ErrVendorOnlyMention = errors.New("your reply stays in your organization, so it may mention only your own organization")

// ErrClientCommentsOff is returned when a vendor's member who may not write
// comments the client reads (auth.ActingClientComments) shares a thread or
// starts one shared.
var ErrClientCommentsOff = errors.New("only your organization's admins and project managers can share comments with the client")

// ClientCommentsOffCode is the error code of ErrClientCommentsOff.
const ClientCommentsOffCode = "vendor_linguist_comments_off"

// InvalidInput reports whether err says the comment itself is not acceptable:
// its text or its mentions. The message is written for the author.
func InvalidInput(err error) bool {
	return errors.Is(err, ErrInvalidContent) || errors.Is(err, ErrInvalidMention) ||
		errors.Is(err, ErrInternalMention) || errors.Is(err, ErrVendorOnlyMention)
}

// Service holds the comment reads and writes shared by the REST handler, the
// customer API and the MCP tools. Every method resolves the translation
// tenant-scoped first; the comment queries then run only on that translation
// id.
type Service struct {
	queries db.Querier
	notify  Notifier
}

func NewService(q db.Querier) *Service { return &Service{queries: q} }

// Notifier delivers a notice; the caller decides whether it runs detached.
type Notifier func(context.Context, notification.Event)

// WithNotifier makes Create tell the people a comment mentions, and the
// people of a thread about a reply. Without one, comments notify nobody.
func (s *Service) WithNotifier(n Notifier) *Service {
	s.notify = n
	return s
}

func (s *Service) checkTranslation(ctx context.Context, tenantID, translationID int64) error {
	_, err := s.queries.GetTranslationTenant(ctx, db.GetTranslationTenantParams{ID: translationID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("get translation: %w", err)
	}
	return nil
}

// Listed is one comment as a reader sees it: its row, and the people and
// vendor orgs its text mentions, by the names this reader may see.
type Listed struct {
	db.ListCommentsByTranslationRow
	Mentions []Mention `json:"mentions"`
}

// List returns the comments the caller may read on one translation, oldest
// first: every live comment, and the deleted first comment of a thread that
// still has a live reply, as a placeholder. A thread a vendor started and has
// not shared is listed for that vendor's people only, marked internal.
func (s *Service) List(ctx context.Context, tenantID, translationID int64) ([]Listed, error) {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return nil, err
	}
	rows, err := s.queries.ListCommentsByTranslation(ctx, db.ListCommentsByTranslationParams{
		TranslationID: translationID, TenantID: tenantID, ShowEmails: auth.ShowsEmails(ctx),
		ViewerVendorID: auth.ActingVendorID(ctx),
	})
	if err != nil {
		return nil, fmt.Errorf("list comments: %w", err)
	}
	out := make([]Listed, len(rows))
	var refs []mentionRef
	for i, r := range rows {
		if r.Deleted {
			r.UserID = nil
		}
		r.AuthorName = auth.ShownName(r.AuthorName, r.AuthorVendorName)
		r.ResolvedByName = auth.ShownName(r.ResolvedByName, r.ResolvedByVendorName)
		out[i].ListCommentsByTranslationRow = r
		refs = append(refs, parseMentions(r.Content)...)
	}
	names, err := s.mentionNames(ctx, tenantID, refs)
	if err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Mentions = mentionsOf(out[i].Content, names)
	}
	return out, nil
}

// RenderAll writes the mention tokens of each text as @Name, by the names a
// member of tenantID sees, for comments that leave the app in a file.
func (s *Service) RenderAll(ctx context.Context, tenantID int64, contents []string) ([]string, error) {
	var refs []mentionRef
	for _, c := range contents {
		refs = append(refs, parseMentions(c)...)
	}
	names, err := s.mentionNames(ctx, tenantID, refs)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(contents))
	for i, c := range contents {
		out[i] = RenderMentions(c, mentionsOf(c, names))
	}
	return out, nil
}

// Mentionable lists who a comment on the translation may mention. A comment
// in an internal thread of the caller's vendor (internal) may mention that
// vendor only, so nobody outside it is told about a thread they cannot read.
func (s *Service) Mentionable(ctx context.Context, tenantID, translationID int64, internal bool) ([]Mention, error) {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return nil, err
	}
	rows, err := s.queries.ListMentionCandidates(ctx, db.ListMentionCandidatesParams{TranslationID: translationID, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list mention candidates: %w", err)
	}
	vendor := auth.ActingVendorID(ctx)
	out := make([]Mention, 0, len(rows))
	for _, r := range rows {
		if internal && (vendor == nil || r.Kind != MentionVendor || r.ID != *vendor) {
			continue
		}
		out = append(out, Mention{Kind: r.Kind, ID: r.ID, Name: r.Name})
	}
	return out, nil
}

// Get returns one live comment on one translation.
func (s *Service) Get(ctx context.Context, tenantID, translationID, commentID int64) (db.GetCommentOnTranslationRow, error) {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return db.GetCommentOnTranslationRow{}, err
	}
	c, err := s.queries.GetCommentOnTranslation(ctx, db.GetCommentOnTranslationParams{
		ID: commentID, TranslationID: translationID, ViewerVendorID: auth.ActingVendorID(ctx),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetCommentOnTranslationRow{}, ErrNotFound
	}
	if err != nil {
		return db.GetCommentOnTranslationRow{}, fmt.Errorf("get comment: %w", err)
	}
	return c, nil
}

// NewComment is what a person writes: the text, and the comment it replies
// to, if any. A reply to a reply joins the same thread. A new thread may
// point at words of the segment (Anchor); a reply may not.
//
// A thread a vendor's member starts is internal to the vendor unless Share:
// the client reads it only once it is shared. A reply follows its thread, and
// Share means nothing on one, nor from the client's own people.
//
// A vendor's member who may not write comments the client reads
// (auth.ActingClientComments) cannot Share, and their reply in a thread the
// client reads is read by their vendor alone.
type NewComment struct {
	Content string
	ReplyTo *int64
	Anchor  *Anchor
	Share   bool
}

// Anchor is the words of the segment a thread is about: the side, where they
// were when the comment was written (UTF-16 offsets into the plain text,
// inline tags counting as nothing, as the editor counts them), and the words.
type Anchor struct {
	Side  string `json:"side"`
	Start int32  `json:"start"`
	End   int32  `json:"end"`
	Quote string `json:"quote"`
}

// MaxAnchorLength bounds the words a thread may point at, in UTF-16 units.
const MaxAnchorLength = 1000

// ErrInvalidAnchor is returned for an anchor that is not a non-empty run of
// one side's text, or one on a reply.
var ErrInvalidAnchor = errors.New("anchor must be source or target words, start < end, the quote as long as the range, on a new thread")

func (a *Anchor) valid() bool {
	n := int32(len(utf16.Encode([]rune(a.Quote))))
	return (a.Side == "source" || a.Side == "target") && a.Start >= 0 && a.End > a.Start &&
		a.End-a.Start == n && n <= MaxAnchorLength
}

// Created is a comment just written, with the people and vendor orgs its
// text mentions, by name.
type Created struct {
	db.SegmentComment
	Mentions []Mention `json:"mentions"`
}

// Create adds a comment by userID to one translation. A reply to a resolved
// thread reopens it. ErrNotFound when the translation, or the comment replied
// to, is out of reach; ErrInvalidContent for empty or too long text;
// ErrInternalMention and ErrVendorOnlyMention for a comment only the vendor
// reads that mentions an outsider; ErrClientCommentsOff for a thread started
// shared by a vendor's member who may not reach the client.
func (s *Service) Create(ctx context.Context, tenantID, userID, translationID int64, in NewComment) (Created, error) {
	content := strings.TrimSpace(in.Content)
	if content == "" || utf8.RuneCountInString(content) > MaxLength {
		return Created{}, ErrInvalidContent
	}
	if in.Anchor != nil && (in.ReplyTo != nil || !in.Anchor.valid()) {
		return Created{}, ErrInvalidAnchor
	}
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return Created{}, err
	}
	mentioned := parseMentions(content)
	if len(mentioned) > MaxMentions {
		return Created{}, ErrInvalidMention
	}
	vendor := auth.ActingVendorID(ctx)
	reachesClient := auth.ActingClientComments(ctx)
	if in.Share && in.ReplyTo == nil && !reachesClient {
		return Created{}, ErrClientCommentsOff
	}
	// A new thread of a vendor's member is internal unless shared; a reply is
	// as its thread is. internal: only the author's vendor reads the comment.
	internal := vendor != nil && !in.Share
	vendorOnly := false
	var parentID *int64
	if in.ReplyTo != nil {
		root, err := s.queries.GetCommentThreadRoot(ctx, db.GetCommentThreadRootParams{
			ID: *in.ReplyTo, TranslationID: translationID, ViewerVendorID: vendor,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return Created{}, ErrNotFound
		}
		if err != nil {
			return Created{}, fmt.Errorf("get thread: %w", err)
		}
		parentID, internal = &root.RootID, root.Internal
		// In a thread the client reads, the reply of a member who may not
		// reach the client stays with their vendor.
		if !internal && !reachesClient {
			vendorOnly, internal = true, true
		}
	}
	var candidates []Mention
	if len(mentioned) > 0 || in.ReplyTo != nil {
		var err error
		if candidates, err = s.Mentionable(ctx, tenantID, translationID, internal); err != nil {
			return Created{}, err
		}
	}
	if !allMentionable(mentioned, candidates) {
		switch {
		case vendorOnly:
			return Created{}, ErrVendorOnlyMention
		case internal:
			return Created{}, ErrInternalMention
		}
		return Created{}, ErrInvalidMention
	}
	params := db.CreateCommentParams{
		TranslationID:  translationID,
		UserID:         &userID,
		Content:        content,
		VendorTenantID: vendor,
		ParentID:       parentID,
		Shared:         in.Share,
		VendorOnly:     vendorOnly,
	}
	if a := in.Anchor; a != nil {
		params.AnchorSide, params.AnchorStart, params.AnchorEnd, params.AnchorQuote = &a.Side, &a.Start, &a.End, &a.Quote
	}
	c, err := s.queries.CreateComment(ctx, params)
	if errors.Is(err, pgx.ErrNoRows) {
		// The thread was deleted between the two reads.
		return Created{}, ErrNotFound
	}
	if err != nil {
		return Created{}, fmt.Errorf("create comment: %w", err)
	}
	s.notifyComment(ctx, tenantID, c, mentioned, candidates)
	names := make(map[mentionRef]string, len(candidates))
	for _, m := range candidates {
		names[mentionRef{kind: m.Kind, id: m.ID}] = m.Name
	}
	return Created{SegmentComment: c, Mentions: mentionsOf(c.Content, names)}, nil
}

// SetResolved resolves or reopens the thread commentID starts. Anyone who may
// open the segment may do either, on a thread they may read. ErrNotFound when
// commentID is a reply, or not a thread shown to the caller on this
// translation.
func (s *Service) SetResolved(ctx context.Context, tenantID, userID, translationID, commentID int64, resolved bool) error {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return err
	}
	var n int64
	var err error
	if resolved {
		n, err = s.queries.ResolveCommentThread(ctx, db.ResolveCommentThreadParams{
			ID: commentID, TranslationID: translationID, UserID: &userID,
			VendorTenantID: auth.ActingVendorID(ctx),
		})
	} else {
		n, err = s.queries.ReopenCommentThread(ctx, db.ReopenCommentThreadParams{
			ID: commentID, TranslationID: translationID, ViewerVendorID: auth.ActingVendorID(ctx),
		})
	}
	if err != nil {
		return fmt.Errorf("resolve comment thread: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// Share shares the internal thread commentID starts with the client, for
// good. Only the people of the vendor that started the thread may, and of
// them those who may write comments the client reads
// (auth.ActingClientComments): ErrClientCommentsOff for the others.
// ErrNotFound for everyone outside the vendor, for a reply and for a thread
// already shared.
func (s *Service) Share(ctx context.Context, tenantID, translationID, commentID int64) error {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return err
	}
	vendor := auth.ActingVendorID(ctx)
	if vendor == nil {
		return ErrNotFound
	}
	if !auth.ActingClientComments(ctx) {
		return ErrClientCommentsOff
	}
	n, err := s.queries.ShareCommentThread(ctx, db.ShareCommentThreadParams{
		ID: commentID, TranslationID: translationID, VendorTenantID: *vendor,
	})
	if err != nil {
		return fmt.Errorf("share comment thread: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// MayDelete reports whether userID may delete the comment: their own, or an
// AI-authored one (no author).
func MayDelete(c db.GetCommentOnTranslationRow, userID int64) bool {
	return c.UserID == nil || *c.UserID == userID
}

// Delete soft-deletes one comment. ErrNotFound when nothing matched —
// including someone else's comment, which a user may not delete. Deleting the
// first comment of a thread keeps its replies: the thread shows a placeholder
// while one of them is live.
func (s *Service) Delete(ctx context.Context, tenantID, userID, translationID, commentID int64) error {
	if err := s.checkTranslation(ctx, tenantID, translationID); err != nil {
		return err
	}
	n, err := s.queries.SoftDeleteComment(ctx, db.SoftDeleteCommentParams{
		ID: commentID, TranslationID: translationID, UserID: &userID,
	})
	if err != nil {
		return fmt.Errorf("delete comment: %w", err)
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
