package getstarted

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/aisetup"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// AISetup is the organization's AI translation (aisetup.Service): Ensure
// prepares it, NewSetup says what the assistant makes one with. Both answer
// aisetup.ErrNoAI when there is nothing to translate with, and
// aisetup.ErrNoModel when the key's vendor lists no model now.
type AISetup interface {
	Ensure(ctx context.Context, tenantID int64) (db.Template, error)
	NewSetup(ctx context.Context, tenantID int64) (src aisetup.Source, model string, made bool, err error)
}

// FirstProject is what POST /api/get-started/first-project answers: the
// prompt the person sends to the assistant.
type FirstProject struct {
	Prompt string `json:"prompt"`
}

// HandleFirstProject is POST /api/get-started/first-project: the prompt that
// creates the first project. With AI translation, an owner's or admin's prompt
// has the assistant create the engines, the routers, the workflow and the
// template too. A project manager may not create engines, so the server
// prepares the same setup for them. Without AI translation the project gets
// the organization's default workflow.
func (h *Handler) HandleFirstProject(w http.ResponseWriter, r *http.Request) {
	if !h.mayWrite(w, r) {
		return
	}
	ctx := r.Context()
	claims, _ := auth.ClaimsFromContext(ctx)
	user, err := h.q.GetUser(ctx, claims.UserID)
	if err != nil {
		logging.Error(ctx, err, "Start: read the person", "get-started-first-project-failed")
		httputil.ServerError(w, "prepare", "your first project")
		return
	}
	prompt, err := h.firstProjectPrompt(ctx, claims.TenantID, prefix(user), audience(claims) == AudienceAdmin)
	if errors.Is(err, aisetup.ErrNoModel) {
		httputil.Error(w, http.StatusServiceUnavailable, "The vendor of your AI key lists no model right now. Try again in a minute, or check the key on Integrations.")
		return
	}
	if err != nil {
		logging.Error(ctx, err, "Start: prepare the first project", "get-started-first-project-failed")
		httputil.ServerError(w, "prepare", "your first project")
		return
	}
	httputil.Data(w, FirstProject{Prompt: prompt})
}

// aiProject says what a project made with AI translation does with a file:
// with a reviewing prompt in this build (aisetup.Reviews), a Hybrid step
// checks the translation with AI; without one, people translate and review.
func aiProject() string {
	if aisetup.Reviews() {
		return "AI translates each file, then one Hybrid step checks and fixes the translation with AI (QE + APE) before a person finishes it"
	}
	return "AI translates each file, then people translate and review it (Translation → Review)"
}

// prefix goes in front of the names of the parts the message creates, so one
// person's parts are told apart from another person's. The person names the
// project themselves.
func prefix(u db.User) string {
	who := strings.TrimSpace(u.Name)
	if who == "" {
		who = u.Email
	}
	if r := []rune(who); len(r) > maxPrefixRunes {
		who = strings.TrimSpace(string(r[:maxPrefixRunes]))
	}
	return who + " · "
}

// maxPrefixRunes keeps a part's name under the 200 bytes the create tools take,
// also for a name of 4-byte characters: 45 x 4 + " · " + "AI translation".
const maxPrefixRunes = 45

func (h *Handler) firstProjectPrompt(ctx context.Context, tenantID int64, who string, mayCreateEngines bool) (string, error) {
	prompt, err := h.aiProjectPrompt(ctx, tenantID, who, mayCreateEngines)
	if !errors.Is(err, aisetup.ErrNoAI) {
		return prompt, err
	}
	wf, err := h.defaultWorkflow(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return projectPrompt(
		"people translate each file, then review it (Translation → Review)",
		fmt.Sprintf("workflow_id %d (the workflow %q). Do not pass template_id", wf.ID, wf.Name),
	), nil
}

func (h *Handler) aiProjectPrompt(ctx context.Context, tenantID int64, who string, mayCreateEngines bool) (string, error) {
	if mayCreateEngines {
		src, model, made, err := h.setup.NewSetup(ctx, tenantID)
		if err != nil {
			return "", err
		}
		if !made {
			var wf *db.Workflow
			if !aisetup.Reviews() {
				d, err := h.defaultWorkflow(ctx, tenantID)
				if err != nil {
					return "", err
				}
				wf = &d
			}
			return fromScratchPrompt(who, src, model, wf), nil
		}
	}
	tmpl, err := h.setup.Ensure(ctx, tenantID)
	if err != nil {
		return "", err
	}
	return projectPrompt(aiProject(), fmt.Sprintf("template_id %d (the template %q). Do not pass workflow_id", tmpl.ID, tmpl.Name)), nil
}

// defaultWorkflow is the workflow every organization starts with, made again
// when it was renamed or deleted.
func (h *Handler) defaultWorkflow(ctx context.Context, tenantID int64) (db.Workflow, error) {
	byName := db.GetWorkflowByNameParams{TenantID: tenantID, Name: auth.DefaultWorkflowName}
	wf, err := h.q.GetWorkflowByName(ctx, byName)
	if err == nil || !errors.Is(err, pgx.ErrNoRows) {
		return wf, err
	}
	if err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		return auth.EnsureDefaultWorkflow(ctx, q, tenantID)
	}); err != nil {
		return db.Workflow{}, err
	}
	return h.q.GetWorkflowByName(ctx, byName)
}

// projectPrompt is the person's message to the assistant. how says what the
// project does with a file; setup is the id openloc_create_project takes. It
// names the tools and closes every other choice, so the assistant has only
// the name, the languages and the files to ask about.
func projectPrompt(how, setup string) string {
	return `Create a translation project for me. In it, ` + how + `.

1. ` + askForProject + ` Ask nothing else: the setup is ready.
2. Create the project with openloc_create_project, using ` + setup + `. Do not create or change templates, workflows, steps, routers or engines.
3. ` + attachFiles + `
4. Tell me in two or three short sentences what happens next.`
}

const (
	askForProject = "Ask me for the project name, the source language, the target languages and the files to translate, all in one message. If I attached files, suggest the name and the source language from them."
	attachFiles   = "Add the files I attached with openloc_attach_uploaded_files. If I attached none, open the project for me so I can upload them there."
)

// fromScratchPrompt has the assistant create every part of AI translation and
// then the project. It names each tool with its arguments, in the order the
// ids need. The template brings the project its workflow and MT router, and
// later projects can start from it too. Each name begins with who, so one
// person's parts stay apart from another's. A part of the same name is used
// again, so a second try after a failure, or for another project, makes no
// copies; an engine of that name on another key is pointed at this one. With
// wf (a build without a reviewing prompt) the template takes that workflow,
// and no review engine, AI router, step or workflow is made.
func fromScratchPrompt(who string, src aisetup.Source, model string, wf *db.Workflow) string {
	runsOn := fmt.Sprintf("token_id %d and model %q", src.TokenID, model)
	// openloc_update_ai_engine takes a key and a model, not the credit.
	repoint := " When an engine of that name runs on another key or model, point it at " + runsOn + " with openloc_update_ai_engine."
	if src.TokenID == 0 {
		runsOn = "on_trial_credit true, with no key and no model"
		repoint = ""
	}
	name, review := who+aisetup.Name, who+aisetup.ReviewName
	look := "openloc_list_ai_prompts, openloc_list_ai_engines, openloc_list_mt_routers, openloc_list_ai_routers, openloc_list_step_definitions, openloc_list_workflows and openloc_list_templates"
	parts := []string{
		fmt.Sprintf("The engine that translates: openloc_create_ai_engine with name %q, purpose mt, %s, and the built-in prompt %q.", name, runsOn, aisetup.MTPrompt),
	}
	tmpl := fmt.Sprintf("openloc_create_template with name %q, that workflow, that MT router and mt_on_upload true.", name)
	if wf == nil {
		parts = append(parts,
			fmt.Sprintf("The engine that checks and fixes: openloc_create_ai_engine with name %q, purpose qe_ape, %s, and the built-in prompt %q.", review, runsOn, aisetup.ReviewPrompt),
			fmt.Sprintf("openloc_create_mt_router with name %q and the first engine as default_ai_engine_id.", name),
			fmt.Sprintf("openloc_create_ai_router with name %q and the second engine as default_ai_engine_id.", review),
			fmt.Sprintf("openloc_create_step_definition with name %q, step_type hybrid and that AI router.", review),
			fmt.Sprintf("openloc_create_workflow with name %q and only that step.", name),
		)
	} else {
		look = "openloc_list_ai_prompts, openloc_list_ai_engines, openloc_list_mt_routers and openloc_list_templates"
		parts = append(parts, fmt.Sprintf("openloc_create_mt_router with name %q and that engine as default_ai_engine_id.", name))
		tmpl = fmt.Sprintf("openloc_create_template with name %q, workflow_id %d (the workflow %q), that MT router and mt_on_upload true.", name, wf.ID, wf.Name)
	}
	parts = append(parts, tmpl)
	return fmt.Sprintf(`Create a translation project for me, and everything it needs, from scratch. In it, %[1]s.

1. %[2]s Ask nothing else: the choices are below.
2. Look at what is there with %[3]s. When a part below is there with the same name, use it and do not create it again.%[4]s
3. Create these parts one after the other, each with the ids you got before:
   - %[5]s
4. Create the project with openloc_create_project and the template_id of that template. Do not pass workflow_id.
5. %[6]s
6. Tell me in a few short sentences what you created and what happens next. If a part fails, stop there and tell me which one and why.`,
		aiProject(), askForProject, look, repoint, strings.Join(parts, "\n   - "), attachFiles)
}
