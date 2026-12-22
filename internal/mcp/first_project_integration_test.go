// The Start page's first-project message, followed over the real protocol:
// every tool it names exists, takes what the message says, and the project at
// the end translates on upload and reviews in one Hybrid step.
package mcp_test

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/aiprompt"
	"openloc/internal/aisetup"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/trialcredit"
)

func TestIntegrationFirstProjectMessage_ToolSequence(t *testing.T) {
	aiprompt.WithStandInDefault(t, aisetup.ReviewPrompt)
	for _, onCredit := range []bool{false, true} {
		name := "own key"
		if onCredit {
			name = "trial AI credit"
		}
		t.Run(name, func(t *testing.T) {
			var router chi.Router
			f := newFixtureWithRouter(t, func(pool *pgxpool.Pool) http.Handler {
				router = apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), testutil.TestTrialCredit(t, db.New(pool)))
				return router
			})
			ctx := context.Background()
			engine := map[string]any{}
			if onCredit {
				testutil.SeedSharedTrial(t, f.q, f.tenantA.ID, 1000)
				if _, err := testutil.TestTrialCredit(t, f.q).SetOn(ctx, f.tenantA.ID, f.ownerA.ID, trialcredit.Translation, true); err != nil {
					t.Fatal(err)
				}
				engine["on_trial_credit"] = true
			} else {
				engine["token_id"] = seedVendorToken(t, f, "claude")
			}

			rec := testutil.DoRequestWithRole(t, router, "POST", "/api/get-started/first-project", nil, f.ownerA.ID, f.tenantA.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusOK)
			var answer struct {
				Data struct {
					Prompt string `json:"prompt"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &answer)
			message := answer.Data.Prompt
			if onCredit {
				if !strings.Contains(message, "on_trial_credit true") || strings.Contains(message, "token_id") {
					t.Fatalf("message = %s", message)
				}
			} else {
				m := regexp.MustCompile(`token_id \d+ and model "([^"]+)"`).FindStringSubmatch(message)
				if m == nil {
					t.Fatalf("message names no key and model: %s", message)
				}
				engine["model"] = m[1]
			}

			s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))
			listed, err := s.ListTools(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			known := map[string]bool{}
			for _, tool := range listed.Tools {
				known[tool.Name] = true
			}
			for _, tool := range regexp.MustCompile(`openloc_\w+`).FindAllString(message, -1) {
				// The attach tool needs an object store behind the server.
				if !known[tool] && tool != "openloc_attach_uploaded_files" {
					t.Errorf("the message names %s, which is not listed", tool)
				}
			}

			ids := map[string]int64{}
			run := func(tool, id string, args map[string]any) {
				t.Helper()
				if !strings.Contains(message, tool) {
					t.Errorf("the message does not name %s", tool)
				}
				out := map[string]any{}
				if isErr, text := callTool(t, s, tool, args, &out); isErr {
					t.Fatalf("%s: %s", tool, text)
				}
				ids[tool] = int64(out[id].(float64))
			}
			var prompts struct {
				Prompts []struct {
					PromptID  int64  `json:"prompt_id"`
					Name      string `json:"name"`
					IsDefault bool   `json:"is_default"`
				} `json:"prompts"`
			}
			if isErr, text := callTool(t, s, "openloc_list_ai_prompts", map[string]any{}, &prompts); isErr {
				t.Fatal(text)
			}
			prompt := func(name string) int64 {
				for _, p := range prompts.Prompts {
					if p.IsDefault && p.Name == name && strings.Contains(message, `"`+name+`"`) {
						return p.PromptID
					}
				}
				t.Fatalf("no built-in prompt %q in the list and the message", name)
				return 0
			}
			withEngine := func(name, purpose, promptName string) map[string]any {
				args := map[string]any{"name": name, "purpose": purpose, "system_prompt_id": prompt(promptName)}
				for k, v := range engine {
					args[k] = v
				}
				return args
			}
			run("openloc_create_ai_engine", "ai_engine_id", withEngine("AI translation", "mt", "Default"))
			run("openloc_create_mt_router", "mt_router_id", map[string]any{"name": "AI translation", "default_ai_engine_id": ids["openloc_create_ai_engine"]})
			run("openloc_create_ai_engine", "ai_engine_id", withEngine("AI review", "qe_ape", "Default QE+APE"))
			run("openloc_create_ai_router", "ai_router_id", map[string]any{"name": "AI review", "default_ai_engine_id": ids["openloc_create_ai_engine"]})
			run("openloc_create_step_definition", "step_definition_id", map[string]any{"name": "AI review", "step_type": "hybrid", "ai_router_id": ids["openloc_create_ai_router"]})
			run("openloc_create_workflow", "workflow_id", map[string]any{"name": "AI translation", "step_definition_ids": []int64{ids["openloc_create_step_definition"]}})
			run("openloc_create_template", "template_id", map[string]any{"name": "AI translation", "workflow_id": ids["openloc_create_workflow"], "mt_router_id": ids["openloc_create_mt_router"], "mt_on_upload": true})
			run("openloc_create_project", "project_id", map[string]any{"name": "First", "source_language": "en", "target_languages": []string{"de"}, "template_id": ids["openloc_create_template"]})

			var onUpload bool
			var routerID int64
			var steps string
			if err := f.pool.QueryRow(ctx, `
				SELECT sp.mt_on_upload, sp.mt_router_id,
				       (SELECT string_agg(ws.step_type, ',') FROM workflow_steps ws WHERE ws.settings_profile_id = sp.id)
				FROM projects p JOIN settings_profiles sp ON sp.id = p.settings_profile_id
				WHERE p.id = $1 AND p.tenant_id = $2`, ids["openloc_create_project"], f.tenantA.ID).Scan(&onUpload, &routerID, &steps); err != nil {
				t.Fatal(err)
			}
			if !onUpload || routerID != ids["openloc_create_mt_router"] || steps != "hybrid" {
				t.Errorf("project: MT on upload %v, router %d, steps %q", onUpload, routerID, steps)
			}
		})
	}
}

// An engine runs on the trial AI credit only while the organization has it on
// for translation, and never beside a key.
func TestIntegrationMCPCreateAIEngine_OnTrialCredit(t *testing.T) {
	var credit *trialcredit.Service
	f := newFixtureWithRouter(t, func(pool *pgxpool.Pool) http.Handler {
		credit = testutil.TestTrialCredit(t, db.New(pool))
		return apptest.NewTestRouterWithTrialCredit(pool, testutil.TestAICatalog(pool), credit)
	})
	ctx := context.Background()
	create := func(s db.User, tenantID int64, extra map[string]any) (bool, string) {
		args := map[string]any{"name": "E", "purpose": "mt", "on_trial_credit": true}
		session := connect(t, f.url, writeToken(t, f, tenantID, s.ID))
		var prompts struct {
			Prompts []struct {
				PromptID int64 `json:"prompt_id"`
			} `json:"prompts"`
		}
		if isErr, text := callTool(t, session, "openloc_list_ai_prompts", map[string]any{"purpose": "mt"}, &prompts); isErr {
			t.Fatal(text)
		}
		args["system_prompt_id"] = prompts.Prompts[0].PromptID
		for k, v := range extra {
			args[k] = v
		}
		return callTool(t, session, "openloc_create_ai_engine", args, nil)
	}
	testutil.SeedSharedTrial(t, f.q, f.tenantA.ID, 1000)
	if isErr, text := create(f.ownerA, f.tenantA.ID, nil); !isErr || !strings.Contains(text, "trial AI credit") {
		t.Errorf("credit off: %v %s", isErr, text)
	}
	if _, err := credit.SetOn(ctx, f.tenantA.ID, f.ownerA.ID, trialcredit.Translation, true); err != nil {
		t.Fatal(err)
	}
	if isErr, text := create(f.ownerA, f.tenantA.ID, map[string]any{"token_id": 1}); !isErr || !strings.Contains(text, "not both") {
		t.Errorf("with a key: %v %s", isErr, text)
	}
	if isErr, text := create(f.ownerB, f.tenantB.ID, nil); !isErr || !strings.Contains(text, "trial AI credit") {
		t.Errorf("another organization's credit: %v %s", isErr, text)
	}
	if isErr, text := create(f.ownerA, f.tenantA.ID, nil); isErr {
		t.Errorf("credit on: %s", text)
	}
	testutil.Exec(t, f.pool, `UPDATE shared_org_access SET ai_credit_translation_on = false WHERE tenant_id = $1`, f.tenantA.ID)
	if isErr, text := create(f.ownerA, f.tenantA.ID, nil); !isErr || !strings.Contains(text, "trial AI credit") {
		t.Errorf("credit for the assistant alone: %v %s", isErr, text)
	}
}
