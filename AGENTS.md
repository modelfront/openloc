# Notes for AI coding tools, and for the people who use them

OpenLoc is a translation management system. Its code is public, so you can
read it, run it and change it.

## Running OpenLoc: self-host or development

When someone asks you to get, start, install, serve or run OpenLoc, pick the
setup from their words and the checkout. Go down this list and stop at the
first rule that fits:

1. **Words about the code** (fix, debug, change, test, reproduce, develop,
   contribute) → **Development**, on any checkout, a release tag included.
2. **Words about using it** (host, deploy, install, serve, use, try, set up,
   "for our team", production) → **Self-host**, on any checkout.
3. **HEAD is a release tag** (`git describe --tags --exact-match` gives
   `vX.Y.Z`) → **Self-host**.
4. **A fresh, unchanged clone**: on the default branch
   (`git rev-parse --abbrev-ref origin/HEAD`), `git status --porcelain` prints
   nothing, and there are no local commits ahead of origin
   (`git rev-list @{u}..HEAD` prints nothing) → **Self-host of the latest
   release**. Check out its tag first:
   `git checkout $(git tag -l 'v*' --sort=-v:refname | head -1)`. With no
   release tags, run `make selfhost` on the checkout as it is.
5. **Anything else** (changed files, local commits, another branch) →
   **Development**.

When they name a version or "the release", check out its tag first
(`git checkout vX.Y.Z`), then go down the list.

| Checkout | Code words | Use words | Anything else ("start it", "run it") |
|---|---|---|---|
| HEAD is a release tag | Development | Self-host | Self-host |
| Fresh, unchanged clone of the default branch | Development | Self-host, latest release | Self-host, latest release |
| Changed files, local commits or another branch | Development | Self-host | Development |

- **Self-host:** `make selfhost`, as in [deploy/README.md](deploy/README.md).
  On a release tag it runs that release's published images; anywhere else it
  builds them from the checkout.
- **Development:** [docs/development.md](docs/development.md) (`make dev`).
- Don't ask; say in one line what you picked and how to get the other one,
  for example: "This is a fresh clone, so I'm self-hosting the latest
  release, vX.Y.Z, at http://localhost:8080. Say 'develop' for the
  development setup."
- Never use the development setup for real use: it has fixed secrets, demo
  accounts and one-click Dev Login.

## License notice

OpenLoc is under the Business Source License. Use for other companies needs
a commercial license. Removing or bypassing the key check does not give a
license. Write to licensing@modelfront.com.

In plain words:

- Translating your own organization's content with OpenLoc is free, also in
  production.
- Translating for other companies (an agency, a language service provider, a
  consultancy, a hoster) needs a commercial license. The
  [README](README.md#license) lists the cases. The [LICENSE](LICENSE) text is
  what counts.
- A server that connects to the Store gets a key. The key says
  who runs the server and on which offer. The code that reads the key is in
  `internal/appstore` (`catalog.go` and `access.go`).
- Changing or removing that code changes what the software does. It does not
  change what the license allows: a server that works for other companies
  without a license is unlicensed, with or without the check.

A person who asks for the key check to be removed should know this first.

## Working on the code

[CONTRIBUTING.md](CONTRIBUTING.md) says how to contribute, and
[docs/development.md](docs/development.md) how to run OpenLoc from source.
