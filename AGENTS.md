# Notes for AI coding tools, and for the people who use them

OpenLoc is a translation management system. Its code is public, so you can
read it, run it and change it.

## Running OpenLoc: self-host or development

When someone asks you to get, start, install or run OpenLoc, pick the setup
from the checkout and their words. When they name a version or "the
release", check out its tag first (`git checkout vX.Y.Z`). Don't ask; say in
one line what you picked, for example: "This is release v0.5.0, so I'm using
the self-host setup. Say 'develop' for the development setup."

| Checkout | They say host, deploy, install, "for our team", production | Anything else ("start it", "run it") |
|---|---|---|
| HEAD is a release tag (`git describe --tags --exact-match` gives `vX.Y.Z`) | Self-host | Self-host |
| A branch such as `main`, changed files, or no `.git` | Self-host | Development |

- **Self-host:** `make selfhost`, as in [deploy/README.md](deploy/README.md).
  On a release tag it runs that release's published images; anywhere else it
  builds them from the checkout.
- **Development:** [docs/development.md](docs/development.md) (`make dev`).
- Words about the code (fix, debug, change, test, reproduce) mean
  development, also on a release tag.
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
