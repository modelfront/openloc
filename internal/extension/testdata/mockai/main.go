//go:build wasip1

// Command mockai is a test language model extension. It sends the request to
// {base_url}/complete with the bearer token and the key hint (X-Key-Hint) and
// returns the server's answer.
// models lists {base_url}/models, following the "next" page field.
package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"openloc/pkg/extsdk"
)

func main() {}

//go:wasmexport complete_request
func completeRequest() int32 { return extsdk.HandleRequest(buildComplete) }

//go:wasmexport complete_response
func completeResponse() int32 { return extsdk.HandleResponse(readComplete) }

//go:wasmexport models
func models() int32 { return extsdk.Handle(listModels) }

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

type completeState struct {
	Model string `json:"model"`
}

// completeBody is the CompleteRequest without its context.
type completeBody struct {
	Model         string          `json:"model"`
	BaseModel     string          `json:"base_model,omitempty"`
	System        string          `json:"system"`
	Document      string          `json:"document,omitempty"`
	CacheDocument bool            `json:"cache_document,omitempty"`
	User          string          `json:"user"`
	MaxTokens     int             `json:"max_tokens"`
	Segments      int             `json:"segments"`
	ModelSettings map[string]any  `json:"model_settings,omitempty"`
	Schema        json.RawMessage `json:"schema,omitempty"`
}

func bearer() map[string]string {
	return map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder}
}

func buildComplete(in extsdk.CompleteRequest) (extsdk.HTTPRequest, completeState, error) {
	raw, err := json.Marshal(completeBody{
		Model: in.Model, BaseModel: in.BaseModel, System: in.System, Document: in.Document,
		CacheDocument: in.CacheDocument, User: in.User, MaxTokens: in.MaxTokens,
		Segments: in.Segments, ModelSettings: in.ModelSettings, Schema: in.Schema,
	})
	if err != nil {
		return extsdk.HTTPRequest{}, completeState{}, err
	}
	return extsdk.HTTPRequest{
		Method:  "POST",
		URL:     in.Context.Settings[extsdk.SettingBaseURL] + "/complete",
		Headers: map[string]string{"Content-Type": "application/json", "Authorization": "Bearer " + extsdk.SecretPlaceholder, "X-Key-Hint": in.Context.KeyHint},
		Body:    raw,
	}, completeState{Model: in.Model}, nil
}

func readComplete(_ completeState, resp extsdk.HTTPResponse) (extsdk.CompleteResponse, error) {
	var out extsdk.CompleteResponse
	switch resp.Status {
	case 200:
		return out, json.Unmarshal(resp.Body, &out)
	case 401:
		return out, &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "the key was rejected"}
	case 402:
		return out, &extsdk.Error{Kind: extsdk.ErrorQuota, Message: "quota used up"}
	case 429:
		secs, _ := strconv.Atoi(header(resp.Headers, "Retry-After"))
		return out, &extsdk.Error{Kind: extsdk.ErrorRateLimit, Message: "rate limited", RetryAfterSeconds: secs}
	}
	return out, fmt.Errorf("status %d", resp.Status)
}

// header reads a response header, ignoring case.
func header(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

type modelsPage struct {
	Models []extsdk.Model `json:"models"`
	Next   string         `json:"next"`
}

func listModels(in extsdk.ModelsRequest) (extsdk.ModelsResponse, error) {
	base := in.Context.Settings[extsdk.SettingBaseURL]
	var out extsdk.ModelsResponse
	url := base + "/models"
	for url != "" {
		resp, err := extsdk.HTTP(extsdk.HTTPRequest{Method: "GET", URL: url, Headers: bearer()})
		if err != nil {
			return out, err
		}
		if resp.Status != 200 {
			return out, fmt.Errorf("models: status %d", resp.Status)
		}
		var page modelsPage
		if err := json.Unmarshal(resp.Body, &page); err != nil {
			return out, err
		}
		out.Models = append(out.Models, page.Models...)
		url = ""
		if page.Next != "" {
			url = base + "/models?page=" + page.Next
		}
	}
	for _, d := range in.Deployments {
		out.Models = append(out.Models, extsdk.Model{ID: d.Name})
	}
	return out, nil
}

func runCheckKey(in extsdk.CheckKeyRequest) (struct{}, error) {
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method: "GET", URL: in.Context.Settings[extsdk.SettingBaseURL] + "/check", Headers: bearer(),
	})
	if err != nil {
		return struct{}{}, err
	}
	if resp.Status != 200 {
		return struct{}{}, &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "the key was rejected"}
	}
	return struct{}{}, nil
}
