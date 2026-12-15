package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
)

// The member a platform operator logs in as, in the identity tests' org.
const (
	testMemberUserID = int64(43)
	testMemberEmail  = "member@acme.example.com"
)

// An operator logged in as a member: the session is the member's, so the
// notice names the operator as user_email (who was driving) and the member as
// impersonating_user_email (whose account it was).
func TestProxyLoginAsUserNamesTheOperatorAndTheMember(t *testing.T) {
	hb := newFakeHoneybadger(t)
	p := testProxy(hb.URL)

	token, err := auth.GenerateUserImpersonationToken(auth.Session{}, testOperatorUserID, testMemberUserID, testOrgTenantID, "linguist", testProxyJWTSecret, time.Hour)
	if err != nil {
		t.Fatalf("signing token: %v", err)
	}
	postNoticeAs(t, p, token, `{"error": {"class": "Error", "message": "x"}}`)

	ctx := noticeContext(t, hb)
	if ctx["user_email"] != testOperatorEmail {
		t.Errorf("user_email = %v, want the operator", ctx["user_email"])
	}
	if ctx["impersonating_user_email"] != testMemberEmail {
		t.Errorf("impersonating_user_email = %v, want the member", ctx["impersonating_user_email"])
	}
	if ctx["user_id"] != "43" || ctx["impersonating"] != true {
		t.Errorf("user_id = %v, impersonating = %v, want the member's id and true", ctx["user_id"], ctx["impersonating"])
	}
}

// The server-side notice of the same session names both too, and every log
// line of it carries the operator's id.
func TestLoginAsUserNoticeAndLogsNameTheOperator(t *testing.T) {
	rec := errtracktest.Install(t)
	buf := captureLogs(t)

	deps := Deps{Queries: testIdentityQuerier()}
	r := testRouter(t, func(r chi.Router) {
		r.Group(func(r chi.Router) {
			r.Use(func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
					claims := &auth.Claims{TenantID: testOrgTenantID, UserID: testMemberUserID, RealUserID: testOperatorUserID,
						AsUserID: testMemberUserID, Role: "linguist", Impersonated: true}
					ctx := auth.WithUserEmail(auth.WithClaims(req.Context(), claims), testMemberEmail)
					next.ServeHTTP(w, req.WithContext(ctx))
				})
			})
			r.Use(attachIdentity(deps))
			r.Get("/api/secure", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
			})
		})
	})
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/secure", nil))

	n := rec.One(t)
	if n.Context[errtrack.ContextUserEmail] != testOperatorEmail {
		t.Errorf("user_email = %v, want the operator", n.Context[errtrack.ContextUserEmail])
	}
	if n.Context[errtrack.ContextImpersonatingUserEmail] != testMemberEmail {
		t.Errorf("impersonating_user_email = %v, want the member", n.Context[errtrack.ContextImpersonatingUserEmail])
	}
	lines := decodeLines(t, buf)
	if len(lines) == 0 {
		t.Fatal("no log lines")
	}
	for _, line := range lines {
		if line["openloc.labels.operator_user_id"] != "42" {
			t.Errorf("log line without the operator's id: %v", line)
		}
	}
}
