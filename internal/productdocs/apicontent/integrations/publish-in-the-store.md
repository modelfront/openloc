---
title: "Publish in the Store"
summary: "Sign your zip, upload it on the Store's developer portal, with its source code if you want the Source reviewed level, and offer it to every OpenLoc user after review."
order: 60
roles: [owner, admin, project_manager, linguist]
updated_at: 2026-12-18
sources:
  - cmd/extsign/main.go
  - pkg/extsdk/extension.mk
  - pkg/storeapi/catalog.go
  - web/src/pages/integrations/IntegrationPage.tsx
  - internal/extension/trust.go
  - internal/extension/sdklevel.go
  - web/src/pages/integrations/NewIntegrationDialog.tsx
related: [integrations/first-integration, integrations/test-sign-update, integrations/how-integrations-work]
---
The OpenLoc Integration Store lists integrations for every OpenLoc user. You upload on its developer portal at [store.openloc.com](https://store.openloc.com), and our team reviews each version before it is listed. Once approved, it shows as **Verified**, and any organization can add it from **Integrations**. A version you upload with its source code can get the second level, **Source reviewed**: see [Send the source code](#send-the-source-code).

## Make a signing key

Every zip you upload to the Store is signed with your key. Make one with `extsign keygen`, as in [Sign a zip](/api-docs/integrations/test-sign-update#sign-a-zip); keep the public key it prints for your profile.

## Set up your developer account

1. Sign in on the developer portal with your work email or Google.
2. On **Developer profile**, fill in **Display name**, **Legal name** and **Ed25519 public key** (the key `keygen` printed), tick the box for the Developer Terms, and click **Save profile**.
3. On **Team**, add the people you work with. The whole team shares the profile and its key.

## Upload a version

1. On the portal, create the integration: its **Integration id** (the `id` in `manifest.json`) and its listing: name, summary, description, pricing note, homepage, support email and source code link. OpenLoc shows a short description on the integration's page, never the full one, with an **Open in the Store** link to your Store page, where the full description is read.
2. Build the zip with `make` and sign it with `extsign sign`, as in [Sign a zip](/api-docs/integrations/test-sign-update#sign-a-zip).
3. On the integration's page, click **Upload a version** and pick the signed zip. Every upload needs a new `version`.

The portal shows each version's status: **Waiting for review**, **Published**, or **Rejected** with the reason. An approved version is counter-signed by the Store and listed.

## Change the listing

The listing names your integration everywhere in OpenLoc. Change the name, summary, description or logo on the portal; no new version is needed. OpenLoc servers connected to the Store show the new name and summary the next time someone there opens **Integrations** (the catalog is kept for at most 5 minutes). At approval the Store signs the listing, logo included, into the zip, so servers that cannot reach the Store show the listing of the version they run. A new logo goes live with no staff review.

An organization's own upload keeps the name, description and logo its owner or admin gave it; the listing does not change those. From SDK level 3 the manifest `name` is optional, because the listing names the integration.

## Send the source code

Sending the source code is your choice, for each version. With it, the Store checks that your zip is built from that source, our team reads the source, and the version can be listed as **Verified** and **Source reviewed**. Without it, the version can be **Verified**.

The Store builds the source itself and compares the module with the one in your zip. So the source must hold everything the build needs, and the zip must be the build of exactly that source. `make source` does both:

```bash
cd work/acme-qe
make source
```

It runs `go mod vendor`, which copies every dependency, the SDK included, into a `vendor/` folder. Then it builds the zip again, now from `vendor/`, and writes two files:

| File | What it is |
|---|---|
| `acme-qe-1.0.0.zip` | The zip. Sign it, then pick it as **Zip file**. |
| `acme-qe-1.0.0-source.zip` | The source archive. Pick it as **Source code**, unsigned. |

Always upload the pair that one `make source` wrote. A zip built before `go mod vendor` has other bytes than the build from `vendor/`, and the Store rejects it.

The source archive holds `go.mod`, `go.sum`, `manifest.json`, the files in `SRCS` and `vendor/`; the files in `EXTRA`, such as the icon, are not in it. To check it yourself, unpack it into an empty folder and run the Store's build there. The module must have the SHA-256 of the `extension.wasm` in your zip:

```bash
GOTOOLCHAIN=go1.26.9 GOOS=wasip1 GOARCH=wasm CGO_ENABLED=0 GOFLAGS=-mod=vendor go build -trimpath -buildvcs=false -buildmode=c-shared -o extension.wasm .
```

Rules for the archive:

- `go.mod` and `manifest.json` at its root, with the Go files of the module. The manifest is the one in the zip, without `sdk_level`.
- The Store builds with the Go release that built your zip, and it has a build for some releases only: today go1.26.9, which `make` always uses. The upload form names them. A zip built with another release is refused when it comes with source code; without source code it is accepted.
- At most 8 MB, 2,000 files and 2 MB a file, and about 960 KB once packed for the build.
- No network during the build: what is not in `vendor/` is not there.

The upload is refused at once when the archive is not a clean zip, when its manifest is not the zip's, or when the zip was built with a Go release the Store has no build for. A refused upload does not use up the version. Otherwise the version shows **Being built** while the Store builds the source. Then one of these:

| Result | What happens |
|---|---|
| The build is your module | The version waits for review. The reviewer reads the source and may approve it as Source reviewed. |
| The build is another module | The Store rejects the version. The reason gives both SHA-256 values. |
| The source does not build | The Store rejects the version. The compiler's output is on the portal and in your email. |

A rejected version number is used up: fix the cause, raise `version` and upload again.

The source code stays in the Store. It is never part of the zip an organization installs, and no OpenLoc server gets it. You can delete it on the portal at any time; a listed version then stays Verified and loses Source reviewed.

## Ship an update

Build a new zip with a higher `version`, sign it with the same key, and upload it. After approval, organizations that have the integration see **Update available** and click **Update** on its page.

A server runs a version only when its own SDK level is at least the version's `sdk_level`. A server that is older shows **Needs newer OpenLoc** instead of **Add** or **Update**, and keeps running the version it has. See [SDK level](/api-docs/integrations/how-integrations-work#sdk-level) for which source to build with.
