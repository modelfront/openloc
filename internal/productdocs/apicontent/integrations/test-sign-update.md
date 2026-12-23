---
title: "Test, sign and update"
summary: "Pin your integration's behaviour with case files that replay on the OpenLoc host, sign the zip with your own key, and ship a new version."
order: 50
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-22
sources:
  - internal/enginegolden/golden.go
  - internal/enginegolden/vendor.go
  - internal/enginegolden/replay_test.go
  - cmd/extsign/main.go
  - pkg/extsign/extsign.go
  - internal/extension/service.go
  - internal/extension/hostfn.go
  - internal/extension/custom.go
related: [integrations/first-integration, integrations/functions, integrations/manifest, integrations/publish-in-the-store]
---
## Test with case files

A case file is one call: the function, its input, each vendor request the module must
send with the vendor's answer, and the result. The replay runs your built zip on the same
host code a server runs, with a fake vendor that gives the recorded answers. It fails when
the module sends another request or returns another result.

Put the cases in a `cases/` folder next to the zip. `acme-qe/cases/predict_401.json`:

```json
{
  "function": "predict",
  "note": "A key Acme refuses.",
  "input": {
    "context": { "source_lang": "en", "target_lang": "de" },
    "meta": { "file_id": "1", "file_name": "app.json", "project_id": "1", "project_name": "Demo", "step_name": "Review", "batch_index": 0, "batch_count": 1 },
    "rows": [ { "id": "1", "source": "Hello", "target": "Hallo", "origin": "mt" } ]
  },
  "exchanges": [
    {
      "request": { "method": "POST", "url": "https://api.acme.example.com/v1/score" },
      "response": { "status": 401 }
    }
  ],
  "error": { "kind": "auth", "message": "Acme refused the API key" }
}
```

- `exchanges[].response` is the fake vendor's answer: `status`, optional `headers`, and
  `body` (JSON) or `body_text`.
- A case ends with `output`, the function's result, or `error`: its `kind`, and text the
  message must contain.
- `note` says what the case pins, for the next reader.
- For an `mt_engine`, `"function": "translate"` runs `translate_request`, the one
  exchange and `translate_response`, with `input` as the request's input and `output`
  as the response's output; for an `ai_engine`, `"function": "complete"` does the same
  with `complete_request` and `complete_response`. The replay runs these cases twice: each in a new sandbox,
  then all in one sandbox, as a server reuses it. State kept between calls shows up there.

You write `input` and the vendor's answers. The replay can record the rest: write
`"output": {}` and the request's `method` and `url`, then run it with `-update`. It
fills in the headers, the body and the output from what the module does. Read the
result before you keep it.

Run the replay from the OpenLoc source. `ENGINEGOLDEN_DIR` is the folder that holds your
integration folders; each one needs `manifest.json`, exactly one built zip and
`cases/`:

```bash
cd work/openloc
ENGINEGOLDEN_DIR=.. go test -count=1 -run TestReplay ./internal/enginegolden
```

```bash
ENGINEGOLDEN_DIR=.. go test -count=1 -run TestReplay ./internal/enginegolden -args -update
```

Run `make` in your integration first: the replay tests the zip, not the source. When
your manifest has a `token` setting, every recorded request must send `{{secret.token}}`;
a request without it fails with `request 1 sends no key`.

## Debug on a server

**Logs** in the account menu lists every request an integration sends, with its
status, its body and the vendor's answer, and the placeholders in place of the keys.
On OpenLoc's hosting the module's own output (`fmt.Println`, log lines) is not kept:
put what you need to see in the message of the error you return.

On your own server, start OpenLoc with `EXTENSION_DEV_MODE=on` to debug a **Custom**
integration. On the Docker stack, set it in `deploy/.env` and start the stack again. To run OpenLoc on your machine, follow the
[development guide](https://github.com/modelfront/openloc/blob/main/docs/development.md):
`make dev` starts the services, then `make fresh` starts OpenLoc with dev mode on. With
dev mode:

- The server log shows the module's output (action `extension-module-output`) and the
  text of the errors it returns (action `extension-module-error`).
- `allowed_hosts` may list host names without a dot, such as `localhost`, the module
  may call them over plain `http`, and its requests may reach private addresses, so it
  can call a vendor running on your machine. Upload the zip with dev mode on too.
- An uploaded connector with a [`sign_in` block](/api-docs/integrations/manifest#sign-in) may use
  the client id the server's operator set for its `id`.

Never turn dev mode on for a server other people use.

## Ship a new version

Raise `version` in the manifest, run `make`, and upload the new zip on **Integrations**
the same way. A zip with the `id` of an integration your organization has replaces it:
its keys, repos and steps keep working, and so do the name, description and logo the
organization saved for it.

The upload form takes optional `name`, `description` and `icon` (a PNG) fields next to
`file`. They set what OpenLoc shows for the integration; a `description` sent empty
clears it. Without them it shows the first it finds of: the Store's listing, the values
the organization saved, then the manifest. When none of these gives a name, the upload
fails and asks for one. A name is at most 80 characters, a description 500. A zip the
Store signed ignores the fields: its listing names it.

## Sign a zip

A signature ties every later version to your key: once a signed zip is uploaded, the
organization accepts a new version of that integration only when it is signed with the
same key. An unsigned zip installs as **Custom** too; signing does not change the
trust level.

Sign with `extsign`, from the OpenLoc source:

```bash
cd work/openloc
go run ./cmd/extsign keygen -out ../acme.key
go run ./cmd/extsign sign -key ../acme.key -o ../acme-qe-1.0.0.signed.zip ../acme-qe/acme-qe-1.0.0.zip
go run ./cmd/extsign verify ../acme-qe-1.0.0.signed.zip
```

`keygen` prints the public key and writes the private key to the file, readable only by
you. `verify` prints the id, the version and the developer key the zip is signed with.

Keep the private key safe and backed up. Without it, the only way to ship a new version
is to remove the integration and add it again, and removing an integration deletes its
keys:

```text
This zip is not signed with the developer key of the version you have. Remove the integration first, then add it again.
```

Do not sign while you are still trying things out: an unsigned test upload is easy to
replace, a signed one only with the same key.

The OpenLoc Integration Store takes signed zips only:
[Publish in the Store](/api-docs/integrations/publish-in-the-store).
