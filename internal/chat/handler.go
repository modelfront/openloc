package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"openloc/internal/ai"
	"openloc/internal/aiusage"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/file"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/mcp"
	"openloc/internal/secrets"
	"openloc/internal/tracker"
	"openloc/internal/trialcredit"
)

// turnTimeout bounds one whole user message: all model iterations and tool
// calls together. Generous because a multi-tool answer legitimately takes a
// while; the per-request ctx also dies with the connection if the user
// navigates away.
const turnTimeout = 120 * time.Second

// newLLM builds the model client for a turn. Swapped by tests to avoid the
// network.
type newLLM func(provider, apiKey, baseURL, model string) LLM

// Handler serves the built-in chat.
type Handler struct {
	q      db.Querier
	enc    *secrets.Encryptor
	mcpSrv *mcp.Server
	newLLM newLLM
	// draining is closed when the process begins shutting down; see the
	// SSEHandler field of the same name. A turn is allowed up to turnTimeout
	// (120s), far beyond any pod termination grace period, so a turn in flight
	// during a deploy is going to be killed either way — better to end it with
	// an SSE error the client already knows how to retry than to hold shutdown
	// open until the deadline and then get SIGKILLed mid-stream.
	draining <-chan struct{}
	// catalog answers "which models may this tenant pick" for the picker and
	// for request validation.
	catalog *ai.Catalog
	// storage keeps assistant uploads (uploads.go); nil disables the route.
	storage file.BlobStore
	// trustedSpeechBase is the only endpoint whose audio fills the shared
	// tour-speech cache (speech.go).
	trustedSpeechBase string
	// playground says the Playground is on: saved tours run only there.
	playground bool
	// tracker takes the issue reports (SetTracker); nil is none.
	tracker *tracker.Service
	// limits refuses a turn on a key at its monthly token limit, and usage
	// records each turn's tokens against the key (SetKeyLimits); nil is
	// neither.
	limits *aiusage.Limiter
	usage  *aiusage.Store
	// credit is the trial AI credit (SetTrialCredit); nil is none.
	credit *trialcredit.Service
	// newCreditLLM builds the credit's model client; swapped by tests.
	newCreditLLM func(onUsage func(inputTokens, outputTokens int64)) LLM
}

// recordTurnTimeout bounds writing a turn's usage once the request is gone.
const recordTurnTimeout = 10 * time.Second

// SetKeyLimits checks the assistant key's monthly token limits before each
// turn and records each turn's tokens on the key.
func (h *Handler) SetKeyLimits(l *aiusage.Limiter) {
	h.limits = l
	h.usage = aiusage.NewStore(h.q).WithLimiter(l)
}

// keyLimitReached answers the request when the key reached a monthly token
// limit, and reports whether it did.
func (h *Handler) keyLimitReached(w http.ResponseWriter, r *http.Request, provider, model string, use ai.KeyUse) bool {
	err := h.limits.Check(r.Context(), use.TenantID, use.TokenID, keyModel(model))
	if err == nil {
		return false
	}
	httputil.ErrorCode(w, http.StatusTooManyRequests, "ai_key_limit", userFacingLLMError(ai.KeyLimitError(provider, err)))
	return true
}

// recordTurn records a turn's tokens on the key it spent, also after the
// client went away: the provider billed them.
func (h *Handler) recordTurn(ctx context.Context, provider, model string, use ai.KeyUse, res *Result) {
	if h.usage == nil || res == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTurnTimeout)
	defer cancel()
	ctx = aiusage.WithMeta(ctx, aiusage.Meta{TenantID: use.TenantID, TokenID: use.TokenID, Purpose: ai.PurposeAssistant})
	h.usage.Record(ctx, provider, keyModel(model), aiusage.Usage{InputTokens: res.InputTokens, OutputTokens: res.OutputTokens})
}

func NewHandler(q db.Querier, enc *secrets.Encryptor, mcpSrv *mcp.Server, draining <-chan struct{}, catalog *ai.Catalog) *Handler {
	return &Handler{q: q, enc: enc, mcpSrv: mcpSrv, newLLM: defaultLLMFactory, draining: draining, catalog: catalog,
		trustedSpeechBase: defaultOpenAIBaseURL}
}

// defaultLLMFactory picks the adapter for the model's provider. Adding a
// provider is this switch plus `adapterFor` — everything else (picker,
// validation, key + endpoint resolution) keys off the tenant's model catalog.
func defaultLLMFactory(provider, apiKey, baseURL, model string) LLM {
	switch provider {
	case ai.ProviderOpenAI:
		return NewOpenAI(apiKey, baseURL, model)
	case ai.ProviderAzure:
		// Azure speaks OpenAI's protocol; the deployment is the wire model.
		deployment, _ := azureDeployment(model)
		return newOpenAIFor(ai.ProviderAzure, apiKey, baseURL, deployment)
	case ai.ProviderGemini:
		return newGemini(apiKey, baseURL, model)
	case ai.ProviderLangdock:
		// Claude models take Langdock's Anthropic route, Gemini models its
		// Google route, every other model its OpenAI route.
		id, _ := langdockModel(model)
		if strings.HasPrefix(id, "claude-") {
			return newLangdockAnthropic(apiKey, baseURL, id)
		}
		if strings.HasPrefix(id, "gemini-") {
			return newLangdockGemini(apiKey, baseURL, id)
		}
		return newOpenAIFor(ai.ProviderLangdock, apiKey, baseURL, id)
	default:
		return NewAnthropic(apiKey, baseURL, model)
	}
}

// SetLLMFactory replaces how the model client is built. Tests inject fakes
// here.
func (h *Handler) SetLLMFactory(f func(provider, apiKey, baseURL, model string) LLM) {
	h.newLLM = f
}

type sendRequest struct {
	ConversationID int64  `json:"conversation_id,omitempty"`
	Message        string `json:"message"`
	// Model is optional; empty means the default (Handler.defaultModel). Validated against the
	// tenant's fetched catalog + adapter availability — see validateModel.
	Model string `json:"model,omitempty"`
	// AllowWrites is the mode picker: the user pre-authorizing this
	// message's turn to use write tools. The user consenting to their own
	// session — role/tenant gates are unchanged.
	AllowWrites bool `json:"allow_writes,omitempty"`
	// PagePath is the browser's current location — a HINT for the
	// system prompt, parsed against the server-side page registry. Ids in it
	// grant nothing; unknown paths are silently ignored.
	PagePath string `json:"page_path,omitempty"`
	// VisibleAnchors are the data-guide ids on screen —
	// also a hint: filtered to catalog ids, used only in the prompt.
	VisibleAnchors []string `json:"visible_anchors,omitempty"`
	// ScreenshotUploadID names the screenshot the user approved for this
	// message (screenshot.go): the model sees it with this message only.
	ScreenshotUploadID string `json:"screenshot_upload_id,omitempty"`
	// PlainDraftWaiting: a question or feedback card waits in the browser, which alone knows its state.
	PlainDraftWaiting bool `json:"plain_draft_waiting,omitempty"`
}

// HandleSend is POST /api/chat: one user message in, an SSE stream of events
// out. Event names: text, tool_start, tool_end, done, error.
func (h *Handler) HandleSend(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	claims, ok := auth.ClaimsFromContext(ctx)
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	// auth.Middleware already refuses this; the chat holds the line itself.
	if auth.ReadOnlyKey(ctx) {
		auth.WriteReadOnlyKey(w)
		return
	}

	var req sendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.BadRequest(w, "invalid JSON body")
		return
	}
	req.Message = strings.TrimSpace(req.Message)
	if req.Message == "" {
		httputil.BadRequest(w, "message is required")
		return
	}
	if msg := messageLengthError(req.Message); msg != "" {
		httputil.BadRequest(w, msg)
		return
	}
	tm, ok := h.turnModel(w, r, claims.TenantID, req.Model)
	if !ok {
		return
	}
	if !tm.credit && h.keyLimitReached(w, r, tm.provider, tm.model, tm.use) {
		return
	}

	title := conversationTitle(req.Message)
	var screenshot *Image
	var err error
	if req.ScreenshotUploadID != "" {
		screenshot, err = h.loadUploadImage(ctx, claims, req.ScreenshotUploadID)
		if errors.Is(err, errNotScreenshot) {
			httputil.BadRequest(w, "The screenshot is gone or is not an image. Take it again.")
			return
		}
		if err != nil {
			logging.Error(ctx, err, "loading a chat screenshot failed", "chat-screenshot-load-failed")
			httputil.ServerError(w, "load", "screenshot")
			return
		}
		req.Message = withScreenshotMarker(req.Message, req.ScreenshotUploadID)
	}

	conv, err := h.conversationFor(r, &req, claims, title)
	if err != nil {
		httputil.DBError(w, err, "conversation")
		return
	}

	userMsg, err := h.q.InsertChatMessage(ctx, db.InsertChatMessageParams{
		ConversationID: conv.ID,
		Role:           "user",
		Content:        req.Message,
	})
	if err != nil {
		logging.Error(r.Context(), err, "chat user message not saved", "chat-user-message-failed", conversationIDAttr(conv.ID))
		httputil.ServerError(w, "save", "message")
		return
	}

	rows, err := h.q.ListChatMessages(ctx, db.ListChatMessagesParams{
		ConversationID: conv.ID,
		TenantID:       claims.TenantID,
		UserID:         claims.UserID,
	})
	if err != nil {
		logging.Error(r.Context(), err, "chat history load failed", "chat-history-load-failed", conversationIDAttr(conv.ID))
		httputil.ServerError(w, "load", "history")
		return
	}
	history := replayHistory(rows)
	// The newest row is this message: the screenshot goes with it alone.
	if n := len(history); screenshot != nil && n > 0 && history[n-1].Role == "user" {
		history[n-1].Image = screenshot
	}

	// The in-process MCP session rides r.Context(), which auth.Middleware has
	// already stamped with claims — the same identity the REST API trusts.
	// In write mode the connect context also carries the write grant, the
	// only non-PAT way through the MCP write gate.
	sessionCtx := ctx
	if req.AllowWrites {
		sessionCtx = auth.WithWriteGrant(sessionCtx)
	}
	session, err := h.mcpSrv.ConnectInProcess(sessionCtx, claims.Role)
	if err != nil {
		logging.Error(r.Context(), err, "chat MCP session start failed", "chat-mcp-connect-failed")
		httputil.ServerError(w, "start", "assistant session")
		return
	}
	defer session.Close()

	// From here on the response is a stream: errors become SSE error events,
	// because the 200 header is already gone.
	sse, ok := httputil.StartSSE(w)
	if !ok {
		return
	}

	// One mutex for every write: emit runs on the loop's goroutine, the
	// keepalive ticker on its own, and interleaved partial SSE frames would
	// corrupt the stream.
	var wmu sync.Mutex
	emit := func(name string, payload any) {
		wmu.Lock()
		defer wmu.Unlock()
		if err := sse.Event(name, payload); err != nil {
			// The client is gone; the turn's context ends with the request.
			return
		}
	}
	// The conversation already holds the user's message: a browser whose
	// stream breaks before `done` asks again in it.
	emit("start", map[string]any{"conversation_id": conv.ID})

	// Keepalive comments, same rationale as notification/sse_handler.go: idle
	// proxies (ALB defaults to 60s) kill silent streams, and a model turn
	// carrying many tool results can generate for minutes without a text
	// delta. A comment line is invisible to the event parser but keeps bytes
	// flowing, so the load balancer does not cut an idle stream — the FE also
	// treats any received chunk as proof of life.
	stopKeepalive := startKeepalive(ctx, sse, &wmu)
	defer stopKeepalive()

	loopCtx, cancel := context.WithTimeout(ctx, turnTimeout)
	defer cancel()

	// Cut the turn short when the process starts draining. Run below is a
	// blocking call, so cancelling its context is the only way to interrupt it;
	// the error path already emits an SSE error event the FE handles.
	if h.draining != nil {
		go func() {
			defer errtrack.Monitor(loopCtx, "chat", "drain-watch")
			select {
			case <-h.draining:
				cancel()
			case <-loopCtx.Done():
				// Turn finished (or timed out) first — nothing to do.
			}
		}()
	}

	llm := h.turnLLM(ctx, claims.TenantID, tm)
	vendor, inVendor := auth.VendorOrgFromContext(ctx)
	var vendorAccess *auth.VendorAIAccess
	if inVendor {
		vendorAccess = &vendor.AI
	}
	issueReports := h.issueReports(ctx)
	opts := RunOptions{AllowWrites: req.AllowWrites, SavedTours: h.playground && !inVendor, IssueReports: issueReports, PagePath: req.PagePath, Vendor: inVendor}
	system := systemPrompt(claims, req.AllowWrites, issueReports, req.PagePath, req.VisibleAnchors, vendorAccess)
	h.applyReportFlow(ctx, rows, claims, tm.model, &system, &opts)
	if tm.credit || lightReportEntry(req.Message) || req.PlainDraftWaiting {
		// The credit runs one model, and a question or feedback offers none.
		opts.ModelOffer = nil
	}
	result, err := Run(loopCtx, llm, session, system, history, opts, func(ev Event) {
		emit(ev.Type, ev)
	})
	ai.NoteKeyResult(ctx, h.q, tm.use, err)
	if !tm.credit {
		// A failed turn still spent what its finished model calls used.
		h.recordTurn(ctx, tm.provider, tm.model, tm.use, result)
	}
	if err != nil {
		text := h.turnErrorText(ctx, claims.TenantID, tm, err)
		emit("error", map[string]string{"error": text})
		h.persistFailure(ctx, conv, text)
		action := "chat-turn-failed"
		if tm.credit {
			// Our own AWS account failed, never the customer's key.
			action = "chat-trial-ai-credit-failed"
			reportCreditFailure(loopCtx, err)
		}
		logging.Error(r.Context(), err, "chat turn failed", action, conversationIDAttr(conv.ID))
		return
	}

	assistantMsg, err := h.persistAssistant(r, conv, result)
	if err != nil {
		// The user already saw the streamed answer; losing persistence is
		// logged but must not turn a delivered answer into an error event.
		logging.Error(r.Context(), err, "chat assistant message not saved", "chat-assistant-message-failed", conversationIDAttr(conv.ID))
	}

	done := map[string]any{
		"conversation_id": conv.ID,
		"user_message_id": userMsg.ID,
		"input_tokens":    result.InputTokens,
		"output_tokens":   result.OutputTokens,
	}
	if assistantMsg != nil {
		done["assistant_message_id"] = assistantMsg.ID
	}
	emit("done", done)
}

// vendorKey loads and decrypts the tenant's key for one vendor, plus that
// token's custom endpoint if it has one — a tenant can point OpenAI at an Azure
// resource or a gateway, and chat honours it like the
// translate path does.
func (h *Handler) vendorKey(r *http.Request, provider string) (apiKey, baseURL string, use ai.KeyUse, err error) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	return h.tenantVendorKey(r.Context(), claims.TenantID, provider)
}

// tenantVendorKey loads the tenant's assistant key for one vendor. use names
// the key, so a caller can record what the vendor said about it.
func (h *Handler) tenantVendorKey(ctx context.Context, tenantID int64, provider string) (apiKey, baseURL string, use ai.KeyUse, err error) {
	// The token the tenant PICKED for chat, falling back to the oldest when
	// nobody picked, so a tenant holding a cheap key and an expensive one
	// chooses which one chat spends.
	tok, err := h.q.GetChatVendorToken(ctx, db.GetChatVendorTokenParams{
		TenantID: tenantID,
		Provider: provider,
	})
	if err != nil {
		return "", "", ai.KeyUse{}, err
	}
	key, err := h.enc.Decrypt(tok.ApiKeyEncrypted)
	if err != nil {
		return "", "", ai.KeyUse{}, err
	}
	baseURL = strings.TrimSpace(tok.BaseUrl)
	return key, baseURL, ai.KeyUse{TenantID: tenantID, TokenID: tok.ID, Ciphertext: tok.ApiKeyEncrypted}, nil
}

// conversationFor loads (and ownership-checks) or creates the conversation;
// a new one is named title.
func (h *Handler) conversationFor(r *http.Request, req *sendRequest, claims *auth.Claims, title string) (db.ChatConversation, error) {
	ctx := r.Context()
	if req.ConversationID != 0 {
		return h.q.GetChatConversation(ctx, db.GetChatConversationParams{
			ID:       req.ConversationID,
			TenantID: claims.TenantID,
			UserID:   claims.UserID,
		})
	}
	return h.q.CreateChatConversation(ctx, db.CreateChatConversationParams{
		TenantID: claims.TenantID,
		UserID:   claims.UserID,
		Title:    title,
	})
}

// conversationTitle is the first 60 characters of the user's message.
func conversationTitle(message string) string {
	if r := []rune(message); len(r) > 60 {
		return string(r[:60])
	}
	return message
}

// replayHistory converts persisted messages to text-only neutral history. The
// just-inserted user message is the last row and doubles as the prompt. Only
// the newest maxHistoryMessages replay.
func replayHistory(rows []db.ChatMessage) []Message {
	rows = replayWindow(rows)
	msgs := make([]Message, 0, len(rows))
	for _, row := range rows {
		if row.Content == "" {
			continue
		}
		msgs = append(msgs, Message{Role: row.Role, Text: row.Content})
	}
	return msgs
}

// replayWindow is the newest maxHistoryMessages rows: what the model sees. The
// stored error of a failed turn is for the user only and takes no place.
func replayWindow(all []db.ChatMessage) []db.ChatMessage {
	rows := make([]db.ChatMessage, 0, len(all))
	for _, row := range all {
		if row.Error == nil {
			rows = append(rows, row)
		}
	}
	if len(rows) > maxHistoryMessages {
		return rows[len(rows)-maxHistoryMessages:]
	}
	return rows
}

func (h *Handler) persistAssistant(r *http.Request, conv db.ChatConversation, result *Result) (*db.ChatMessage, error) {
	var toolCalls []byte
	if len(result.ToolCalls) > 0 {
		var err error
		toolCalls, err = json.Marshal(result.ToolCalls)
		if err != nil {
			toolCalls = nil
		}
	}
	msg, err := h.q.InsertChatMessage(r.Context(), db.InsertChatMessageParams{
		ConversationID: conv.ID,
		Role:           "assistant",
		Content:        result.Text,
		ToolCalls:      toolCalls,
		InputTokens:    result.InputTokens,
		OutputTokens:   result.OutputTokens,
	})
	if err != nil {
		return nil, err
	}
	if err := h.q.TouchChatConversation(r.Context(), db.TouchChatConversationParams{
		ID: conv.ID, TenantID: conv.TenantID,
	}); err != nil {
		logging.Warn(r.Context(), err, "chat conversation touch failed", "chat-touch-failed", conversationIDAttr(conv.ID))
	}
	return &msg, nil
}

// persistFailure stores what the user read when the turn failed, so a reload
// of the conversation still shows it. A user who stopped the turn or left read
// nothing.
func (h *Handler) persistFailure(ctx context.Context, conv db.ChatConversation, text string) {
	if ctx.Err() != nil {
		return
	}
	if _, err := h.q.InsertChatMessage(ctx, db.InsertChatMessageParams{
		ConversationID: conv.ID, Role: "assistant", Error: &text,
	}); err != nil {
		logging.Error(ctx, err, "chat turn error not saved", "chat-turn-error-save-failed", conversationIDAttr(conv.ID))
	}
}

// systemPrompt grounds the assistant. Deliberately brief: tool descriptions
// carry the per-tool guidance; this sets identity, honesty, and today's date
// (deadline questions are meaningless without it).
//
// vendor is set in a vendor org: what its client lets it do with AI. The
// prompt then says whose work is reachable, and pages are the vendor app's.
func systemPrompt(claims *auth.Claims, allowWrites, issueReports bool, pagePath string, visibleAnchors []string, vendor *auth.VendorAIAccess) SystemPrompt {
	mode := "You are in READ-ONLY mode: you cannot change any data. If the user asks you " +
		"to add a comment, lock a segment, save a draft, or change anything, tell them to " +
		"switch the mode picker next to the message box from \"Read-only\" to \"Allow write\" and ask again."
	if issueReports {
		mode += " Reporting an issue to the support team (openloc_report_issue) is the exception: it works in this mode."
	}
	if allowWrites {
		mode = "Write tools are enabled — the user switched this conversation to write mode. " +
			"Drafts are never auto-approved. Before saving a draft over existing text, re-read the segment and " +
			"pass expected_updated_at so you never silently overwrite concurrent human edits. " +
			"Deletes and edits to shared settings first return a preview: the user confirms or cancels it " +
			"in a card, so describe what will happen and let them decide."
	}
	// Page context: one line, only when the path maps to a known
	// page. Goes with a navigation hint so the model knows it can act on it.
	if vendor != nil && !vendor.Edits {
		mode += " The organization this user's vendor organization works for allows no changes to its jobs " +
			"through the assistant: segments, comments, QA and steps of the client's jobs can only be read here, " +
			"and changed in the editor."
	}
	describe := DescribePath
	if vendor != nil {
		describe = describeVendorPath
	}
	pageLine := ""
	if desc := describe(pagePath); desc != "" {
		pageLine = fmt.Sprintf("\n\nThe user is currently viewing %s — \"this\"/\"here\" in their questions likely refers to it. You can also open app pages for them with the navigate_to tool when it helps (say what you're opening).", desc)
	}
	if line := visibleAnchorsLine(visibleAnchors); line != "" && vendor == nil {
		pageLine += "\n\n" + line
	}
	about := "Answer questions about the user's projects, jobs, translations, quality and terminology using the tools."
	if vendor != nil {
		about = "The user works in a vendor organization, which translates for one client organization. Answer " +
			"questions about their tasks in the client's jobs, those jobs' segments, quality and terminology, and their " +
			"own organization's work, using the tools. The client's jobs are reachable only while the user holds an open " +
			"task of them for their vendor (openloc_list_my_tasks lists theirs; admins and project managers also see the " +
			"vendor's queue with openloc_list_vendor_tasks); nothing else of the client's is."
	}
	stable := fmt.Sprintf(`You are the built-in assistant of OpenLoc, a translation management system. Today is %s.

%s Use tools for any factual claim about their data — never guess IDs, counts, or deadlines. If a tool returns nothing, say so plainly rather than inventing an answer. Numbers you compute (costs, word counts, percentages) should show their working.

%s When you ask the user to choose, end with suggest_replies so they can answer with one click.

%s The user's role is %q.

Finish the job in this message: nothing runs between messages. End with what you did, or with a question. Never end on a plan ("I'll do X now") — do it, or say why you stopped.

Keep answers focused; prefer a short direct answer with the key numbers over an exhaustive dump.`,
		time.Now().Format("2006-01-02"), about, howTo(vendor != nil), mode, claims.Role)
	if line := playbooksLineFor(claims.Role, issueReports, vendor != nil); line != "" {
		stable += "\n\n" + line
	}
	stable += lightReportSection(issueReports)
	return SystemPrompt{Stable: stable, Volatile: pageLine}
}

// howTo is how the assistant shows the app: with highlights and tours, or in
// a vendor org, which has none, by opening the page.
func howTo(vendor bool) string {
	if vendor {
		return "When the user asks how the app works or where something is, answer from the docs pages " +
			"(openloc_search_docs) and open the page for them with navigate_to."
	}
	return "When the user asks how the app works or where something is, answer from the docs pages " +
		"(openloc_search_docs) and show them: point at one element with highlight; to show several, send them " +
		"all at once in a single start_tour (look up any ids first) — never one highlight per message."
}

// userFacingLLMError converts provider failures into actionable messages
// without leaking raw provider payloads (no err.Error() pass-through).
func userFacingLLMError(err error) string {
	var perr *ai.ProviderError
	if errors.As(err, &perr) {
		// Name the vendor that actually failed, so the user reconnects the
		// right key.
		vendor := providerLabel(perr.Provider)
		switch perr.Kind {
		case ai.ProviderErrAuth:
			return fmt.Sprintf("Your %s assistant key was rejected — remove it and add a new one under Integrations → %s · Assistant.", vendor, vendor)
		case ai.ProviderErrQuota:
			return fmt.Sprintf("Your %s account has no credit or quota left for this model. Check the plan and billing there, or pick another model.", vendor)
		case ai.ProviderErrKeyLimit:
			if perr.ModelOff {
				return fmt.Sprintf("Your %s assistant key is set to call only some models, and %s is not one of them. Pick another model, or ask an owner or admin to turn it on under Integrations → %s · Assistant.", vendor, perr.Model, vendor)
			}
			if perr.Model != "" {
				return fmt.Sprintf("Your %s assistant key reached its monthly token limit for %s. Pick another model, or wait for the 1st (UTC), or ask an owner or admin to raise the limit under Integrations → %s · Assistant.", vendor, perr.Model, vendor)
			}
			return fmt.Sprintf("Your %s assistant key reached its monthly token limit. It works again on the 1st (UTC), or when an owner or admin raises the limit under Integrations → %s · Assistant.", vendor, vendor)
		case ai.ProviderErrRateLimit:
			return fmt.Sprintf("%s is limiting requests for your key. Wait a minute and try again. If it stays, check the plan and billing there, or pick another model.", vendor)
		case ai.ProviderErrUnreachable:
			return fmt.Sprintf("Could not reach %s — check your network and try again.", vendor)
		}
		switch {
		case perr.Status >= 500:
			return fmt.Sprintf("%s is having a problem right now. Try again in a few minutes.", vendor)
		case perr.Status != 0:
			return fmt.Sprintf("%s did not accept the request (error %d). Try again, or pick another model.", vendor, perr.Status)
		}
		return fmt.Sprintf("%s returned an error. Try again, or pick another model.", vendor)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "This question took too long to answer — try a narrower one."
	}
	// The only cancellation a still-connected client can see is the shutdown
	// drain cutting the turn short (client disconnects cancel too, but nobody
	// reads a message written to a dead connection). Retrying is exactly right:
	// the reconnect lands on a replica that is up.
	if errors.Is(err, context.Canceled) {
		return "This answer was interrupted — please try again."
	}
	return "Something went wrong answering this — try again."
}
