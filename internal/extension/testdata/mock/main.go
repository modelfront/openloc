//go:build wasip1

// Command mock is the mock machine translation engine, a test integration
// installed outside production. It sends the texts to {base_url}/translate,
// the server's own mock vendor, which prefixes each with the target
// language.
package main

import (
	"encoding/json"
	"fmt"

	"openloc/pkg/extsdk"
)

func main() {}

//go:wasmexport translate_request
func translateRequest() int32 { return extsdk.HandleRequest(buildTranslate) }

//go:wasmexport translate_response
func translateResponse() int32 { return extsdk.HandleResponse(readTranslate) }

type translateBody struct {
	Target string   `json:"target"`
	Texts  []string `json:"texts"`
}

func buildTranslate(in extsdk.TranslateRequest) (extsdk.HTTPRequest, struct{}, error) {
	raw, err := json.Marshal(translateBody{Target: in.Context.TargetLang, Texts: in.Texts})
	if err != nil {
		return extsdk.HTTPRequest{}, struct{}{}, err
	}
	return extsdk.HTTPRequest{
		Method:  "POST",
		URL:     in.Context.Settings[extsdk.SettingBaseURL] + "/translate",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    raw,
	}, struct{}{}, nil
}

func readTranslate(_ struct{}, resp extsdk.HTTPResponse) (extsdk.TranslateResponse, error) {
	var out extsdk.TranslateResponse
	if resp.Status != 200 {
		return out, fmt.Errorf("mock vendor: status %d", resp.Status)
	}
	return out, json.Unmarshal(resp.Body, &out)
}
