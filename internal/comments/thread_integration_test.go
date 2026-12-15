// Comment threads: replies, resolve and reopen, the deleted-first-comment
// placeholder, open-thread counts, and AI remarks people replied to.
package comments_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type threadComment struct {
	ID             int64   `json:"id"`
	ParentID       *int64  `json:"parent_id"`
	UserID         *int64  `json:"user_id"`
	Content        string  `json:"content"`
	Deleted        bool    `json:"deleted"`
	AuthorName     *string `json:"author_name"`
	ResolvedAt     *string `json:"resolved_at"`
	ResolvedByName *string `json:"resolved_by_name"`
}

type threadFixture struct {
	q      db.Querier
	router chi.Router
	tenant db.Tenant
	owner  db.User
	admin  db.User
	file   db.File
	tr     db.Translation
}

func newThreadFixture(t *testing.T) (threadFixture, func()) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	f := threadFixture{q: q, router: apptest.NewTestRouter(pool)}
	f.tenant = testutil.SeedTenant(t, q, "ThreadCo")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "owner@thread.test", "pass", "owner")
	f.admin = testutil.SeedUserWithRole(t, q, f.tenant.ID, "admin@thread.test", "pass", "admin")
	project := testutil.SeedProject(t, q, f.tenant.ID, "Thread project", "en", []string{"de"})
	f.file = testutil.SeedFile(t, q, project.ID, "f.txt", db.FileFormatTxt)
	seg := testutil.SeedSegment(t, q, f.file.ID, "Hello world", 0)
	f.tr = testutil.SeedTranslation(t, q, seg.ID, "de", db.TranslationStatusNeedsReview)
	return f, cleanup
}

func (f threadFixture) do(t *testing.T, user db.User, role, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, user.ID, f.tenant.ID, role)
}

func (f threadFixture) post(t *testing.T, user db.User, role string, body map[string]any) threadComment {
	t.Helper()
	rec := f.do(t, user, role, "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID), body)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var out struct{ Data threadComment }
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

func (f threadFixture) list(t *testing.T, user db.User, role string) map[int64]threadComment {
	t.Helper()
	rec := f.do(t, user, role, "GET", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct{ Data []threadComment }
	testutil.DecodeJSON(t, rec, &out)
	byID := make(map[int64]threadComment, len(out.Data))
	for _, c := range out.Data {
		byID[c.ID] = c
	}
	return byID
}

// openThreads reads the comment count the grid shows for the segment.
func (f threadFixture) openThreads(t *testing.T) int {
	t.Helper()
	rec := f.do(t, f.owner, "owner", "GET", fmt.Sprintf("/api/files/%d/comment-counts?lang=de", f.file.ID), nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []struct {
			TranslationID int64 `json:"translation_id"`
			CommentCount  int   `json:"comment_count"`
		}
	}
	testutil.DecodeJSON(t, rec, &out)
	for _, c := range out.Data {
		if c.TranslationID == f.tr.ID {
			return c.CommentCount
		}
	}
	return 0
}

func (f threadFixture) resolve(t *testing.T, user db.User, role string, commentID int64, action string) *httptest.ResponseRecorder {
	t.Helper()
	return f.do(t, user, role, "POST", fmt.Sprintf("/api/translations/%d/comments/%d/%s", f.tr.ID, commentID, action), nil)
}

// A reply joins the thread of the comment it answers, also when it answers
// a reply. Resolve by anyone with the segment, reopen, and a reply to a
// resolved thread reopens it. Only open threads count.
func TestIntegrationCommentThreadReplyResolveReopen(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()

	root := f.post(t, f.owner, "owner", map[string]any{"content": "Is this term right?"})
	reply := f.post(t, f.admin, "admin", map[string]any{"content": "Yes", "parent_id": root.ID})
	if reply.ParentID == nil || *reply.ParentID != root.ID {
		t.Fatalf("reply: want parent %d, got %v", root.ID, reply.ParentID)
	}
	replyToReply := f.post(t, f.owner, "owner", map[string]any{"content": "Thanks", "parent_id": reply.ID})
	if replyToReply.ParentID == nil || *replyToReply.ParentID != root.ID {
		t.Fatalf("a reply to a reply must join the thread %d, got parent %v", root.ID, replyToReply.ParentID)
	}
	f.post(t, f.owner, "owner", map[string]any{"content": "Second thread"})
	if n := f.openThreads(t); n != 2 {
		t.Fatalf("open threads: want 2 (replies not counted), got %d", n)
	}

	// The admin resolves the owner's thread.
	testutil.AssertStatus(t, f.resolve(t, f.admin, "admin", root.ID, "resolve"), http.StatusNoContent)
	got := f.list(t, f.owner, "owner")[root.ID]
	if got.ResolvedAt == nil || got.ResolvedByName == nil || *got.ResolvedByName == "" {
		t.Fatalf("resolved thread: want resolved_at and the resolver's name, got %+v", got)
	}
	if n := f.openThreads(t); n != 1 {
		t.Fatalf("open threads after resolve: want 1, got %d", n)
	}
	// Only a thread's first comment can be resolved.
	testutil.AssertStatus(t, f.resolve(t, f.admin, "admin", reply.ID, "resolve"), http.StatusNotFound)

	testutil.AssertStatus(t, f.resolve(t, f.owner, "owner", root.ID, "reopen"), http.StatusNoContent)
	if got := f.list(t, f.owner, "owner")[root.ID]; got.ResolvedAt != nil || got.ResolvedByName != nil {
		t.Fatalf("reopened thread: want no resolved state, got %+v", got)
	}

	testutil.AssertStatus(t, f.resolve(t, f.owner, "owner", root.ID, "resolve"), http.StatusNoContent)
	f.post(t, f.admin, "admin", map[string]any{"content": "One more thing", "parent_id": reply.ID})
	if got := f.list(t, f.owner, "owner")[root.ID]; got.ResolvedAt != nil {
		t.Fatalf("a reply must reopen the resolved thread, got %+v", got)
	}
	if n := f.openThreads(t); n != 2 {
		t.Fatalf("open threads after the reply reopened one: want 2, got %d", n)
	}
}

// A reply may only answer a thread on the same segment; a comment id from
// another segment, or another organization, stores nothing.
func TestIntegrationCommentReplyScopedToSegment(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()

	otherSeg := testutil.SeedSegment(t, f.q, f.file.ID, "Other", 1)
	otherTr := testutil.SeedTranslation(t, f.q, otherSeg.ID, "de", db.TranslationStatusNeedsReview)
	elsewhere, err := f.q.CreateComment(context.Background(), db.CreateCommentParams{TranslationID: otherTr.ID, UserID: &f.owner.ID, Content: "elsewhere"})
	if err != nil {
		t.Fatal(err)
	}
	rec := f.do(t, f.owner, "owner", "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID),
		map[string]any{"content": "planted", "parent_id": elsewhere.ID})
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	if got := f.list(t, f.owner, "owner"); len(got) != 0 {
		t.Fatalf("a reply to another segment's comment was stored: %+v", got)
	}

	// Another organization can neither resolve, reopen nor reply to the
	// thread: not through our segment, and not through a segment of its own,
	// where only the check that the thread is on that segment can refuse it.
	root := f.post(t, f.owner, "owner", map[string]any{"content": "Ours"})
	settled := f.post(t, f.owner, "owner", map[string]any{"content": "Ours, done"})
	testutil.AssertStatus(t, f.resolve(t, f.owner, "owner", settled.ID, "resolve"), http.StatusNoContent)
	stranger := testutil.SeedTenant(t, f.q, "ThreadStranger")
	outsider := testutil.SeedUserWithRole(t, f.q, stranger.ID, "pm@stranger.test", "pass", "owner")
	theirProject := testutil.SeedProject(t, f.q, stranger.ID, "Their project", "en", []string{"de"})
	theirFile := testutil.SeedFile(t, f.q, theirProject.ID, "theirs.txt", db.FileFormatTxt)
	theirTr := testutil.SeedTranslation(t, f.q, testutil.SeedSegment(t, f.q, theirFile.ID, "Theirs", 0).ID, "de", db.TranslationStatusNeedsReview)
	for _, via := range []int64{f.tr.ID, theirTr.ID} {
		for _, c := range []struct {
			id     int64
			action string
		}{{root.ID, "resolve"}, {settled.ID, "reopen"}} {
			rec = testutil.DoRequestWithRole(t, f.router, "POST",
				fmt.Sprintf("/api/translations/%d/comments/%d/%s", via, c.id, c.action), nil, outsider.ID, stranger.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusNotFound)
		}
		rec = testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/comments", via),
			map[string]any{"content": "planted", "parent_id": root.ID}, outsider.ID, stranger.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusNotFound)
	}
	got := f.list(t, f.owner, "owner")
	if len(got) != 2 || got[root.ID].ResolvedAt != nil || got[settled.ID].ResolvedAt == nil {
		t.Fatalf("another organization changed the threads: %+v", got)
	}
}

// Deleting a thread's first comment keeps its replies: the thread shows a
// placeholder with no content and no author. Once the replies are gone too,
// so is the thread, and it no longer counts.
func TestIntegrationCommentThreadDeletedFirstComment(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()

	root := f.post(t, f.owner, "owner", map[string]any{"content": "secret first words"})
	reply := f.post(t, f.admin, "admin", map[string]any{"content": "A reply", "parent_id": root.ID})
	testutil.AssertStatus(t, f.do(t, f.owner, "owner", "DELETE",
		fmt.Sprintf("/api/translations/%d/comments/%d", f.tr.ID, root.ID), nil), http.StatusOK)

	got := f.list(t, f.admin, "admin")
	placeholder, ok := got[root.ID]
	if !ok || !placeholder.Deleted || placeholder.Content != "" || placeholder.AuthorName != nil || placeholder.UserID != nil {
		t.Fatalf("deleted first comment: want a placeholder with no content or author, got %+v (present %v)", placeholder, ok)
	}
	if _, ok := got[reply.ID]; !ok {
		t.Fatal("the reply must stay when its thread's first comment is deleted")
	}
	if n := f.openThreads(t); n != 1 {
		t.Fatalf("the thread with a live reply is still open: want 1, got %d", n)
	}
	// A reply to the placeholder still joins the thread.
	f.post(t, f.owner, "owner", map[string]any{"content": "Still here", "parent_id": root.ID})

	for _, c := range f.list(t, f.admin, "admin") {
		if c.ID == root.ID {
			continue
		}
		user, role := f.owner, "owner"
		if c.UserID != nil && *c.UserID == f.admin.ID {
			user, role = f.admin, "admin"
		}
		testutil.AssertStatus(t, f.do(t, user, role, "DELETE",
			fmt.Sprintf("/api/translations/%d/comments/%d", f.tr.ID, c.ID), nil), http.StatusOK)
	}
	if got := f.list(t, f.admin, "admin"); len(got) != 0 {
		t.Fatalf("with every reply deleted the thread must be gone, got %+v", got)
	}
	if n := f.openThreads(t); n != 0 {
		t.Fatalf("a deleted thread must not count, got %d", n)
	}
}

// Clearing a translation drops its AI remarks, except one people replied to:
// it stays, resolved by the system, so their replies survive.
func TestIntegrationClearKeepsDiscussedAIComment(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()
	ctx := context.Background()

	discussed, err := f.q.CreateAIComment(ctx, db.CreateAICommentParams{TranslationID: f.tr.ID, Content: "meaning unclear"})
	if err != nil {
		t.Fatal(err)
	}
	lone, err := f.q.CreateAIComment(ctx, db.CreateAICommentParams{TranslationID: f.tr.ID, Content: "comma missing"})
	if err != nil {
		t.Fatal(err)
	}
	reply := f.post(t, f.owner, "owner", map[string]any{"content": "It is clear in context", "parent_id": discussed.ID})
	// Another discussed remark a person had already resolved: the clear makes
	// it the system's too, since it is about text that is gone.
	settledEarly, err := f.q.CreateAIComment(ctx, db.CreateAICommentParams{TranslationID: f.tr.ID, Content: "check the date format"})
	if err != nil {
		t.Fatal(err)
	}
	f.post(t, f.owner, "owner", map[string]any{"content": "Fixed", "parent_id": settledEarly.ID})
	testutil.AssertStatus(t, f.resolve(t, f.owner, "owner", settledEarly.ID, "resolve"), http.StatusNoContent)

	if err := f.q.DeleteAICommentsForTranslations(ctx, []int64{f.tr.ID}); err != nil {
		t.Fatal(err)
	}
	got := f.list(t, f.owner, "owner")
	if _, ok := got[lone.ID]; ok {
		t.Error("an AI remark nobody replied to must be dropped with its translation")
	}
	kept, ok := got[discussed.ID]
	if !ok || kept.ResolvedAt == nil || kept.ResolvedByName != nil {
		t.Fatalf("a discussed AI remark must stay, resolved by the system: %+v (present %v)", kept, ok)
	}
	if _, ok := got[reply.ID]; !ok {
		t.Fatal("the person's reply must survive the clear")
	}

	// The AI step runs again on the new translation and makes the same
	// remark: the kept, system-resolved one must not swallow it.
	n, err := f.q.CreateAICommentUnlessDuplicate(ctx, db.CreateAICommentUnlessDuplicateParams{TranslationID: f.tr.ID, Content: "meaning unclear"})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("a re-run's remark must be written next to the system-resolved one with the same wording")
	}
	n, err = f.q.CreateAICommentUnlessDuplicate(ctx, db.CreateAICommentUnlessDuplicateParams{TranslationID: f.tr.ID, Content: "check the date format"})
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatal("a remark a person resolved before the clear is about the old text too: the re-run's must be written")
	}
	// A remark a person resolved stays settled: the next run does not repeat it.
	settled, err := f.q.CreateAIComment(ctx, db.CreateAICommentParams{TranslationID: f.tr.ID, Content: "tone too formal"})
	if err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, f.resolve(t, f.owner, "owner", settled.ID, "resolve"), http.StatusNoContent)
	n, err = f.q.CreateAICommentUnlessDuplicate(ctx, db.CreateAICommentUnlessDuplicateParams{TranslationID: f.tr.ID, Content: "tone too formal"})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Error("a remark a person resolved must not come back on the next run")
	}
}

// Every write path takes 1 to 5000 characters, trimmed.
func TestIntegrationCommentLength(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()
	path := fmt.Sprintf("/api/translations/%d/comments", f.tr.ID)

	testutil.AssertStatus(t, f.do(t, f.owner, "owner", "POST", path, map[string]any{"content": "   "}), http.StatusBadRequest)
	testutil.AssertStatus(t, f.do(t, f.owner, "owner", "POST", path, map[string]any{"content": strings.Repeat("ü", 5001)}), http.StatusBadRequest)
	ok := f.post(t, f.owner, "owner", map[string]any{"content": "  " + strings.Repeat("ü", 5000) + "  "})
	if ok.Content != strings.Repeat("ü", 5000) {
		t.Fatalf("5000 characters must be stored trimmed, got %d characters", len([]rune(ok.Content)))
	}
}

// A new thread may point at words of the segment; the list gives them back.
// An anchor that is not a run of one side's text, or one on a reply, stores
// nothing.
func TestIntegrationCommentAnchor(t *testing.T) {
	f, cleanup := newThreadFixture(t)
	defer cleanup()
	path := fmt.Sprintf("/api/translations/%d/comments", f.tr.ID)

	root := f.post(t, f.owner, "owner", map[string]any{"content": "Wrong word",
		"anchor": map[string]any{"side": "source", "start": 6, "end": 11, "quote": "world"}})
	var got struct {
		Data []struct {
			ID          int64   `json:"id"`
			AnchorSide  *string `json:"anchor_side"`
			AnchorStart *int32  `json:"anchor_start"`
			AnchorEnd   *int32  `json:"anchor_end"`
			AnchorQuote *string `json:"anchor_quote"`
		}
	}
	rec := f.do(t, f.owner, "owner", "GET", path, nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &got)
	c := got.Data[0]
	if c.ID != root.ID || c.AnchorSide == nil || *c.AnchorSide != "source" || *c.AnchorStart != 6 || *c.AnchorEnd != 11 || *c.AnchorQuote != "world" {
		t.Fatalf("anchor not listed back: %+v", c)
	}

	for label, body := range map[string]map[string]any{
		"unknown side":        {"content": "x", "anchor": map[string]any{"side": "note", "start": 0, "end": 5, "quote": "Hello"}},
		"empty range":         {"content": "x", "anchor": map[string]any{"side": "target", "start": 3, "end": 3, "quote": ""}},
		"quote not range":     {"content": "x", "anchor": map[string]any{"side": "source", "start": 0, "end": 2, "quote": "Hello"}},
		"anchor on a reply":   {"content": "x", "parent_id": root.ID, "anchor": map[string]any{"side": "source", "start": 0, "end": 5, "quote": "Hello"}},
		"emoji counted UTF16": {"content": "x", "anchor": map[string]any{"side": "target", "start": 0, "end": 1, "quote": "😀"}},
	} {
		rec := f.do(t, f.owner, "owner", "POST", path, body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: want 400, got %d %s", label, rec.Code, rec.Body.String())
		}
	}
	// An emoji is two UTF-16 units, as the browser counts it.
	f.post(t, f.owner, "owner", map[string]any{"content": "ok", "anchor": map[string]any{"side": "target", "start": 0, "end": 2, "quote": "😀"}})
	if n := len(f.list(t, f.owner, "owner")); n != 2 {
		t.Fatalf("only the two valid threads may be stored, got %d", n)
	}
}
