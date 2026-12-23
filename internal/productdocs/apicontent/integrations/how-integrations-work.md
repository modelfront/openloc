---
title: "How integrations work"
summary: "An integration is a zip file: manifest.json and a WebAssembly module. OpenLoc runs the module in a sandbox and sends its vendor requests for it."
order: 10
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - pkg/extsdk/contract.go
  - pkg/extsdk/cms.go
  - pkg/extsdk/engines.go
  - internal/extension/exchange.go
  - internal/mtengine/types.go
  - internal/aiengine/modelselection.go
  - internal/extension/runtime.go
  - internal/extension/hostfn.go
  - internal/extension/package.go
  - internal/extension/service.go
  - internal/extension/trust.go
  - internal/extension/sdklevel.go
  - internal/extension/custom.go
  - internal/ai/extensions.go
related: [integrations/first-integration, integrations/manifest, integrations/functions, integrations/test-sign-update]
---
An integration connects OpenLoc to a vendor or a content system. It is a zip file with
`manifest.json` and a WebAssembly module at its root. The manifest says what the
integration does and which hosts it may call. The module exports functions that OpenLoc
calls with JSON input and that return JSON output.

## Capabilities

The manifest's `capabilities` say what OpenLoc uses the integration for:

| Capability | What OpenLoc calls it for | Functions |
|---|---|---|
| `mt_engine` | Machine translation | `translate_request`, `translate_response`, optional `languages` and `check_key` |
| `ai_engine` | A language model: OpenLoc writes the prompts, the model answers them | `complete_request`, `complete_response`, `models`, optional `check_key` and `check_settings` |
| `qe` | Quality estimation: approve a translation, or leave it for a person | `predict`, optional `check_key` |
| `ape` | Post-editing: return a better translation, approved or not | `predict`, optional `check_key` |
| `cms_connector` | A content connector: list the items of a content system, fetch the new or changed ones, push the translations back | `list_items`, `fetch_item`, `push_translations`, optional `check_key` |

An integration may list `qe`, `ape` or both, with or without `ai_engine`. An
`mt_engine` or a `cms_connector` cannot list another capability. [Functions](/api-docs/integrations/functions) gives the input
and output of each function.

An owner or admin adds the integration's API key on its page under **Integrations**.
Then:

- An `mt_engine` is a **Provider** when someone creates an MT engine on the **Engines**
  tab of **MT**, with its key and the options its manifest declares. An MT router sends
  languages to it like to any other engine.
- An `ai_engine` is a **Provider** for AI engines on **AI** and for LLM translation
  engines on **MT**, like the pre-installed language models: someone picks one of the
  models its `models` function lists, its model settings and a prompt. It never serves
  the Assistant.
- A `qe` or `ape` integration is a **Provider** for a QE+APE AI engine. Its model is the
  integration's id, and it takes no prompt: its `predict` decides. With `ai_engine`
  too, the same key also offers its models.
- A `cms_connector` gets its repos on its page, each with its own access token (or
  sign-in) and settings.

## The sandbox

The module has no network or file access of its own. It reaches a vendor only through the
host function `http_request`:

- Only `https` (also `http` for a **Custom** integration in [dev mode](/api-docs/integrations/test-sign-update#debug-on-a-server)), and only the
  hosts in the manifest's `allowed_hosts`. A redirect must stay
  on them too.
- The module never holds the API key. It writes `{{secret.token}}` where the key belongs,
  in the path, query, headers or body, and OpenLoc fills it in. The response comes back
  with the key replaced by `REDACTED`.
- The methods are `GET`, `POST`, `PUT`, `PATCH` and `DELETE`.

An `mt_engine` translates in two steps: `translate_request` builds the vendor request,
OpenLoc sends it, and
`translate_response` reads the answer. Neither step may call `http_request`; see
[Translate](/api-docs/integrations/functions#translate).

Keep no state between calls: a call may run in a new sandbox, or in one that an earlier
call of the same organization used.

## Limits

| Limit | Value |
|---|---|
| One function call, its HTTP requests included | 2 minutes |
| HTTP requests in one call | 1000 |
| Request body, response body | 8 MB each |
| Redirects per request | 5 |
| Module memory | 256 MB |
| Zip file | 32 MB |
| WebAssembly module | 64 MB |
| `manifest.json` | 64 KB |
| Icon | PNG, square, 16 to 512 pixels wide, at most 64 KB |

`limits.batch_size` and `limits.requests_per_second` in the manifest set how OpenLoc
calls your integration; see [Manifest](/api-docs/integrations/manifest#limits).

## Custom and Verified

A zip uploaded to an organization is **Custom**: only that organization has it, and it
runs at the organization's own risk. An integration from the OpenLoc Integration Store
is **Verified**: OpenLoc reviewed it. A version whose source code the Store's team also
read shows **Source reviewed** beside **Verified**
([Publish in the Store](/api-docs/integrations/publish-in-the-store#send-the-source-code)). Owners and admins choose which of the two may be
added, under **Allowed integrations** on the **OpenLoc Integration Store** page. By
default both are allowed.

## Name, description and logo

OpenLoc shows each field from the first of these that has it:

1. The Store's catalog, while the server is connected to the Store.
2. The Store's listing signed into the zip when the Store approved it.
3. The saved value: what an owner or admin entered in the upload dialog or in **Edit
   details**, which a new version keeps.
4. The manifest.

From SDK level 3 the manifest's `name` is optional, and so are `description` and `icon`.
A zip with none of them, no Store listing and no saved name is refused with "This zip does
not name its integration. Give it a name." Enter one in the upload dialog. A zip that
sets them keeps working. **Edit details** is for an integration uploaded by hand; one
from the Store answers `409` with code `store_listed`.

## SDK level

The SDK level is a whole number that goes up when the SDK gets something new an
integration can use. The build writes it into the zip's manifest as `sdk_level`. A server
runs a zip only when its own level is at least the zip's; otherwise the upload answers:

```text
This integration needs a newer OpenLoc (SDK level 2; this server has 1).
```

Account menu → **About** shows a server's level under **Integration SDK level**. The
build takes the level of the OpenLoc source you build with, so build with the source of
the oldest OpenLoc version your integration must run on.
