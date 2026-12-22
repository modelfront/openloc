---
title: "Your first integration"
summary: "Build a quality estimation integration in Go, upload it to your organization and watch it review a translation."
order: 20
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-18
sources:
  - internal/extension/details.go
  - internal/extension/handler_details.go
  - pkg/extsdk/contract.go
  - pkg/extsdk/guest.go
  - pkg/extsdk/extension.mk
  - internal/extension/handler.go
  - internal/extension/service.go
  - web/src/pages/integrations/NewIntegrationDialog.tsx
related: [integrations/how-integrations-work, integrations/functions, integrations/test-sign-update, integrations/publish-in-the-store]
---
The example is `acme-qe`: it sends a batch of translations to a made-up vendor at
`api.acme.example.com`, approves the ones scoring 90 or more, and passes on the vendor's
post-edits for a person to check. Swap in your vendor's API as you go. For a machine
translation integration or a language model, the steps are the same with the functions
in [Translate](/api-docs/integrations/functions#translate) or
[Language model](/api-docs/integrations/functions#language-model).

The finished example is
[`examples/acme-qe`](https://github.com/modelfront/openloc/tree/main/examples/acme-qe)
in the OpenLoc source. [Download the source as a zip](https://github.com/modelfront/openloc/archive/refs/heads/main.zip),
unzip it and run `make` in `examples/acme-qe`: it builds there as it is. To copy it
elsewhere, change `../..` to `../openloc` in its `go.mod` and `Makefile`.

You need Go and `make`. The build downloads the Go release it needs (1.26.9) on first
use, so every build of the same source gives the same bytes.

## 1. Get the SDK

The SDK is the package `openloc/pkg/extsdk` in the
[OpenLoc source code](https://github.com/modelfront/openloc). Clone it next to your
integration:

```bash
git clone https://github.com/modelfront/openloc.git work/openloc
```

```text
work/
  openloc/    the OpenLoc source code
  acme-qe/    your integration
```

`acme-qe/go.mod` points `openloc` at that folder:

```text
module example.com/acme-qe

go 1.26.9

require openloc v0.0.0

replace openloc => ../openloc
```

Run `go mod tidy` in `acme-qe/` once the code below is in place.

## 2. Write the manifest

`acme-qe/manifest.json`:

```json
{
  "id": "acme-qe",
  "name": "Acme QE",
  "version": "1.0.0",
  "api_version": 1,
  "description": "Quality estimation and post-editing by Acme.",
  "capabilities": ["qe", "ape"],
  "settings": [
    { "key": "token", "label": "API key", "secret": true }
  ],
  "allowed_hosts": ["api.acme.example.com"],
  "limits": { "batch_size": 50, "requests_per_second": 10 },
  "entry": "extension.wasm"
}
```

Keep `"api_version": 1,` on a line of its own: the build adds `sdk_level` after it.
[Manifest](/api-docs/integrations/manifest) lists every field.

## 3. Write the module

`acme-qe/main.go`. Each `//go:wasmexport` function is one function OpenLoc calls;
`extsdk.Handle` reads the JSON input, runs your code and writes the JSON output or the
error.

```go
//go:build wasip1

package main

import (
	"encoding/json"
	"fmt"

	"openloc/pkg/extsdk"
)

func main() {}

const api = "https://api.acme.example.com/v1"

//go:wasmexport predict
func predict() int32 { return extsdk.Handle(runPredict) }

//go:wasmexport check_key
func checkKey() int32 { return extsdk.Handle(runCheckKey) }

type acmeRow struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Target string `json:"target"`
}

type acmeVerdict struct {
	ID       string  `json:"id"`
	Score    int     `json:"score"`
	Postedit *string `json:"postedit"`
}

func runPredict(in extsdk.PredictRequest) (extsdk.PredictResponse, error) {
	var out extsdk.PredictResponse
	rows := make([]acmeRow, len(in.Rows))
	for i, r := range in.Rows {
		rows[i] = acmeRow{r.ID, r.Source, r.Target}
	}
	body, err := json.Marshal(map[string]any{
		"source_lang": in.Context.SourceLang,
		"target_lang": in.Context.TargetLang,
		"rows":        rows,
	})
	if err != nil {
		return out, err
	}
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method: "POST",
		URL:    api + "/score",
		Headers: map[string]string{
			"Content-Type":  "application/json",
			"Authorization": "Bearer " + extsdk.SecretPlaceholder,
		},
		Body: body,
	})
	if err != nil {
		return out, err
	}
	if err := vendorError(resp); err != nil {
		return out, err
	}
	var verdicts []acmeVerdict
	if err := json.Unmarshal(resp.Body, &verdicts); err != nil {
		return out, err
	}
	for _, v := range verdicts {
		score := v.Score
		res := extsdk.PredictResult{ID: v.ID, Approved: score >= 90, Score: &score}
		if v.Postedit != nil {
			ok := false // a post-edit goes to a person
			res.Postedit, res.PosteditApproved = v.Postedit, &ok
		}
		out.Rows = append(out.Rows, res)
	}
	return out, nil
}

func runCheckKey(extsdk.CheckKeyRequest) (struct{}, error) {
	resp, err := extsdk.HTTP(extsdk.HTTPRequest{
		Method:  "GET",
		URL:     api + "/account",
		Headers: map[string]string{"Authorization": "Bearer " + extsdk.SecretPlaceholder},
	})
	if err != nil {
		return struct{}{}, err
	}
	return struct{}{}, vendorError(resp)
}

// vendorError turns a vendor status into an error kind.
func vendorError(resp extsdk.HTTPResponse) error {
	switch {
	case resp.Status == 200:
		return nil
	case resp.Status == 401 || resp.Status == 403:
		return &extsdk.Error{Kind: extsdk.ErrorAuth, Message: "Acme refused the API key"}
	case resp.Status == 429:
		return &extsdk.Error{Kind: extsdk.ErrorRateLimit, Message: "Acme rate limit"}
	}
	return &extsdk.Error{Kind: extsdk.ErrorProvider, Message: fmt.Sprintf("Acme answered %d", resp.Status)}
}
```

`extsdk.SecretPlaceholder` is `{{secret.token}}`: OpenLoc puts the saved API key there
when it sends the request.

## 4. Build the zip

`acme-qe/Makefile`:

```makefile
NAME := acme-qe
SRCS := main.go
OPENLOC_DIR ?= ../openloc
include $(OPENLOC_DIR)/pkg/extsdk/extension.mk
```

Add `EXTRA := icon.png` to ship an icon, and `"icon": "icon.png"` to the manifest.

```bash
make
```

The build writes `acme-qe-1.0.0.zip`, named after the manifest's `version`.

## 5. Upload it

An owner or admin opens **Integrations**, clicks **New integration**, then **Upload
zip file**, and picks the zip. OpenLoc checks the zip first. A zip the server refuses
shows the reason; the messages are listed in
[Manifest](/api-docs/integrations/manifest#upload-errors). Then the dialog shows
**Name**, **Description** and **Logo**, filled from the zip, and the owner or admin can
change them before **Add integration**. A zip whose manifest has no name needs one
typed here. The integration shows as **Custom** and its page opens.

To upload without the dialog, `POST /api/ai/extensions` takes the zip in the form field
`file`, and the optional fields `name`, `description` and `icon` (a square PNG of at
most 64 KB) override what the zip says.

On the integration's page, add the vendor's API key under **Keys**. OpenLoc runs
`check_key` with it before it saves; an integration without `check_key` saves the key
unchecked.

## 6. Run it

Pick **Acme QE** in a QE+APE step of a workflow and run a project through it. Every
request your integration sends is listed on **Logs** in the account menu, with the
`{{secret.token}}` placeholder in place of the key. Owners, admins and project managers
see it, when the server keeps a log.

Then add case files, so a change to the code cannot break it unnoticed:
[Test, sign and update](/api-docs/integrations/test-sign-update).
