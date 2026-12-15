package chat_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/chat"
	"openloc/internal/testutil"
)

// A conversation belongs to the user who started it, not to the org. A
// colleague in the same org sees none of it: not in the list, not its
// messages, and cannot delete it. The owner's own list and delete are the
// positive control.
func TestIntegrationChatConversation_ColleagueCannotListReadOrDelete(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "hi", StopReason: "end_turn"}})
	ctx := context.Background()
	colleague := testutil.SeedUserWithRole(t, f.q, f.tenantA.ID, "chat-colleague@test.com", "pass", "owner")

	rec := f.do(t, http.MethodPost, "/api/chat", `{"message":"hello"}`, f.ownerA, f.tenantA.ID)
	convID := turnOf(sseEvents(t, rec.Body.String())).conversationID
	if convID == 0 {
		t.Fatalf("no conversation created: %s", rec.Body.String())
	}
	convPath := fmt.Sprintf("/api/chat/conversations/%d", convID)

	// exists reads the row straight from the table, whatever the user or org.
	exists := func(t *testing.T) bool {
		t.Helper()
		var n int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM chat_conversations WHERE id = $1`, convID).Scan(&n); err != nil {
			t.Fatalf("count chat_conversations: %v", err)
		}
		return n == 1
	}
	listed := func(t *testing.T, user int) []int64 {
		t.Helper()
		who := f.ownerA
		if user == 1 {
			who = colleague
		}
		rec := f.do(t, http.MethodGet, "/api/chat/conversations", "", who, f.tenantA.ID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var ids []int64
		for _, c := range testutil.DecodeData[[]struct {
			ID int64 `json:"id"`
		}](t, rec) {
			ids = append(ids, c.ID)
		}
		return ids
	}

	if ids := listed(t, 1); len(ids) != 0 {
		t.Errorf("colleague lists conversations %v, want none", ids)
	}
	rec = f.do(t, http.MethodGet, convPath+"/messages", "", colleague, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	rec = f.do(t, http.MethodDelete, convPath, "", colleague, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	if !exists(t) {
		t.Fatal("a colleague's DELETE removed the conversation")
	}

	if ids := listed(t, 0); len(ids) != 1 || ids[0] != convID {
		t.Errorf("owner lists %v, want [%d]", ids, convID)
	}
	rec = f.do(t, http.MethodDelete, convPath, "", f.ownerA, f.tenantA.ID)
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if exists(t) {
		t.Error("owner's DELETE returned 204 but the conversation row is still there")
	}
}
