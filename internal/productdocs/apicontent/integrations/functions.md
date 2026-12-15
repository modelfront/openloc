---
title: "Functions"
summary: "The functions a module exports, their JSON input and output, how to call a vendor, and how to return an error."
order: 40
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-11
sources:
  - pkg/extsdk/contract.go
  - pkg/extsdk/engines.go
  - pkg/extsdk/cms.go
  - pkg/extsdk/guest.go
  - internal/extension/runtime.go
  - internal/extension/hostfn.go
  - internal/extension/service.go
  - internal/extension/connector.go
  - internal/extension/exchange.go
  - internal/extension/mtengine.go
  - internal/mt/integration.go
  - internal/extension/engine.go
  - internal/ai/catalog_engines.go
related: [integrations/how-integrations-work, integrations/manifest, integrations/test-sign-update]
---
A module exports one WebAssembly function per name below. OpenLoc calls it with JSON
input and reads JSON output. The Go types are in `openloc/pkg/extsdk`; the JSON field
names are the ones shown here. In Go, wrap each function with `extsdk.Handle`:

```go
//go:wasmexport predict
func predict() int32 { return extsdk.Handle(runPredict) }

func runPredict(in extsdk.PredictRequest) (extsdk.PredictResponse, error) { … }
```

A function OpenLoc calls that the module does not export fails the call with
`the integration does not export this function`. Three are optional: without
`check_key` a key is saved unchecked, without `languages` an MT engine takes any
language, and without `check_settings` a model's settings are checked only against its
parameters.

## Context

Every input has a `context`:

| Field | Value |
|---|---|
| `source_lang`, `target_lang` | Language codes such as `en`, `pt-BR`; empty where the call has no language |
| `settings` | `{"base_url": "…"}`: the address saved with the key, else the setting's `default`; left out when there is none. Never the key. |
| `config` | A `cms_connector` repo's config values, by key |
| `options` | An MT engine's saved option values, by the keys of the manifest's `mt.options` |

## check_key

Called when an admin saves a key. Make the cheapest request the vendor checks the key
on, and return an error for a bad key. Input `{"context": …}`, output `{}`.

## Translate

For `mt_engine`. One translation is an exchange of two exports:

1. `translate_request` gets the texts and returns the one vendor request to send, and a
   state of your own.
2. OpenLoc sends the request, through the same checks as `extsdk.HTTP`, and fills in
   the key.
3. `translate_response` gets your state and the vendor's answer, and returns the
   translations.

The two steps may run in different sandboxes, so pass anything the second needs in the
state. Neither may call `extsdk.HTTP`: it fails with
`http_request is not available in an exchange function`. When the vendor does not
answer at all, `translate_response` is not called.

`translate_request` input, at most `limits.batch_size` texts:

```json
{
  "context": { "source_lang": "en", "target_lang": "de", "options": { "formality": "formal" } },
  "format": "plain",
  "texts": ["Hello", "Save"]
}
```

`translate_response` output, one text per input text, in the same order:

```json
{ "texts": ["Guten Tag", "Speichern"] }
```

Another count fails the batch with `integration <id> returned 1 texts for 2`.

In Go, `extsdk.HandleRequest` and `extsdk.HandleResponse` do the JSON and carry the
state:

```go
//go:wasmexport translate_request
func translateRequest() int32 { return extsdk.HandleRequest(buildTranslate) }

//go:wasmexport translate_response
func translateResponse() int32 { return extsdk.HandleResponse(readTranslate) }

type translateState struct {
	Count int `json:"count"`
}

func buildTranslate(in extsdk.TranslateRequest) (extsdk.HTTPRequest, translateState, error) {
	body, err := json.Marshal(map[string]any{
		"source":    in.Context.SourceLang,
		"target":    in.Context.TargetLang,
		"texts":     in.Texts,
		"formality": in.Context.Options["formality"],
	})
	if err != nil {
		return extsdk.HTTPRequest{}, translateState{}, err
	}
	return extsdk.HTTPRequest{
		Method: "POST",
		URL:    "https://api.acme.example.com/v1/translate",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + extsdk.SecretPlaceholder,
		},
		Body: body,
	}, translateState{Count: len(in.Texts)}, nil
}

func readTranslate(state translateState, resp extsdk.HTTPResponse) (extsdk.TranslateResponse, error) {
	var out extsdk.TranslateResponse
	if resp.Status != 200 {
		return out, fmt.Errorf("Acme answered %d", resp.Status)
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return out, err
	}
	if len(out.Texts) != state.Count {
		return out, fmt.Errorf("Acme returned %d texts for %d", len(out.Texts), state.Count)
	}
	return out, nil
}
```

A plain error here still gets a kind from the vendor's status, as in
[Return an error](#return-an-error): a `401` is `auth`.

### Inline tags

Without `mt.tags` in the manifest, `format` is always `plain`: the texts carry no tags,
and OpenLoc places the source's inline tags in your translation itself.

With `"mt": {"tags": "xml"}`, a text with inline tags comes with `format` `xml` and
OpenLoc's XLIFF inline elements in it (`<g>`, `<x/>`, `<bpt>`, `<ept>`, `<ph>`):

```json
{ "format": "xml", "texts": ["Click <g id=\"1\">Save</g> now"] }
```

Return each tag once, around the matching words of the translation. Texts without tags
still come as `plain`.

### languages

Optional. Returns the codes the vendor translates from and into, as the vendor writes
them; OpenLoc normalizes them. Input `{"context": …}`, output:

```json
{ "sources": ["EN", "DE"], "targets": ["DE", "EN-GB"] }
```

The function may call `extsdk.HTTP`. Without it, the engine takes any language pair.

## Language model

For `ai_engine`. OpenLoc writes the prompts, splits the segments into batches, reads the
answers and retries what is missing; the module only speaks the vendor's API.

### models

Lists the models a key reaches, for the model picker and to check a saved engine.
Called with the key; may call `extsdk.HTTP`. Input `{"context": …}`, output:

```json
{
  "models": [
    {
      "id": "acme-large", "label": "Acme Large", "structured_output": true,
      "params": [
        { "key": "temperature", "label": "Temperature", "type": "number", "min": 0, "max": 2, "step": 0.1 }
      ],
      "defaults": { "temperature": 0.2 }
    }
  ]
}
```

| Field | Meaning |
|---|---|
| `id` | What `complete_request` gets as `model`; `label` is shown, `id` when left out |
| `params` | The model settings an engine may save, with the same rules as [`mt.options`](/api-docs/integrations/manifest#mt-section). OpenLoc adds its own batch limits. |
| `defaults` | The settings a new engine on the model starts with |
| `structured_output` | The model takes a JSON schema for its answer: OpenLoc sends one in `schema` |
| `deprecated` | Not offered for a new engine; an engine already on it keeps working |

OpenLoc keeps the list per organization and reads it again every 30 minutes while it is
in use.

### complete

An exchange, like [Translate](#translate): `complete_request` builds the one vendor
request, OpenLoc sends it, and `complete_response` reads the answer. Neither may call
`extsdk.HTTP`. `complete_request` input:

```json
{
  "context": { "settings": { "base_url": "https://api.acme.example.com" } },
  "model": "acme-large",
  "system": "You translate…",
  "document": "",
  "user": "…",
  "max_tokens": 4096,
  "segments": 1,
  "model_settings": { "temperature": 0.2 },
  "schema": { "type": "object" }
}
```

| Field | Meaning |
|---|---|
| `system` | The system message |
| `document` | Document context, sent as its own message before `user`; empty when the run has none. `cache_document` says it repeats on every request of the run, worth the vendor's cache mark. |
| `user` | The user message: the batch of segments |
| `max_tokens` | The answer's length limit |
| `model_settings` | The engine's saved settings, by the keys of the model's `params` |
| `schema` | The answer's JSON schema; only for a model with `structured_output` |

Send the messages as they are: their wording and the answer's format are OpenLoc's.
`complete_response` output:

```json
{ "text": "{\"results\":[…]}", "finish": "stop", "usage": { "input": 812, "output": 64 } }
```

| Field | Meaning |
|---|---|
| `text` | The model's answer, as written |
| `finish` | `stop`; `length` when the answer was cut at `max_tokens` (OpenLoc retries the batch's segments one at a time); `blocked` when the vendor withheld it, with the vendor's code in `reason`, never answer text |
| `usage` | Tokens as the vendor counts them: `input` (including cached), `output`, optional `cache_read` and `cache_write`. OpenLoc records them by provider and model. |

```go
//go:wasmexport complete_request
func completeRequest() int32 { return extsdk.HandleRequest(buildComplete) }

//go:wasmexport complete_response
func completeResponse() int32 { return extsdk.HandleResponse(readComplete) }

func buildComplete(in extsdk.CompleteRequest) (extsdk.HTTPRequest, struct{}, error) {
	messages := []map[string]string{{"role": "system", "content": in.System}}
	if in.Document != "" {
		messages = append(messages, map[string]string{"role": "user", "content": in.Document})
	}
	messages = append(messages, map[string]string{"role": "user", "content": in.User})
	body, err := json.Marshal(map[string]any{
		"model": in.Model, "messages": messages, "max_tokens": in.MaxTokens,
		"temperature": in.ModelSettings["temperature"],
	})
	if err != nil {
		return extsdk.HTTPRequest{}, struct{}{}, err
	}
	return extsdk.HTTPRequest{
		Method: "POST",
		URL:    "https://api.acme.example.com/v1/chat",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + extsdk.SecretPlaceholder,
		},
		Body: body,
	}, struct{}{}, nil
}

func readComplete(_ struct{}, resp extsdk.HTTPResponse) (extsdk.CompleteResponse, error) {
	var out extsdk.CompleteResponse
	if resp.Status != 200 {
		return out, fmt.Errorf("Acme answered %d", resp.Status)
	}
	var answer struct {
		Text   string `json:"text"`
		Stop   string `json:"stop_reason"`
		Tokens struct {
			In  int `json:"in"`
			Out int `json:"out"`
		} `json:"tokens"`
	}
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return out, err
	}
	out.Text, out.Finish = answer.Text, extsdk.FinishStop
	if answer.Stop == "max_tokens" {
		out.Finish = extsdk.FinishLength
	}
	out.Usage = extsdk.Usage{Input: answer.Tokens.In, Output: answer.Tokens.Out}
	return out, nil
}
```

### check_settings

Optional. Called when an engine is saved, after its settings passed the model's `params`,
for the combinations those cannot express. It gets no key and no `context`. Input
`{"model": "acme-large", "model_settings": {…}}`; output `{"message": "…"}` in the
user's words when the settings are refused, `{}` when they pass.

## predict

For `qe` and `ape`. Called with one batch of segments, at most the manifest's
`limits.batch_size`.

```json
{
  "context": { "source_lang": "en", "target_lang": "de" },
  "meta": {
    "file_id": "18", "file_name": "app.json",
    "project_id": "7", "project_name": "Spring release",
    "step_name": "Review", "batch_index": 0, "batch_count": 3
  },
  "rows": [
    { "id": "901", "source": "Save {1}now{/1}", "target": "Jetzt {1}speichern{/1}", "origin": "mt" }
  ]
}
```

- `origin` is `mt` for machine translation or `tm` for a memory match.
- Inline tags are written `{1}`, `{/1}`, `{2/}`. A post-edit must keep them.
- `step_name` is the workflow step running the review. `batch_index` counts from 0.

The output has one result per row you have a verdict for:

```json
{
  "rows": [
    { "id": "901", "approved": true, "score": 96 },
    { "id": "902", "approved": false, "postedit": "Speichern", "postedit_approved": false, "comment": "Wrong verb." }
  ]
}
```

| Field | Meaning |
|---|---|
| `id` | The row's `id` |
| `approved` | Approve the translation as it is |
| `postedit` | `ape` only. Replaces the translation. |
| `postedit_approved` | Approves the post-edit. With a `postedit`, this alone decides approval and `approved` is ignored. |
| `score` | Optional, 0 to 100, shown to the reviewer |
| `comment` | Optional, shown to the reviewer |

Rows may come back in any order. A row you leave out waits for a person.

## Content connector functions

A `cms_connector` lists the items of a content system, OpenLoc fetches the new and
changed ones into a project, and pushes each finished language back. OpenLoc keeps the
schedule, the change detection and the projects; the module only speaks the system's
API.

### list_items

Input `{"context": …, "cursor": "…"}`. Output one page of items:

```json
{
  "items": [
    { "id": "locales/en/app.json", "path": "locales/en/app.json", "version": "3f2a9c" }
  ],
  "next_cursor": "page-2"
}
```

- `id` stays the same for the life of the item.
- `path` is what users see.
- `version` changes whenever the content changes: a hash or a revision number. An item
  whose `version` is the one OpenLoc took in last time is not fetched again.

OpenLoc calls again with `next_cursor` until it comes back empty.

### fetch_item

Input `{"context": …, "id": "…", "version": "…"}`: the item at the version
`list_items` returned. Output `{"filename": "app.json", "content": "<base64>"}`. The
extension of `filename` decides the file format. `content` is the file's bytes, base64 in
JSON (a `[]byte` in Go).

### push_translations

Called once per finished job, so a project's languages arrive one call at a time.

```json
{
  "context": { "target_lang": "de", "config": { "branch": "main" } },
  "meta": {
    "project_id": "7", "project_name": "Spring release",
    "project_url": "https://app.example.com/projects/7", "connection_name": "Website"
  },
  "files": [
    { "item_id": "locales/en/app.json", "source_path": "locales/en/app.json", "target_lang": "de", "content": "<base64>" }
  ]
}
```

Output `{"ref": "…", "url": "…"}`, both optional: the system's name for the change, such
as a branch, and a link users can open, such as a pull request. A connector that groups
one project's languages into one change keys it on `project_id`.

## Call a vendor

`extsdk.HTTP` sends a request through OpenLoc:

```go
resp, err := extsdk.HTTP(extsdk.HTTPRequest{
	Method:  "POST",
	URL:     "https://api.example.com/v1/score",
	Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder},
	Body:    body,
})
```

- `err` is set when OpenLoc refused or could not send the request; `resp.Status` is then
  0. A vendor's error status is not an `err`: check `resp.Status`.
- `{{secret.token}}` and `{{secret.license_key}}` may stand in the path, the query, a
  header or the body, never in the host. In the URL, OpenLoc URL-encodes the value.
- Header names in `resp.Headers` are in Go's canonical form, such as `Retry-After`.

OpenLoc refuses a request with one of these errors:

| Error | Cause |
|---|---|
| `host <host> is not in allowed_hosts` | Not `https` (`http` is allowed in [dev mode](/api-docs/integrations/test-sign-update#debug-on-a-server)), or a host the manifest does not list |
| `the token may only be used in the url path or query` | A placeholder in the host, or a user name or password in the URL |
| `method <method> is not allowed` | Not `GET`, `POST`, `PUT`, `PATCH` or `DELETE` |
| `request body is too large`, `response is too large` | Over 8 MB |
| `too many requests in one call` | Over 1000 requests |
| `address not allowed`, `could not connect`, `connection failed`, after the URL | The host is a private address, it does not answer, or the connection broke |
| `redirect to host <host> is not in allowed_hosts` | A redirect away from the listed hosts |

## Return an error

Return an `*extsdk.Error` to say what OpenLoc should do next:

```go
return out, &extsdk.Error{Kind: extsdk.ErrorRateLimit, Message: "rate limited", RetryAfterSeconds: 30}
```

| `Kind` | Meaning |
|---|---|
| `auth` | The vendor refused the key. The key shows as rejected on the integration's page. |
| `rate_limit` | Too many requests; `RetryAfterSeconds` says how long to wait |
| `quota` | The account is out of credit or quota |
| `blocked` | The vendor refused the content |
| `provider` | Anything else |

`Code` holds the vendor's own error code, such as `insufficient_quota`. Logs show it in
place of `Message`, which may echo the request.

Any other error reaches OpenLoc as plain text, and the kind comes from the status of the
vendor's last answer: `401` and `403` are `auth`, `429` is `rate_limit`, the rest
`provider`.
