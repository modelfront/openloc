package portal_test

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/notification"
	"openloc/internal/portal"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/worker"
)

// mailSpy records the notice emails.
type mailSpy struct {
	mu   sync.Mutex
	sent []string // "to: subject"
}

func (s *mailSpy) SendEmail(_ context.Context, to, subject string, _ emaillayout.Email) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, to+": "+subject)
	return nil
}

func (s *mailSpy) to(addr string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.sent {
		if strings.HasPrefix(m, addr+": ") {
			out = append(out, m)
		}
	}
	return out
}

// withNotices sends the fixture's notices, from the API and from f.run, as
// the server does.
func (f *fixture) withNotices() *mailSpy {
	f.t.Helper()
	spy := &mailSpy{}
	f.notif = notification.NewService(f.q, spy)
	f.router = apptest.NewTestRouterWithNotificationService(f.pool, f.queue, f.store, f.notif)
	return spy
}

// notices lists the event types of a user's notifications, oldest first.
func (f *fixture) notices(userID int64) []string {
	f.t.Helper()
	rows, err := f.pool.Query(context.Background(),
		`SELECT event_type FROM notifications WHERE tenant_id = $1 AND user_id = $2 ORDER BY id`, f.tenant, userID)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var typ string
		if err := rows.Scan(&typ); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, typ)
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// A request of two files in two languages tells its customer once, when the
// last translation is done, by bell and email.
func TestIntegrationPortalOneNoticePerRequest(t *testing.T) {
	f := newFixture(t)
	spy := f.withNotices()
	f.enable(nil)

	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file."), txt("b.txt", "Second file.")}, []string{"fr", "de"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()

	if got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil)); got.Status != "done" {
		t.Fatalf("request status %q, want done", got.Status)
	}
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if got := spy.to("req@portal.test"); len(got) != 1 {
		t.Fatalf("customer emails = %v, want one", got)
	}
	if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND link_path = $2`, f.req, path("/projects/%d", id)); n != 1 {
		t.Fatal("the notice should open the request")
	}
	if n := f.count(`SELECT count(*) FROM projects WHERE id = $1 AND portal_notified_at IS NOT NULL`, id); n != 1 {
		t.Fatal("the request should record that its customer was told")
	}
}

// A language that fails sends no notice of its own: the one notice comes when
// the other languages are done, and says how many failed. Editing a finished
// translation in the CAT editor and completing it again sends nothing more.
func TestIntegrationPortalOneNoticeCountsFailures(t *testing.T) {
	f := newFixture(t)
	spy := f.withNotices()
	f.enable(nil)
	// German goes to an engine without a key: it fails for good.
	keyless := testutil.SeedMTEngine(t, f.q, f.tenant, "Keyless", "deepl").ID
	testutil.AssertStatus(t, f.as(f.owner, "owner", "PUT", path("/api/mt-routers/%d", f.router2ID), map[string]any{
		"name":    "Portal router",
		"default": map[string]any{"mt_engine_id": f.mockEngine},
		"rules":   []map[string]any{{"target_lang": "de", "mt_engine_id": keyless}},
	}), http.StatusOK)

	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file."), txt("b.txt", "Second file.")}, []string{"fr", "de"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.runAllowingFailures()

	got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil))
	if got.Status != "failed" {
		t.Fatalf("request status %q, want failed", got.Status)
	}
	if n := f.count(`SELECT count(*) FROM jobs j JOIN files fl ON fl.id = j.file_id WHERE fl.project_id = $1 AND j.status = 'failed'`, id); n != 2 {
		t.Fatalf("%d failed jobs, want the two German ones", n)
	}
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if got := spy.to("req@portal.test"); len(got) != 1 {
		t.Fatalf("customer emails = %v, want one", got)
	}
	if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND body_preview LIKE '2 of 4 translations%'`, f.req); n != 1 {
		t.Fatal("the notice should say 2 of 4 translations failed")
	}

	// The customer edits a finished French translation and completes it.
	r := f.editorRefs(id, "fr")
	testutil.AssertStatus(t, f.asReq("PUT", path("/api/files/%d/translations/%d", r.file, r.translation),
		map[string]any{"human_text": "Bonjour."}), http.StatusOK)
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/workflow/advance", r.job), nil), http.StatusOK)
	testutil.AssertStatus(t, f.asReq("POST", path("/api/jobs/%d/complete", r.job), nil), http.StatusOK)
	if got := f.notices(f.req); len(got) != 1 {
		t.Fatalf("customer notices after an edit = %v, want still one", got)
	}
}

// A send stores its files one at a time, and a fast worker may finish the
// first file's jobs before the second file is stored. The notice waits for
// the whole send and counts every file.
func TestIntegrationPortalNoticeWaitsForTheWholeSend(t *testing.T) {
	f := newFixture(t)
	spy := f.withNotices()
	f.enable(nil)
	f.queue.inline = func(p worker.PipelinePayload) { f.runJob(p, false) }

	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file."), txt("b.txt", "Second file.")}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID

	if got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil)); got.Status != "done" {
		t.Fatalf("request status %q, want done", got.Status)
	}
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND body_preview LIKE 'All 2 translations%'`, f.req); n != 1 {
		t.Fatal("the notice should count both files' translations")
	}
	if got := spy.to("req@portal.test"); len(got) != 1 {
		t.Fatalf("customer emails = %v, want one", got)
	}
}

// A language stopped while it waited in the queue, and a language no engine
// translates, end like a failed one: the request still sends its one notice,
// counting them as failed.
func TestIntegrationPortalNoticeCountsStoppedAndUnroutedLanguages(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(f *fixture, id int64)
	}{
		{"stopped in the queue", func(f *fixture, id int64) {
			if _, err := f.pool.Exec(context.Background(), `UPDATE jobs SET stop_requested_at = now()
				WHERE target_language = 'de' AND file_id IN (SELECT id FROM files WHERE project_id = $1)`, id); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"no engine for the language", func(f *fixture, _ int64) {
			testutil.AssertStatus(f.t, f.as(f.owner, "owner", "PUT", path("/api/mt-routers/%d", f.router2ID), map[string]any{
				"name":  "Portal router",
				"rules": []map[string]any{{"target_lang": "fr", "mt_engine_id": f.mockEngine}},
			}), http.StatusOK)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.withNotices()
			f.enable(nil)
			rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file.")}, []string{"fr", "de"})
			testutil.AssertStatus(t, rec, http.StatusCreated)
			id := decodeRequest(t, rec).ID
			tc.setup(f, id)
			f.runAllowingFailures()

			if got := decodeRequest(t, f.asReq("GET", path("/api/portal/requests/%d", id), nil)); got.Status != "failed" {
				t.Fatalf("request status %q, want failed", got.Status)
			}
			if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
				t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
			}
			if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND body_preview LIKE '1 of 2 translations%'`, f.req); n != 1 {
				t.Fatal("the notice should say 1 of 2 translations failed")
			}
		})
	}
}

// A draft sent with its languages runs file by file, like a new request: the
// notice waits for the whole send and counts every file.
func TestIntegrationPortalNoticeWaitsForADraftSend(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "First file."), txt("b.txt", "Second file.")))
	f.queue.inline = func(p worker.PipelinePayload) { f.runJob(p, false) }

	rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND body_preview LIKE 'All 2 translations%'`, f.req); n != 1 {
		t.Fatal("the notice should count both files' translations")
	}
}

// A send whose every language fails before it runs (none could be queued)
// has no job left to settle: the end of the send tells the customer.
func TestIntegrationPortalNoticeWhenNothingCouldRun(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	f.queue.failLang = "fr"

	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file.")}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if n := f.count(`SELECT count(*) FROM notifications WHERE user_id = $1 AND body_preview LIKE '1 of 1 translations%'`, f.req); n != 1 {
		t.Fatal("the notice should say the translation failed")
	}
}

// A send whose process died never closes its hold. The sweep closes a hold
// older than any send, and the request then tells its customer; a recent
// hold, a send that may still be storing files, stays.
func TestIntegrationPortalSendSweepFreesADeadSend(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	rec := f.uploadFiles([]testutil.UploadFile{txt("a.txt", "First file.")}, []string{"fr"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	hold := func(age string) {
		if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET portal_sends_open = 1,
			portal_send_opened_at = now() - $2::interval WHERE id = $1`, id, age); err != nil {
			t.Fatal(err)
		}
	}
	sweep := func() {
		if err := portal.NewSendSweeper(f.q, portal.NewNotifier(f.q, f.notif.Send)).HandleSweep(context.Background(), nil); err != nil {
			t.Fatal(err)
		}
	}

	// A send still storing files: its jobs finish, nothing is sent.
	hold("5 minutes")
	f.run()
	sweep()
	if got := f.notices(f.req); len(got) != 0 {
		t.Fatalf("customer notices while a send is open = %v, want none", got)
	}

	// The same send, long dead.
	hold("2 hours")
	sweep()
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices after the sweep = %v, want one %s", got, notification.EventPortalRequestReady)
	}
	if n := f.count(`SELECT portal_sends_open FROM projects WHERE id = $1`, id); n != 0 {
		t.Fatalf("%d sends left open, want the dead one closed", n)
	}
}

// A draft sent with a language that cannot be queued marks it failed before
// the send ends, so the end of the send tells the customer.
func TestIntegrationPortalNoticeWhenADraftCouldNotRun(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "First file.")))
	f.queue.failLang = "fr"

	rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices = %v, want one %s", got, notification.EventPortalRequestReady)
	}
}

// Two sends may store files in one request at once, for example two adds. The
// notice waits until the last of them ends, not the first.
func TestIntegrationPortalNoticeWaitsForEveryOpenSend(t *testing.T) {
	f := newFixture(t)
	f.withNotices()
	f.enable(nil)
	d := decodeRequest(t, f.draft(txt("a.txt", "First file.")))
	// Another send of this request is still storing its files.
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET portal_sends_open = 1, portal_send_opened_at = now() WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}
	f.queue.inline = func(p worker.PipelinePayload) { f.runJob(p, false) }

	rec := f.asReq("POST", path("/api/portal/requests/%d/send", d.ID), map[string]any{"source": "en", "targets": []string{"fr"}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := f.notices(f.req); len(got) != 0 {
		t.Fatalf("customer notices while another send is open = %v, want none", got)
	}

	// The other send ends: it closes its count and checks the request.
	ctx := context.Background()
	if err := f.q.ClosePortalSend(ctx, db.ClosePortalSendParams{ID: d.ID, TenantID: f.tenant}); err != nil {
		t.Fatal(err)
	}
	portal.NewNotifier(f.q, f.notif.Send).ProjectSettled(ctx, f.tenant, d.ID)
	if got := f.notices(f.req); len(got) != 1 || got[0] != string(notification.EventPortalRequestReady) {
		t.Fatalf("customer notices after the last send = %v, want one %s", got, notification.EventPortalRequestReady)
	}
}
