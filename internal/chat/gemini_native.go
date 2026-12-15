package chat

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"openloc/internal/ai"
)

// Gemini chat through Google's own API (streamGenerateContent), for Gemini on
// Langdock's Google route: Langdock serves no OpenAI-compatible surface for
// Gemini. Gemini 3 signs each function call it makes and refuses a later
// request whose history drops that thoughtSignature, so a call carries it in
// ToolCall.Extra and goes back with it.

type geminiNativeLLM struct {
	provider string
	apiKey   string
	base     string // the route the /v1beta paths hang off
	model    string
	client   *http.Client
}

// newLangdockGemini returns the chat adapter for a Gemini model on Langdock.
func newLangdockGemini(apiKey, baseURL, model string) LLM {
	return &geminiNativeLLM{
		provider: ai.ProviderLangdock,
		apiKey:   apiKey,
		base:     strings.TrimRight(langdockGoogleBase(strings.TrimRight(baseURL, "/")), "/"),
		model:    model,
		client:   llmClient,
	}
}

// geminiGeneratedID marks a call id this adapter made up because Gemini sent
// none; such an id is not Gemini's and is never sent back to it.
const geminiGeneratedID = "gemini-call-"

// geminiCallExtra is what a Gemini call keeps in ToolCall.Extra.
type geminiCallExtra struct {
	ThoughtSignature string `json:"thoughtSignature,omitempty"`
}

type gnPart struct {
	Text             string `json:"text"`
	Thought          bool   `json:"thought"`
	ThoughtSignature string `json:"thoughtSignature"`
	FunctionCall     *struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"functionCall"`
}

type gnChunk struct {
	Candidates []struct {
		Content struct {
			Parts []gnPart `json:"parts"`
		} `json:"content"`
		FinishReason string `json:"finishReason"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	UsageMetadata *struct {
		PromptTokenCount     int64 `json:"promptTokenCount"`
		CandidatesTokenCount int64 `json:"candidatesTokenCount"`
		ThoughtsTokenCount   int64 `json:"thoughtsTokenCount"`
	} `json:"usageMetadata"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (g *geminiNativeLLM) Stream(ctx context.Context, req Request, onDelta func(string)) (*Turn, error) {
	turn, err := g.stream(ctx, req, onDelta)
	if pe, ok := err.(*ai.ProviderError); ok {
		pe.Provider = g.provider
	}
	return turn, err
}

func (g *geminiNativeLLM) stream(ctx context.Context, req Request, onDelta func(string)) (*Turn, error) {
	payload := map[string]any{"contents": toGeminiContents(req.Messages)}
	if sys := req.FullSystem(); sys != "" {
		payload["systemInstruction"] = map[string]any{"parts": []map[string]any{{"text": sys}}}
	}
	if len(req.Tools) > 0 {
		decls := make([]map[string]any, 0, len(req.Tools))
		for _, t := range req.Tools {
			decls = append(decls, map[string]any{
				"name": t.Name, "description": t.Description, "parametersJsonSchema": t.InputSchema,
			})
		}
		payload["tools"] = []map[string]any{{"functionDeclarations": decls}}
	}
	if req.MaxTokens > 0 {
		payload["generationConfig"] = map[string]any{"maxOutputTokens": req.MaxTokens}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	endpoint := g.base + "/v1beta/models/" + url.PathEscape(g.model) + ":streamGenerateContent?alt=sse"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Authorization", "Bearer "+g.apiKey)
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := g.client.Do(httpReq)
	if err != nil {
		return nil, classifyOpenAIErr(0, err.Error())
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		var buf bytes.Buffer
		if _, err := buf.ReadFrom(resp.Body); err != nil {
			return nil, classifyOpenAIErr(resp.StatusCode, err.Error())
		}
		return nil, classifyOpenAIErr(resp.StatusCode, buf.String())
	}
	return readGeminiStream(resp, onDelta)
}

// readGeminiStream forwards text as it arrives and collects function calls,
// which Gemini sends whole. A stream without a finish reason was cut off.
func readGeminiStream(resp *http.Response, onDelta func(string)) (*Turn, error) {
	turn := &Turn{}
	var text strings.Builder
	finish := ""
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		var chunk gnChunk
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, "data:"))), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return nil, classifyOpenAIErr(0, chunk.Error.Message)
		}
		if chunk.PromptFeedback != nil && chunk.PromptFeedback.BlockReason != "" {
			return nil, &ai.ProviderError{Kind: ai.ProviderErrBlocked, Code: chunk.PromptFeedback.BlockReason,
				Detail: "prompt blocked: " + chunk.PromptFeedback.BlockReason}
		}
		if u := chunk.UsageMetadata; u != nil {
			turn.InputTokens = u.PromptTokenCount
			turn.OutputTokens = u.CandidatesTokenCount + u.ThoughtsTokenCount
		}
		if len(chunk.Candidates) == 0 {
			continue
		}
		c := chunk.Candidates[0]
		for _, p := range c.Content.Parts {
			switch {
			case p.FunctionCall != nil:
				call := ToolCall{ID: p.FunctionCall.ID, Name: p.FunctionCall.Name, Args: p.FunctionCall.Args}
				if call.ID == "" {
					call.ID = fmt.Sprintf("%s%d", geminiGeneratedID, len(turn.ToolCalls))
				}
				if len(call.Args) == 0 {
					call.Args = json.RawMessage("{}")
				}
				if p.ThoughtSignature != "" {
					call.Extra, _ = json.Marshal(geminiCallExtra{ThoughtSignature: p.ThoughtSignature})
				}
				turn.ToolCalls = append(turn.ToolCalls, call)
			case p.Text != "" && !p.Thought:
				text.WriteString(p.Text)
				if onDelta != nil {
					onDelta(p.Text)
				}
			}
		}
		if c.FinishReason != "" {
			finish = c.FinishReason
		}
	}
	if err := sc.Err(); err != nil {
		return nil, &ai.ProviderError{Kind: ai.ProviderErrUnreachable, Detail: "read stream: " + err.Error()}
	}
	if finish == "" {
		return nil, &ai.ProviderError{Kind: ai.ProviderErrUnreachable, Detail: "stream ended without a finish reason"}
	}
	turn.Text = text.String()
	switch {
	case len(turn.ToolCalls) > 0:
		turn.StopReason = StopToolUse
	case finish == "MAX_TOKENS":
		turn.StopReason = "max_tokens"
	case finish == "STOP":
		turn.StopReason = "end_turn"
	default:
		return nil, &ai.ProviderError{Kind: ai.ProviderErrBlocked, Code: finish, Detail: "reply stopped: " + finish}
	}
	return turn, nil
}

// toGeminiContents turns provider-neutral history into Gemini contents. A
// function response names its function, so each result looks up the call it
// answers.
func toGeminiContents(msgs []Message) []map[string]any {
	names := map[string]string{}
	out := make([]map[string]any, 0, len(msgs))
	for _, m := range msgs {
		var parts []map[string]any
		if m.Role == "assistant" {
			if m.Text != "" {
				parts = append(parts, map[string]any{"text": m.Text})
			}
			for _, c := range m.ToolCalls {
				names[c.ID] = c.Name
				args := c.Args
				if len(args) == 0 {
					args = json.RawMessage("{}")
				}
				fc := map[string]any{"name": c.Name, "args": args}
				if !strings.HasPrefix(c.ID, geminiGeneratedID) {
					fc["id"] = c.ID
				}
				part := map[string]any{"functionCall": fc}
				var extra geminiCallExtra
				if json.Unmarshal(c.Extra, &extra) == nil && extra.ThoughtSignature != "" {
					part["thoughtSignature"] = extra.ThoughtSignature
				}
				parts = append(parts, part)
			}
			if len(parts) > 0 {
				out = append(out, map[string]any{"role": "model", "parts": parts})
			}
			continue
		}
		for _, r := range m.ToolResults {
			key := "content"
			if r.IsError {
				key = "error"
			}
			fr := map[string]any{"name": names[r.ID], "response": map[string]any{key: r.Content}}
			if !strings.HasPrefix(r.ID, geminiGeneratedID) {
				fr["id"] = r.ID
			}
			parts = append(parts, map[string]any{"functionResponse": fr})
		}
		if m.Image != nil {
			parts = append(parts, map[string]any{"inlineData": map[string]any{"mimeType": m.Image.MediaType, "data": m.Image.Base64()}})
		}
		if m.Text != "" {
			parts = append(parts, map[string]any{"text": m.Text})
		}
		if len(parts) > 0 {
			out = append(out, map[string]any{"role": "user", "parts": parts})
		}
	}
	return out
}
