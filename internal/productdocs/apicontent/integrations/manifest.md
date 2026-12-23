---
title: "Manifest"
summary: "Every field of manifest.json, the rules OpenLoc checks at upload, and the messages it answers with."
order: 30
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - pkg/extsdk/contract.go
  - pkg/extsdk/cms.go
  - pkg/extsdk/extension.mk
  - internal/extension/manifest.go
  - internal/extension/manifest_cms.go
  - internal/extension/oauth.go
  - internal/extension/signin.go
  - internal/extension/package.go
  - internal/extension/service.go
  - internal/extension/trust.go
  - internal/extension/sdklevel.go
related: [integrations/how-integrations-work, integrations/functions, integrations/first-integration]
---
`manifest.json` sits at the root of the zip. OpenLoc reads it strictly: a field it does
not know refuses the upload.

## Fields

| Field | Required | Rules |
|---|---|---|
| `id` | Yes | 1 to 40 lowercase letters, digits or dashes, starting with a letter or digit. Uploading a zip with an id your organization has replaces that integration. |
| `name` | From SDK level 3 no; before, yes | 1 to 80 characters when given. Shown on **Integrations** only where the Store has no listing for the integration (see below). A zip uploaded by hand without a name asks the admin for one. |
| `version` | Yes | 1 to 40 characters, such as `1.2.0`. |
| `api_version` | Yes | `1`. |
| `description` | No | At most 500 characters. |
| `capabilities` | Yes | `mt_engine`, `ai_engine`, `qe`, `ape`, `cms_connector`; see [Capabilities](/api-docs/integrations/how-integrations-work#capabilities). Each at most once; `mt_engine` and `cms_connector` alone. |
| `settings` | Yes | What the admin enters with the key; see [Settings](#settings). |
| `allowed_hosts` | Yes | The only hosts the module may call; see [Allowed hosts](#allowed-hosts). |
| `limits` | No | See [Limits](#limits). |
| `entry` | Yes | The `.wasm` file at the root of the zip, such as `extension.wasm`. |
| `icon` | No | A `.png` file at the root of the zip: square, 16 to 512 pixels wide, at most 64 KB. |
| `mt` | No | `mt_engine` only; see [MT section](#mt-section). |
| `config` | No | `cms_connector` only; see [Config fields](#config-fields). |
| `auth` | No | OAuth client credentials; see [OAuth](#oauth). |
| `sign_in` | No | From SDK level 4, `cms_connector` only; see [Sign-in](#sign-in). |

The Store's listing names, describes and draws an integration it lists. The manifest's
`name`, `description` and `icon` show only where there is no listing: a zip uploaded by
hand, or a server that cannot reach the Store.

Never write `sdk_level` yourself: the build adds it (see
[SDK level](/api-docs/integrations/how-integrations-work#sdk-level)), and refuses a source
manifest that has it. The build also needs `"api_version": 1,` on a line of its own.

## Settings

Each setting is `{"key", "label", "secret", "default"}`. Three keys exist:

| `key` | Rules | In the module |
|---|---|---|
| `token` | Required, `"secret": true`. The API key, saved encrypted. | `{{secret.token}}` in a request |
| `base_url` | Optional, not secret. A `default` must be an `https` URL (`http` too in [dev mode](/api-docs/integrations/test-sign-update#debug-on-a-server)). The admin may set another address with the key. | `Context.Settings["base_url"]` |
| `license_key` | Optional, `"secret": true`, no `default`. For an integration that sells its own licenses. | `{{secret.license_key}}` in a request; empty when none is saved. Filled in for `predict`, `check_key` and a content connector's functions; an MT or AI engine's `translate_request`, `languages`, `complete_request` and `models` get `{{secret.token}}` alone. |

Every setting needs a `label`, which the key form shows.

## Allowed hosts

Each entry is a lowercase host name with a dot (in [dev mode](/api-docs/integrations/test-sign-update#debug-on-a-server) also one without, such as
`localhost`), and an optional port:
`api.example.com`, `api.example.com:8443`. An entry without a port matches only URLs that
name no port.
`{settings.base_url}` allows the host of the address saved with the key, and needs a
`base_url` setting.

## Limits

| Field | Default | Rules |
|---|---|---|
| `batch_size` | 30 | 1 to 100. The most rows OpenLoc sends in one `predict` call, or texts in one `translate_request`. |
| `requests_per_second` | none | 0 to 100. Caps the integration's requests per key, or per signed-in connection, across all calls running at once on a server. `0` or left out: no cap. |

## MT section

```json
"mt": {
  "tags": "xml",
  "options": [
    {
      "key": "formality", "label": "Formality", "type": "enum",
      "description": "Tone of the translation",
      "options": [
        { "value": "formal", "label": "Formal" },
        { "value": "informal", "label": "Informal" }
      ]
    }
  ]
}
```

`tags` is `"xml"` when the vendor keeps inline XML tags in place itself; see
[Inline tags](/api-docs/integrations/functions#inline-tags). Left out, OpenLoc sends
plain text and places the tags itself.

`options` are the fields of an MT engine built on the integration. Each engine saves its
own values, which reach the module in `context.options`.

| Field | Rules |
|---|---|
| `key` | 1 to 40 lowercase letters, digits or underscores, starting with a letter; unique |
| `label` | Required, shown on the engine form |
| `type` | `string`, `number`, `integer`, `boolean` or `enum` |
| `options` | `enum` only: `[{"value", "label"}]` |
| `min`, `max`, `step` | Optional numbers; `min` not above `max` |
| `default` | Optional number |
| `description` | A hint shown with the field |

## Config fields

A `cms_connector` declares the fields an admin fills in on each repo, besides the
settings: a repository name, a branch, file patterns. At most 20.

| Field | Rules |
|---|---|
| `key` | 1 to 40 lowercase letters, digits or underscores, starting with a letter. Not `token`, `base_url` or `license_key`. |
| `label` | 1 to 80 characters. |
| `type` | `string` (one line), `text` (several lines), `select` (one of `options`), `bool` (`"true"` or `"false"`). |
| `required` | `true` or left out. |
| `default` | A valid value of the type. |
| `help` | At most 300 characters, shown under the field. |
| `options` | `select` only: `[{"value": "draft", "label": "Save as draft"}]`. |

A saved value is at most 2000 characters. The module reads the values in
`Context.Config`, by key.

## OAuth

With `auth`, the `token` setting is an OAuth client secret. OpenLoc trades it for an
access token with the client credentials grant, keeps the access token until it expires,
and puts it in `{{secret.token}}`. The module never sees either.

```json
"auth": {
  "type": "oauth_client_credentials",
  "token_url": "{settings.base_url}/oauth/tokens",
  "client_id_field": "client_id",
  "scope": "read write"
}
```

- `token_url` is an `https` URL whose host is in `allowed_hosts`, or
  `{settings.base_url}` followed by a path, with `{settings.base_url}` in
  `allowed_hosts`.
- `client_id_field` names a required config field that holds the client id.
- `scope` is optional.

## Sign-in

With `sign_in`, an admin can connect by signing in to the content system instead of
pasting a secret. OpenLoc runs the OAuth authorization code flow with PKCE, keeps the
refresh token, and puts the access token in `{{secret.token}}`: the module works the same
way for both kinds of connection.

```json
"sign_in": {
  "authorize_path": "/oauth2/authorize",
  "token_path": "/oauth2/token",
  "scope": "api refresh_token",
  "logins": [{ "label": "Production", "url": "https://login.example.com" }],
  "base_url_field": "instance_url"
}
```

- `logins` lists where to sign in, such as production and sandbox. Each `url` is an
  `https` address with no path, and its host is in `allowed_hosts`. The two paths are
  added to the login the admin picks.
- `base_url_field` is optional: the field of the token answer that holds the account's own
  `https` address. It becomes the connection's `base_url`, and needs `{settings.base_url}`
  in `allowed_hosts`. Without it, `base_url` is the login.
- The vendor's app must give refresh tokens and need no client secret.
- The form offers signing in only on a server whose operator set a client id for the
  integration, and only for a pre-installed integration or one from the Store. An uploaded
  zip can use it in
  [dev mode](/api-docs/integrations/test-sign-update#debug-on-a-server). An integration with
  a `license_key` setting is always connected with a key.
- Keep `auth` or a plain token beside it: that is how the integration is connected where
  signing in is not offered. A signed-in connection leaves the `client_id_field` empty.

## Upload errors

The upload answers with one of these messages, shown under **Upload zip file**.
`<…>` stands for the value in your zip.

**The zip**

- `the file is larger than 32 MB`
- `the file is not a zip`
- `manifest.json is missing from the zip root`
- `manifest.json is too large`
- `<entry> is missing from the zip root`
- `<entry> is not a WASM module`
- `<icon> is not a PNG image`
- `<icon> must be square, 16 to 512 pixels wide`
- `<icon> must be at most 64 KB`

**The manifest**

- `manifest.json is not valid: <reason>`: not JSON, or a field OpenLoc does not know.
- `This integration needs a newer OpenLoc (SDK level <n>; this server has <m>).`
- `id must be 1-40 lowercase letters, digits or dashes`
- `name must be 1-80 characters`: a name is required below SDK level 3, and at most 80 characters from level 3.
- `This zip does not name its integration. Give it a name.`: no name in the manifest or a Store listing; the upload dialog asks for one.
- `version must be 1-40 characters`
- `api_version <n> is not supported (this server supports 1)`
- `capabilities must list at least one of: qe, ape, cms_connector, mt_engine, ai_engine`
- `capability "<name>" cannot be combined with another`
- `settings must include a secret "token"`
- `setting "<key>" is not supported (use "token", "base_url" or "license_key")`
- `setting "<key>" must be secret`
- `allowed host "<host>" must be a lowercase host name such as api.example.com`
- `allowed host "<host>" has no dot: hosts such as localhost need dev mode (EXTENSION_DEV_MODE=on), which is off on this server`
- `allowed_hosts uses {settings.base_url} but settings has no "base_url"`
- `limits.batch_size must be between 1 and 100`
- `entry must name a .wasm file at the root of the zip`
- `config fields are allowed only for a cms_connector`
- `sign_in is only for a cms_connector`
- `sign_in.<field> must be a path starting with /`
- `sign_in.logins must list at least one login`
- `sign_in.logins: every login needs a label`
- `sign_in.logins: "<url>" must be an https address with no path`
- `sign_in.logins: host <host> must be listed in allowed_hosts`
- `sign_in.base_url_field needs {settings.base_url} in allowed_hosts`
- `mt is only for the "mt_engine" capability`
- `mt.tags must be empty or "xml"`
- `mt.options: key "<key>" must be 1-40 lowercase letters, digits or underscores`
- `mt.options: enum "<key>" needs options`

**The organization**

- `id "<id>" is reserved; choose another id`
- `id "<id>" is taken by an integration this server installs for every organization; choose another id`
- `This organization does not allow custom integrations. An owner or admin can change which ones may be added under OpenLoc Integration Store → Allowed integrations.`
- `This zip is not signed with the developer key of the version you have. Remove the integration first, then add it again.` See [Sign a zip](/api-docs/integrations/test-sign-update#sign-a-zip).
- `invalid signature: <reason>`
