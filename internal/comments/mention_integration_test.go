// @mentions in segment comments: who may be mentioned, the names a reader
// sees, and who hears about a mention or a reply.
package comments_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/comments"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type mentionFixture struct {
	pool                         *pgxpool.Pool
	q                            db.Querier
	router                       chi.Router
	outbox                       *notification.Outbox
	tenant                       db.Tenant
	owner, admin, pm, ling, idle db.User
	// Another org, with a vendor org of its own: never mentionable here.
	other       db.Tenant
	otherOwner  db.User
	otherVendor db.Tenant
	project     db.Project
	job         db.Job
	seg         db.Segment
	tr          db.Translation
}

func newMentionFixture(t *testing.T) (mentionFixture, func()) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	f := mentionFixture{pool: pool, q: q}
	f.router, f.outbox = apptest.NewTestRouterWithNotifications(pool, nil, nil)
	f.tenant = testutil.SeedTenant(t, q, "MentionCo")
	f.owner = testutil.SeedUserWithRole(t, q, f.tenant.ID, "owner@mention.test", "pass", "owner")
	f.admin = testutil.SeedUserWithRole(t, q, f.tenant.ID, "admin@mention.test", "pass", "admin")
	f.pm = testutil.SeedUserWithRole(t, q, f.tenant.ID, "pm@mention.test", "pass", "project_manager")
	f.ling = testutil.SeedUserWithRole(t, q, f.tenant.ID, "ling@mention.test", "pass", "linguist")
	f.idle = testutil.SeedUserWithRole(t, q, f.tenant.ID, "idle@mention.test", "pass", "linguist")
	f.other = testutil.SeedTenant(t, q, "OtherCo")
	f.otherOwner = testutil.SeedUserWithRole(t, q, f.other.ID, "owner@other.test", "pass", "owner")
	f.otherVendor = testutil.SeedVendorTenant(t, q, f.other.ID, "Other Vendor")
	for id, name := range map[int64]string{f.otherOwner.ID: "Otto Other", f.owner.ID: "Olga Owner", f.admin.ID: "Ada Admin", f.pm.ID: "Pia Pm", f.ling.ID: "Lena Ling", f.idle.ID: "Ivo Idle"} {
		if _, err := pool.Exec(context.Background(), `UPDATE users SET name = $1 WHERE id = $2`, name, id); err != nil {
			t.Fatal(err)
		}
	}
	f.project = testutil.SeedProject(t, q, f.tenant.ID, "Mention project", "en", []string{"de"})
	file := testutil.SeedFile(t, q, f.project.ID, "guide.txt", db.FileFormatTxt)
	f.job = testutil.SeedJob(t, q, file.ID, "de")
	testutil.SeedJobStep(t, q, f.project.SettingsProfileID, f.job.ID, &f.ling.ID)
	f.seg = testutil.SeedSegment(t, q, file.ID, "Hello world", 0)
	f.tr = testutil.SeedTranslation(t, q, f.seg.ID, "de", db.TranslationStatusNeedsReview)
	return f, cleanup
}

func (f mentionFixture) post(t *testing.T, user db.User, role string, body map[string]any) int64 {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID), body, user.ID, f.tenant.ID, role)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var out struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	return out.Data.ID
}

type notice struct {
	UserID    int64
	EventType string
	LinkPath  string
	Preview   string
}

// notices reads the notifications the tenant's people got, after waiting
// until at least want of them landed (they are sent detached).
func (f mentionFixture) notices(t *testing.T, want int) []notice {
	t.Helper()
	var out []notice
	read := func() bool {
		rows, err := f.pool.Query(context.Background(),
			`SELECT user_id, event_type, COALESCE(link_path, ''), body_preview FROM notifications WHERE tenant_id = $1 ORDER BY id`, f.tenant.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out = out[:0]
		for rows.Next() {
			var n notice
			if err := rows.Scan(&n.UserID, &n.EventType, &n.LinkPath, &n.Preview); err != nil {
				t.Fatal(err)
			}
			out = append(out, n)
		}
		return len(out) >= want
	}
	testutil.WaitFor(t, read, fmt.Sprintf("%d notifications", want))
	testutil.Settle()
	read()
	return out
}

// The people a comment may mention: the org's managers and the linguists on
// the segment's job, not a linguist of the org who has no task on it.
func TestIntegrationCommentMentionable(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()

	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/translations/%d/comments/mentionable", f.tr.ID), nil, f.ling.ID, f.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []struct {
			Kind string `json:"kind"`
			ID   int64  `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	var names []string
	for _, m := range out.Data {
		if m.Kind != "user" {
			t.Errorf("only people work on this job, got %+v", m)
		}
		names = append(names, m.Name)
	}
	want := []string{"Ada Admin", "Lena Ling", "Olga Owner", "Pia Pm"}
	if !slices.Equal(names, want) {
		t.Fatalf("mentionable: want %v (not another org's people or vendors), got %v", want, names)
	}

	// Another org reaches neither the list nor the segment.
	rec = testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/translations/%d/comments/mentionable", f.tr.ID), nil, f.otherOwner.ID, f.other.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}

// A token naming another org's person or vendor is refused and notifies no
// one, in any org; one already stored (written before, or by a direct API
// call that bypassed the list) shows no name.
func TestIntegrationCommentMentionOtherOrg(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()
	ctx := context.Background()

	for _, token := range []string{fmt.Sprintf("@[user:%d]", f.otherOwner.ID), fmt.Sprintf("@[vendor:%d]", f.otherVendor.ID)} {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID),
			map[string]any{"content": token + " look"}, f.owner.ID, f.tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	testutil.Settle()
	var n int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("a refused mention notified %d people", n)
	}

	if _, err := f.q.CreateComment(ctx, db.CreateCommentParams{TranslationID: f.tr.ID, UserID: &f.owner.ID,
		Content: fmt.Sprintf("@[user:%d] @[vendor:%d]", f.otherOwner.ID, f.otherVendor.ID)}); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID), nil, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if body := rec.Body.String(); strings.Contains(body, "Otto Other") || strings.Contains(body, "Other Vendor") {
		t.Fatalf("another org's names leaked through stored tokens: %s", body)
	}
}

// A mention notifies that person, with a link to the comment in the editor
// and the comment's text with names, never the stored token. The reader sees
// the mention by name. Someone who does not work on the segment cannot be
// mentioned.
func TestIntegrationCommentMentionNotifies(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()

	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID),
		map[string]any{"content": fmt.Sprintf("@[user:%d] look", f.idle.ID)}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	rec = testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID),
		map[string]any{"content": fmt.Sprintf("@[user:%d] please check the term", f.ling.ID)}, f.owner.ID, f.tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			ID       int64 `json:"id"`
			Mentions []struct {
				Kind string `json:"kind"`
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"mentions"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	id := created.Data.ID
	if m := created.Data.Mentions; len(m) != 1 || m[0].Kind != "user" || m[0].ID != f.ling.ID || m[0].Name != "Lena Ling" {
		t.Fatalf("the created comment must name its mention: %+v", m)
	}
	got := f.notices(t, 1)
	if len(got) != 1 {
		t.Fatalf("want one notice, to the linguist: %+v", got)
	}
	n := got[0]
	wantLink := fmt.Sprintf("/projects/%d/jobs/%d/edit?seg=%d&comment=%d", f.project.ID, f.job.ID, f.seg.ID, id)
	if n.UserID != f.ling.ID || n.EventType != "comment_mention" || n.LinkPath != wantLink {
		t.Fatalf("notice: want comment_mention to the linguist at %s, got %+v", wantLink, n)
	}
	if !strings.Contains(n.Preview, "@Lena Ling please check the term") || strings.Contains(n.Preview, "@[user:") {
		t.Errorf("the preview must quote the comment with names: %q", n.Preview)
	}
	if mails := f.outbox.For("ling@mention.test"); len(mails) != 1 || !strings.Contains(mails[0].Body, "@Lena Ling please check the term") {
		t.Errorf("the linguist must get one email quoting the comment, got %+v", mails)
	}

	rec = testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/translations/%d/comments", f.tr.ID), nil, f.admin.ID, f.tenant.ID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct {
		Data []struct {
			Mentions []struct {
				Kind string `json:"kind"`
				ID   int64  `json:"id"`
				Name string `json:"name"`
			} `json:"mentions"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &list)
	if len(list.Data) != 1 || len(list.Data[0].Mentions) != 1 || list.Data[0].Mentions[0].Name != "Lena Ling" {
		t.Fatalf("the comment must list its mention by name: %+v", list.Data)
	}
}

// A reply tells the people who wrote in the thread, once each, never its
// own author; someone the reply mentions gets the mention notice only; someone
// who no longer works on the segment hears nothing.
func TestIntegrationCommentReplyNotifiesThread(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()
	ctx := context.Background()

	root := f.post(t, f.owner, "owner", map[string]any{"content": "Is this right?"})
	f.post(t, f.pm, "project_manager", map[string]any{"content": "I think so", "parent_id": root})
	last := f.post(t, f.ling, "linguist", map[string]any{"content": "Checking", "parent_id": root})
	// Each reply tells the people who wrote before it, never its own author:
	// the owner hears twice, the pm once (of the linguist's reply), the
	// linguist not at all.
	perUser := map[int64]int{}
	for _, n := range f.notices(t, 3) {
		if n.EventType != "comment_reply" {
			t.Fatalf("phase 1 sends reply notices only: %+v", n)
		}
		perUser[n.UserID]++
		// The notice opens the reply itself, not the thread's first comment.
		if wantLink := fmt.Sprintf("/projects/%d/jobs/%d/edit?seg=%d&comment=%d", f.project.ID, f.job.ID, f.seg.ID, last); n.UserID == f.pm.ID && n.LinkPath != wantLink {
			t.Errorf("the pm's notice must link to the linguist's reply %s, got %s", wantLink, n.LinkPath)
		}
	}
	if perUser[f.owner.ID] != 2 || perUser[f.pm.ID] != 1 || perUser[f.ling.ID] != 0 || len(perUser) != 2 {
		t.Fatalf("reply notices per person: want owner 2, pm 1, none to the authors themselves; got %v", perUser)
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM notifications WHERE tenant_id = $1`, f.tenant.ID); err != nil {
		t.Fatal(err)
	}
	// The linguist loses the task.
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET assigned_to = NULL WHERE job_id = $1`, f.job.ID); err != nil {
		t.Fatal(err)
	}

	f.post(t, f.admin, "admin", map[string]any{"content": fmt.Sprintf("@[user:%d] fixed", f.pm.ID), "parent_id": root})
	got := f.notices(t, 2)
	byUser := map[int64]string{}
	for _, n := range got {
		if _, dup := byUser[n.UserID]; dup {
			t.Errorf("user %d heard twice: %+v", n.UserID, got)
		}
		byUser[n.UserID] = n.EventType
	}
	want := map[int64]string{f.owner.ID: "comment_reply", f.pm.ID: "comment_mention"}
	if len(byUser) != len(want) || byUser[f.owner.ID] != want[f.owner.ID] || byUser[f.pm.ID] != want[f.pm.ID] {
		t.Fatalf("want the owner told of the reply and the pm of the mention (not the author, not the unassigned linguist), got %+v", got)
	}
}

// The Comments email mute stops the email; the bell still rings.
func TestIntegrationCommentMentionEmailMute(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()

	rec := testutil.DoRequestWithRole(t, f.router, "PUT", "/api/notification-preferences",
		map[string]any{"email_comments": false}, f.ling.ID, f.tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)

	f.post(t, f.owner, "owner", map[string]any{"content": fmt.Sprintf("@[user:%d] hi", f.ling.ID)})
	if got := f.notices(t, 1); len(got) != 1 || got[0].UserID != f.ling.ID {
		t.Fatalf("the bell must still ring: %+v", got)
	}
	if mails := f.outbox.For("ling@mention.test"); len(mails) != 0 {
		t.Errorf("a muted person must get no email, got %d", len(mails))
	}
}

// cancelAfterCreate is the app's querier, except that the request is
// cancelled the moment the comment row is written, as when the client closes
// the tab right after posting.
type cancelAfterCreate struct {
	db.Querier
	cancel context.CancelFunc
}

func (c cancelAfterCreate) CreateComment(ctx context.Context, arg db.CreateCommentParams) (db.SegmentComment, error) {
	row, err := c.Querier.CreateComment(ctx, arg)
	c.cancel()
	return row, err
}

// A comment that is saved still notifies the people it mentions when the
// client leaves right after posting.
func TestIntegrationCommentMentionSurvivesCancelledRequest(t *testing.T) {
	f, cleanup := newMentionFixture(t)
	defer cleanup()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var sent []notification.Event
	svc := comments.NewService(cancelAfterCreate{Querier: f.q, cancel: cancel}).
		WithNotifier(func(_ context.Context, e notification.Event) { sent = append(sent, e) })

	if _, err := svc.Create(ctx, f.tenant.ID, f.owner.ID, f.tr.ID, comments.NewComment{
		Content: fmt.Sprintf("@[user:%d] please look", f.ling.ID),
	}); err != nil {
		t.Fatal(err)
	}
	if ctx.Err() == nil {
		t.Fatal("the request context was not cancelled: the test proves nothing")
	}
	if len(sent) != 1 || sent[0].RecipientID != f.ling.ID || sent[0].Type != notification.EventCommentMention {
		t.Fatalf("the mention must be sent although the request was cancelled: %+v", sent)
	}
}
