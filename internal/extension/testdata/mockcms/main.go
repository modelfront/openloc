//go:build wasip1

// Command mockcms is a test content connector. With no base_url it is its
// own content system, for end-to-end tests: any token is accepted, it holds
// en/app.json and en/home.json, and a push answers with a pull request link.
// With a base_url it forwards every call to a fake content system there,
// authenticated with the token as a bearer header and the license key in
// X-License-Key:
//
//	GET  /check?space=…              200 = the token reaches the space
//	GET  /items?space=…&cursor=…     {"items": […], "next_cursor": "…"}
//	GET  /item?space=…&id=…&version=… {"filename": …, "content": base64}
//	POST /push?space=…               the PushTranslationsRequest → {"ref", "url"}
//
// An answer other than 200 whose body is kind=<kind> becomes an
// extsdk.Error of that kind (quota, rate_limit).
package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"openloc/pkg/extsdk"
)

func main() {}

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

//go:wasmexport list_items
func listItems() int32 { return extsdk.Handle(runListItems) }

//go:wasmexport fetch_item
func fetchItem() int32 { return extsdk.Handle(runFetchItem) }

//go:wasmexport push_translations
func pushTranslations() int32 { return extsdk.Handle(runPush) }

// localItems are the content of the built-in content system.
var localItems = []extsdk.Item{
	{ID: "en/app.json", Path: "en/app.json", Version: "v1"},
	{ID: "en/home.json", Path: "en/home.json", Version: "v1"},
}

func local(c extsdk.Context) bool { return c.Settings[extsdk.SettingBaseURL] == "" }

func runCheckKey(in extsdk.CheckKeyRequest) (struct{}, error) {
	if local(in.Context) {
		return struct{}{}, nil
	}
	_, err := call(in.Context, "GET", "/check", nil, nil)
	return struct{}{}, err
}

func runListItems(in extsdk.ListItemsRequest) (extsdk.ListItemsResponse, error) {
	var out extsdk.ListItemsResponse
	if local(in.Context) {
		return extsdk.ListItemsResponse{Items: localItems}, nil
	}
	body, err := call(in.Context, "GET", "/items", url.Values{"cursor": {in.Cursor}}, nil)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(body, &out)
}

func runFetchItem(in extsdk.FetchItemRequest) (extsdk.FetchItemResponse, error) {
	var out extsdk.FetchItemResponse
	if local(in.Context) {
		name := in.ID[strings.LastIndex(in.ID, "/")+1:]
		return extsdk.FetchItemResponse{Filename: name, Content: []byte(`{"title": "` + name + `"}`)}, nil
	}
	body, err := call(in.Context, "GET", "/item", url.Values{"id": {in.ID}, "version": {in.Version}}, nil)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(body, &out)
}

func runPush(in extsdk.PushTranslationsRequest) (extsdk.PushTranslationsResponse, error) {
	var out extsdk.PushTranslationsResponse
	if local(in.Context) {
		return extsdk.PushTranslationsResponse{
			Ref: "openloc/project-" + in.Meta.ProjectID, URL: "https://cms.example.com/pull/" + in.Meta.ProjectID,
		}, nil
	}
	req, err := json.Marshal(in)
	if err != nil {
		return out, err
	}
	body, err := call(in.Context, "POST", "/push", nil, req)
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal(body, &out)
}

func call(c extsdk.Context, method, path string, q url.Values, body []byte) ([]byte, error) {
	if q == nil {
		q = url.Values{}
	}
	q.Set("space", c.Config["space"])
	q.Set("lang", c.TargetLang)
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method: method,
		URL:    c.Settings[extsdk.SettingBaseURL] + path + "?" + q.Encode(),
		Headers: map[string]string{
			"Authorization": "Bearer " + extsdk.SecretPlaceholder, "Content-Type": "application/json",
			"X-License-Key": extsdk.LicenseKeyPlaceholder,
		},
		Body: body,
	})
	if err != nil {
		return nil, err
	}
	if kind, ok := strings.CutPrefix(string(resp.Body), "kind="); ok && resp.Status != 200 {
		return nil, &extsdk.Error{Kind: strings.TrimSpace(kind), Message: fmt.Sprintf("%s %s: status %d", method, path, resp.Status)}
	}
	if resp.Status != 200 {
		return nil, fmt.Errorf("%s %s: status %d: %s", method, path, resp.Status, resp.Body)
	}
	return resp.Body, nil
}
