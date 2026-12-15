package vendorwork_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// comment posts a comment and returns its id.
func (f actingFixture) comment(t *testing.T, u db.User, tenant db.Tenant, role string, body map[string]any) int64 {
	t.Helper()
	r := f.as(t, u, tenant, role, "POST", fmt.Sprintf("/api/translations/%d/comments", f.translationID), body)
	want(t, "comment", r, http.StatusCreated)
	var out struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.ID
}

// listedComment is one comment of a segment's list, as far as these tests go.
type listedComment struct {
	ID         int64   `json:"id"`
	Content    string  `json:"content"`
	AuthorName *string `json:"author_name"`
	Internal   bool    `json:"internal"`
}

func (f actingFixture) comments(t *testing.T, u db.User, tenant db.Tenant, role string) []listedComment {
	t.Helper()
	r := f.as(t, u, tenant, role, "GET", fmt.Sprintf("/api/translations/%d/comments", f.translationID), nil)
	want(t, "list comments", r, http.StatusOK)
	var out struct {
		Data []listedComment `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

// openThreads is the open-thread count the grid shows on the fixture's
// segment, from the file's and from the editor's count route.
func (f actingFixture) openThreads(t *testing.T, u db.User, tenant db.Tenant, role string) (file, editor int) {
	t.Helper()
	count := func(path string) int {
		r := f.as(t, u, tenant, role, "GET", path, nil)
		want(t, path, r, http.StatusOK)
		var out struct {
			Data []struct {
				TranslationID int64 `json:"translation_id"`
				Count         int   `json:"comment_count"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			t.Fatal(err)
		}
		for _, c := range out.Data {
			if c.TranslationID == f.translationID {
				return c.Count
			}
		}
		return 0
	}
	return count(fmt.Sprintf("/api/files/%d/comment-counts?lang=de", f.fileID)),
		count(fmt.Sprintf("/api/jobs/%d/editor/comment-counts", f.job.ID))
}

// reviewVendor gives the job's Review step, which waits, to a second vendor
// of the client and returns that vendor's admin.
func (f actingFixture) reviewVendor(t *testing.T) (db.Tenant, db.User) {
	t.Helper()
	v := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Three")
	admin := testutil.SeedUserWithRole(t, f.q, v.ID, "admin@three.test", "pw", "admin")
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, v.ID, f.review); err != nil {
		t.Fatal(err)
	}
	f.accepted(t, f.review)
	return v, admin
}

// A thread a vendor's member starts is the vendor's own: the vendor's people
// read it, and the client, the client's linguists and another vendor on the
// same job neither read it, count it nor act on it. Sharing it is one-way and
// the vendor's to do; from then on the client reads it under the vendor's name.
func TestIntegrationVendorThreadIsInternalUntilShared(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	other, otherAdmin := f.reviewVendor(t)
	id := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: the product names are a guess"})
	thread := fmt.Sprintf("/api/translations/%d/comments/%d", f.translationID, id)

	// The vendor's own people read it, marked internal, the author by name.
	mine := f.comments(t, f.vAdmin, f.vendor, "admin")
	if len(mine) != 1 || !mine[0].Internal || mine[0].AuthorName == nil || *mine[0].AuthorName != "Vera Vendor" {
		t.Fatalf("the vendor's admin reads %+v, want the internal thread by Vera Vendor", mine)
	}
	if file, editor := f.openThreads(t, f.vAdmin, f.vendor, "admin"); file != 1 || editor != 1 {
		t.Errorf("the vendor counts %d (file) and %d (editor) open threads, want 1 and 1", file, editor)
	}

	// Nobody else does. The client's writes find no such thread; the other
	// vendor's task waits for its step, so its writes stop at the task gate.
	outsiders := []struct {
		label   string
		user    db.User
		tenant  db.Tenant
		role    string
		refusal int
	}{
		{"the client's owner", f.owner, f.client, "owner", http.StatusNotFound},
		{"another vendor on the job", otherAdmin, other, "admin", http.StatusForbidden},
	}
	for _, o := range outsiders {
		if got := f.comments(t, o.user, o.tenant, o.role); len(got) != 0 {
			t.Errorf("%s reads the vendor's internal thread: %+v", o.label, got)
		}
		want(t, o.label+" replies to it", f.as(t, o.user, o.tenant, o.role, "POST", fmt.Sprintf("/api/translations/%d/comments", f.translationID),
			map[string]any{"content": "What is this?", "parent_id": id}), o.refusal)
		want(t, o.label+" resolves it", f.as(t, o.user, o.tenant, o.role, "POST", thread+"/resolve", nil), o.refusal)
		want(t, o.label+" shares it", f.as(t, o.user, o.tenant, o.role, "POST", thread+"/share", nil), o.refusal)
	}
	if file, editor := f.openThreads(t, f.owner, f.client, "owner"); file != 0 || editor != 0 {
		t.Errorf("the client counts %d (file) and %d (editor) open threads, want none", file, editor)
	}

	// Settled inside the vendor, it stays settled: the client cannot reopen it.
	want(t, "the vendor resolves it", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/resolve", nil), http.StatusNoContent)
	want(t, "the client reopens it", f.as(t, f.owner, f.client, "owner", "POST", thread+"/reopen", nil), http.StatusNotFound)
	var resolved bool
	if err := f.pool.QueryRow(context.Background(), `SELECT resolved_at IS NOT NULL FROM segment_comments WHERE id = $1`, id).Scan(&resolved); err != nil {
		t.Fatal(err)
	}
	if !resolved {
		t.Error("the client reopened the vendor's internal thread")
	}
	want(t, "the vendor reopens it", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/reopen", nil), http.StatusNoContent)

	// A reply in it stays internal too.
	f.comment(t, f.vAdmin, f.vendor, "admin", map[string]any{"content": "Ask Vera", "parent_id": id})
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 0 {
		t.Errorf("the client reads a reply in the internal thread: %+v", got)
	}

	// Sharing is for the vendor's admins and project managers: the member's
	// own share is refused and the thread stays internal.
	wantRefused(t, "the member shares it", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/share", nil), "vendor_linguist_comments_off")
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 0 {
		t.Fatalf("the client reads the thread the member could not share: %+v", got)
	}

	// The vendor's admin shares it: the client reads the thread, named as the vendor.
	want(t, "the admin shares it", f.as(t, f.vAdmin, f.vendor, "admin", "POST", thread+"/share", nil), http.StatusNoContent)
	got := f.comments(t, f.owner, f.client, "owner")
	if len(got) != 2 || got[0].Internal || got[0].AuthorName == nil || *got[0].AuthorName != "Vendor One" {
		t.Fatalf("after sharing the client reads %+v, want the thread and its reply by Vendor One", got)
	}
	if file, editor := f.openThreads(t, f.owner, f.client, "owner"); file != 1 || editor != 1 {
		t.Errorf("after sharing the client counts %d and %d open threads, want 1 and 1", file, editor)
	}
	if after := f.comments(t, f.vAdmin, f.vendor, "admin"); len(after) != 2 || after[0].Internal {
		t.Errorf("the vendor still reads the shared thread as internal: %+v", after)
	}
	want(t, "sharing twice", f.as(t, f.vAdmin, f.vendor, "admin", "POST", thread+"/share", nil), http.StatusNotFound)
}

// A reply from a vendor's admin or project manager in a thread the client
// started is an answer to the client: the client reads it at once. A thread
// one of them starts with "share" is the client's to read from the start.
func TestIntegrationVendorManagerAnswersTheClientInTheOpen(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	question := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Is this the product name?"})
	f.comment(t, f.vPM, f.vendor, "project_manager", map[string]any{"content": "Yes, it is", "parent_id": question})
	f.comment(t, f.vAdmin, f.vendor, "admin", map[string]any{"content": "The source has a typo here", "share": true})

	got := f.comments(t, f.owner, f.client, "owner")
	if len(got) != 3 {
		t.Fatalf("the client reads %d comments, want its own, the reply and the shared thread: %+v", len(got), got)
	}
	for _, c := range got {
		if c.Internal {
			t.Errorf("comment %q reads as internal to the client", c.Content)
		}
	}
	// "share" from the client's own people changes nothing: their threads are
	// never internal.
	f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Noted", "share": true})
	if mine := f.comments(t, f.vLing, f.vendor, "linguist"); len(mine) != 4 {
		t.Errorf("the vendor's member reads %d comments, want 4", len(mine))
	}
}

// What a vendor's linguist writes stays with the vendor. Their reply in a
// thread the client reads is read by the vendor's people only, marked
// internal; it reopens nothing and mentions nobody at the client; and they
// can neither share a thread nor start one shared. The client's switch for
// the vendor opens all of it, for what the linguist writes from then on.
func TestIntegrationVendorLinguistReplyStaysWithTheVendor(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	other, otherAdmin := f.reviewVendor(t)
	base := fmt.Sprintf("/api/translations/%d/comments", f.translationID)
	question := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Is this the product name?"})
	reply := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "I think so, please confirm", "parent_id": question})

	// The vendor's people read the reply, marked internal, in the open thread.
	mine := f.comments(t, f.vAdmin, f.vendor, "admin")
	if len(mine) != 2 || mine[0].Internal || mine[1].ID != reply || !mine[1].Internal {
		t.Fatalf("the vendor's admin reads %+v, want the client's question and the internal reply", mine)
	}
	// The client and another vendor on the job read the question alone, and
	// cannot answer a reply they do not read.
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 1 || got[0].ID != question {
		t.Fatalf("the client reads %+v, want its question only", got)
	}
	if got := f.comments(t, otherAdmin, other, "admin"); len(got) != 1 || got[0].ID != question {
		t.Fatalf("another vendor reads %+v, want the client's question only", got)
	}
	want(t, "the client answers the hidden reply", f.as(t, f.owner, f.client, "owner", "POST", base,
		map[string]any{"content": "What?", "parent_id": reply}), http.StatusNotFound)
	// Nor is it found by its id, as the delete preview of an AI tool reads it.
	for label, viewer := range map[string]*int64{"the client": nil, "another vendor": &other.ID} {
		if _, err := f.q.GetCommentOnTranslation(context.Background(), db.GetCommentOnTranslationParams{
			ID: reply, TranslationID: f.translationID, ViewerVendorID: viewer,
		}); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s reads the hidden reply by its id: err %v, want no row", label, err)
		}
	}

	// A reply the client cannot read does not reopen the client's thread.
	want(t, "the client resolves its thread", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("%s/%d/resolve", base, question), nil), http.StatusNoContent)
	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "One more thought", "parent_id": question})
	var resolved bool
	if err := f.pool.QueryRow(context.Background(), `SELECT resolved_at IS NOT NULL FROM segment_comments WHERE id = $1`, question).Scan(&resolved); err != nil {
		t.Fatal(err)
	}
	if !resolved {
		t.Error("a reply the client cannot read reopened the client's thread")
	}

	// Nothing of the linguist's reaches the client: no shared thread, no mention.
	wantRefused(t, "the linguist starts a shared thread", f.as(t, f.vLing, f.vendor, "linguist", "POST", base,
		map[string]any{"content": "The source has a typo", "share": true}), "vendor_linguist_comments_off")
	want(t, "the linguist's reply mentions the client", f.as(t, f.vLing, f.vendor, "linguist", "POST", base,
		map[string]any{"content": fmt.Sprintf("@[user:%d] is this right?", f.owner.ID), "parent_id": question}), http.StatusBadRequest)

	// The vendor's project manager passes the answer on, in the open.
	answer := f.comment(t, f.vPM, f.vendor, "project_manager", map[string]any{"content": "Yes, it is", "parent_id": question})
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 2 || got[1].ID != answer || got[1].Internal {
		t.Fatalf("the client reads %+v, want its question and the manager's answer", got)
	}

	// The client lets the vendor's linguists reach it: what the linguist
	// writes from now on is the client's to read; the earlier replies stay
	// with the vendor.
	f.setLinguistComments(t, true)
	open := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Confirmed with the author", "parent_id": question})
	got := f.comments(t, f.owner, f.client, "owner")
	if len(got) != 3 || got[2].ID != open || got[2].Internal {
		t.Fatalf("with the switch on the client reads %+v, want the linguist's new reply too", got)
	}
	shared := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "The source has a typo", "share": true})
	internal := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: a guess"})
	want(t, "the linguist shares a thread", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("%s/%d/share", base, internal), nil), http.StatusNoContent)
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 5 || got[3].ID != shared || got[4].ID != internal {
		t.Errorf("with the switch on the client reads %+v, want the linguist's two threads too", got)
	}
}

// A thread whose first comment is deleted is shown while it has a live
// reply. A reply only the vendor reads keeps it for the vendor alone: the
// client reads, counts, answers, resolves and reopens nothing of it.
func TestIntegrationDeletedThreadWithOnlyVendorRepliesIsGoneForTheClient(t *testing.T) {
	f := newActingFixture(t)
	base := fmt.Sprintf("/api/translations/%d/comments", f.translationID)
	question := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Is this the product name?"})
	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "I think so", "parent_id": question})
	want(t, "the client deletes its question", f.as(t, f.owner, f.client, "owner", "DELETE", fmt.Sprintf("%s/%d", base, question), nil), http.StatusOK)

	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 0 {
		t.Errorf("the client reads %+v, want nothing of a thread whose only reply it cannot read", got)
	}
	if file, editor := f.openThreads(t, f.owner, f.client, "owner"); file != 0 || editor != 0 {
		t.Errorf("the client counts %d (file) and %d (editor) open threads, want none", file, editor)
	}
	if got := f.comments(t, f.vLing, f.vendor, "linguist"); len(got) != 2 {
		t.Errorf("the vendor reads %+v, want the placeholder and its reply", got)
	}
	if file, editor := f.openThreads(t, f.vLing, f.vendor, "linguist"); file != 1 || editor != 1 {
		t.Errorf("the vendor counts %d (file) and %d (editor) open threads, want 1 and 1", file, editor)
	}

	want(t, "the client replies in the thread it does not see", f.as(t, f.owner, f.client, "owner", "POST", base,
		map[string]any{"content": "Hello?", "parent_id": question}), http.StatusNotFound)
	thread := fmt.Sprintf("%s/%d", base, question)
	resolved := func() bool {
		t.Helper()
		var is bool
		if err := f.pool.QueryRow(context.Background(), `SELECT resolved_at IS NOT NULL FROM segment_comments WHERE id = $1`, question).Scan(&is); err != nil {
			t.Fatal(err)
		}
		return is
	}
	want(t, "the client resolves the thread it does not see", f.as(t, f.owner, f.client, "owner", "POST", thread+"/resolve", nil), http.StatusNotFound)
	if resolved() {
		t.Fatal("the client resolved a thread it does not see")
	}
	want(t, "the vendor resolves it", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/resolve", nil), http.StatusNoContent)
	if !resolved() {
		t.Fatal("the vendor's resolve did not resolve the thread")
	}
	want(t, "the client reopens the thread it does not see", f.as(t, f.owner, f.client, "owner", "POST", thread+"/reopen", nil), http.StatusNotFound)
	if !resolved() {
		t.Fatal("the client reopened a thread it does not see")
	}
	want(t, "the vendor reopens it", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/reopen", nil), http.StatusNoContent)
	if resolved() {
		t.Error("the vendor's reopen did not reopen the thread")
	}
}

// An internal thread mentions nobody outside the vendor: the list offers the
// vendor org only, and the server refuses anyone else. A thread started
// shared mentions the client's people as before.
func TestIntegrationInternalThreadMentionsOnlyTheVendor(t *testing.T) {
	f := newHandInFixture(t)
	f.named(t)
	base := fmt.Sprintf("/api/translations/%d/comments", f.translationID)

	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", base+"/mentionable?internal=true", nil)
	want(t, "the internal mention list", r, http.StatusOK)
	if wantList := fmt.Sprintf(`{"data":[{"kind":"vendor","id":%d,"name":"Vendor One"}]}`, f.vendor.ID); strings.TrimSpace(r.body) != wantList {
		t.Errorf("an internal thread may mention %s, want %s", r.body, wantList)
	}

	toOwner := fmt.Sprintf("@[user:%d] is this right?", f.owner.ID)
	want(t, "an internal thread that mentions the client", f.as(t, f.vLing, f.vendor, "linguist", "POST", base,
		map[string]any{"content": toOwner}), http.StatusBadRequest)
	internal := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": fmt.Sprintf("@[vendor:%d] please check", f.vendor.ID)})
	testutil.WaitFor(t, func() bool { return f.noticeCount(t, f.vPM.ID, f.vendor.ID, "comment_mention") == 1 }, "the vendor PM's mention notice")
	want(t, "an internal reply that mentions the client", f.as(t, f.vAdmin, f.vendor, "admin", "POST", base,
		map[string]any{"content": toOwner, "parent_id": internal}), http.StatusBadRequest)

	// Started shared, the thread reaches the client's owner.
	f.comment(t, f.vPM, f.vendor, "project_manager", map[string]any{"content": toOwner, "share": true})
	testutil.WaitFor(t, func() bool { return f.noticeCount(t, f.owner.ID, f.client.ID, "comment_mention") == 1 }, "the owner's mention notice")
	testutil.Settle()
	var leaked int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications n WHERE n.tenant_id = $1 AND n::text LIKE '%please check%'`, f.client.ID).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d notices in the client's organization quote the internal thread", leaked)
	}
}

// What leaves the app for the client holds no internal thread and no reply
// only a vendor reads: the review file's comments, and the comments an AI
// prompt is given.
func TestIntegrationInternalThreadsStayOutOfExports(t *testing.T) {
	f := newActingFixture(t)
	ctx := context.Background()
	internal := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: a guess"})
	f.comment(t, f.vAdmin, f.vendor, "admin", map[string]any{"content": "Internal: agreed", "parent_id": internal})
	glossary := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Use the glossary"})
	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: which one?", "parent_id": glossary})

	contents := func(viewer *int64) string {
		t.Helper()
		rows, err := f.q.ListCommentsForReviewExport(ctx, db.ListCommentsForReviewExportParams{
			TranslationIds: []int64{f.translationID}, ViewerVendorID: viewer,
		})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.Content)
		}
		return strings.Join(out, " | ")
	}
	if got := contents(nil); got != "Use the glossary" {
		t.Errorf("the client's review file holds %q, want only its own comment", got)
	}
	if got := contents(&f.vendor.ID); got != "Internal: a guess | Internal: agreed | Use the glossary | Internal: which one?" {
		t.Errorf("the vendor's review file holds %q, want its internal thread and reply too", got)
	}
	other := f.otherVendor.ID
	if got := contents(&other); got != "Use the glossary" {
		t.Errorf("another vendor's review file holds %q, want only the client's comment", got)
	}

	rows, err := f.q.ListCommentsByTranslationIDs(ctx, []int64{f.translationID})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Content != "Use the glossary" {
		t.Errorf("an AI prompt is given %+v, want only the client's comment", rows)
	}
}

// A vendor thread written without the shared column, as a server that does
// not know it writes one, is shared: the client goes on reading it.
func TestIntegrationThreadWrittenWithoutTheColumnIsShared(t *testing.T) {
	f := newActingFixture(t)
	if _, err := f.pool.Exec(context.Background(),
		`INSERT INTO segment_comments (translation_id, user_id, content, vendor_tenant_id) VALUES ($1, $2, 'Checked the numbers', $3)`,
		f.translationID, f.vLing.ID, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	got := f.comments(t, f.owner, f.client, "owner")
	if len(got) != 1 || got[0].Content != "Checked the numbers" || got[0].Internal {
		t.Errorf("the client reads %+v, want the thread, not internal", got)
	}
}
