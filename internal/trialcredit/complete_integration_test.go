package trialcredit_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/trialcredit"
	"openloc/pkg/extsdk"
)

// Each way an answer can end is told apart, and every one that used tokens is
// counted, a reply that was cut included.
func TestIntegrationComplete_EndsAndCounts(t *testing.T) {
	for _, tc := range []struct {
		name, stop string
		finish     string
		fails      bool
		// cents: 1000 input tokens cost 0.3, 100 output tokens 0.15; a cut
		// reply reported one output token.
		micros int64
	}{
		{"whole", "end_turn", extsdk.FinishStop, false, 4500},
		{"length limit", "max_tokens", extsdk.FinishLength, false, 4500},
		{"refusal", "refusal", extsdk.FinishBlocked, false, 4500},
		{"cut", "", "", true, 3015},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			acme := testutil.SeedTenant(t, q, "Acme")
			owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
			testutil.SeedSharedTrial(t, q, acme.ID, 1000)
			svc := testutil.FakeBedrockHTTP(t, q, func(w http.ResponseWriter, _ *http.Request) {
				// A length no reply reaches, so a cut one breaks off.
				if tc.stop == "" {
					w.Header().Set("Content-Length", "100000")
				}
				testutil.WriteBedrockStream(t, w, "Bonjour", tc.stop)
			})
			if _, err := svc.SetOn(t.Context(), acme.ID, owner.ID, trialcredit.Translation, true); err != nil {
				t.Fatal(err)
			}
			out, err := svc.Complete(t.Context(), acme.ID, extsdk.CompleteRequest{System: "Translate.", User: "Hello", MaxTokens: 100})
			if (err != nil) != tc.fails {
				t.Fatalf("err = %v, want a failure: %v", err, tc.fails)
			}
			if out.Finish != tc.finish || (!tc.fails && out.Text != "Bonjour") {
				t.Errorf("finish %q, text %q", out.Finish, out.Text)
			}
			var micros int64
			if err := pool.QueryRow(context.Background(), `SELECT ai_credit_translation_spent_micros FROM shared_org_access WHERE tenant_id = $1`, acme.ID).Scan(&micros); err != nil {
				t.Fatal(err)
			}
			if micros != tc.micros {
				t.Errorf("spent %d millionths of a dollar, want %d", micros, tc.micros)
			}
		})
	}
}

// The credit is two budgets of the same limit: turning on the assistant's
// leaves translation off, and each budget counts, stops and turns off on its
// own.
func TestIntegrationTrialCredit_TwoBudgets(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := testutil.TestTrialCredit(t, q)
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	testutil.SeedSharedTrial(t, q, acme.ID, 1000)

	st, err := svc.SetOn(ctx, acme.ID, owner.ID, trialcredit.Assistant, true)
	if err != nil || !st.Assistant.Active() || st.Translation.On || st.Translation.Active() {
		t.Fatalf("assistant on: %+v, %v", st, err)
	}
	// The engines refuse a translation budget that is off, and send nothing.
	_, err = svc.Complete(ctx, acme.ID, extsdk.CompleteRequest{User: "hi", MaxTokens: 10})
	var inactive *trialcredit.InactiveError
	if !errors.As(err, &inactive) || err.Error() != "The trial AI credit for translation is off." {
		t.Fatalf("translation off: err = %v", err)
	}

	if st, err = svc.SetOn(ctx, acme.ID, owner.ID, trialcredit.Translation, true); err != nil || !st.Translation.Active() {
		t.Fatalf("translation on: %+v, %v", st, err)
	}
	// The assistant spends its whole US$10: translation keeps all of its own.
	svc.Count(ctx, acme.ID, trialcredit.Assistant, 4_000_000, 0)
	st = status(t, svc, acme.ID)
	if !st.Assistant.UsedUp() || st.Assistant.SpentCents != 1200 || !st.Translation.Active() || st.Translation.SpentCents != 0 {
		t.Fatalf("assistant used up: %+v", st)
	}
	if got := st.GoneText(trialcredit.Assistant); got != "The trial AI credit is used up." {
		t.Errorf("assistant gone text %q", got)
	}
	// Translation spends a little, then all of its own: the assistant's count stays.
	svc.Count(ctx, acme.ID, trialcredit.Translation, 1_000_000, 0)
	if st = status(t, svc, acme.ID); st.Translation.SpentCents != 300 || st.Assistant.SpentCents != 1200 || !st.Translation.Active() {
		t.Fatalf("translation spent: %+v", st)
	}
	svc.Count(ctx, acme.ID, trialcredit.Translation, 3_000_000, 0)
	if st = status(t, svc, acme.ID); !st.Translation.UsedUp() || st.GoneText(trialcredit.Translation) != "The trial AI credit for translation is used up." {
		t.Fatalf("translation used up: %+v", st)
	}

	// Turning one off leaves the other on.
	if st, err = svc.SetOn(ctx, acme.ID, owner.ID, trialcredit.Assistant, false); err != nil || st.Assistant.On || !st.Translation.On {
		t.Fatalf("assistant off: %+v, %v", st, err)
	}
	if _, err := svc.SetOn(ctx, acme.ID, owner.ID, "chat", true); !errors.Is(err, trialcredit.ErrUnknownUse) {
		t.Errorf("unknown use: err = %v", err)
	}
}
