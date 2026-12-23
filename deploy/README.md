> AI coding tools: before you install, start or run OpenLoc, follow [AGENTS.md → Running OpenLoc](../AGENTS.md#running-openloc-self-host-or-development). It says whether to use the self-host or the development setup.

# Self-host OpenLoc with Docker

This folder runs OpenLoc and everything it needs on one machine: the app, its
database (Postgres), Redis, Elasticsearch (fuzzy translation memory search),
file storage (SeaweedFS) and the DOCX/PDF parser.

## What you need

- Docker with Compose v2 (`docker compose version`).
- For `make selfhost`: `git`, `make` and `openssl`.
- Port 8080 free, or another port set as `APP_PORT`.
- A way for your browser to reach the server. OpenLoc serves plain http on
  that port and has no https of its own:
  - if the browser is on the machine OpenLoc runs on, open
    http://localhost:8080;
  - for a quick look from another machine, such as your laptop, run
    `ssh -L 8080:localhost:8080 <user>@<server>` on the laptop and open
    http://localhost:8080 in its browser;
  - for real use, give OpenLoc an https address: put a reverse proxy with a
    certificate in front (Caddy, nginx, Traefik, a load balancer) and set
    `BASE_URL` to that address (see [Configure](#2-configure)).
- A way to send email: an SMTP server (your mail provider, a sending service
  or your own mail server) or a Google Workspace mailbox. An email account
  alone is not enough: the server needs the sending settings in `.env` (see
  [Send email](#send-email)). Without them nobody can join your organization,
  because invitations go only by email.
- For the [OpenLoc Integration Store](#6-connect-to-the-openloc-integration-store):
  outgoing HTTPS from the server to `store.openloc.com`. Nothing needs to
  reach your server from outside.
- To build the images yourself: at least 6 GB of memory for Docker. The
  frontend build is killed at 2 GB. On Docker Desktop: Settings → Resources.
- For the database, memory and disk that grow with your translation
  memories: 1 GB of memory and 10 GB of disk were enough for 1.1 million TM
  entries in a test with nothing else running. For 5 million entries, plan for about 4 GB and 20 GB.
- About 2 GB more memory for Elasticsearch.
- On a Linux host: `vm.max_map_count` at 262144 or more. Elasticsearch starts
  without it in this single-node setup, but recommends it. Set it now and at
  every boot:

  ```bash
  sudo sysctl -w vm.max_map_count=262144
  echo 'vm.max_map_count=262144' | sudo tee /etc/sysctl.d/99-elasticsearch.conf
  ```

## The short way: `make selfhost`

From the repo root, on the release you want:

```bash
git clone https://github.com/modelfront/openloc.git
cd openloc
git checkout vX.Y.Z
make selfhost
```

It does steps 1 to 3 below: when `.env` is missing, it creates it with a new
random value for every `CHANGE_ME` (an existing `.env` is never changed, and a
`CHANGE_ME` left in it stops the command). It starts the stack and waits until
it is healthy. On a release tag with no changed files it runs that release's
published images; on anything else (a branch such as `main`, changed files) it
builds the images from the checkout. Images set in
`.env` or in the environment (`OPENLOC_IMAGE` and `OPENLOC_PARSER_IMAGE`) win.
Settings come from `.env` only: variables of the same name in your shell are
ignored. Then go on with step 4. Run it again after you change `.env`.

## By hand

Every command below runs from this folder:

```bash
git clone https://github.com/modelfront/openloc.git
cd openloc/deploy
```

## 1. Choose where the images come from

**Use the published images** of a release. Each release publishes
`ghcr.io/modelfront/openloc` and `ghcr.io/modelfront/openloc-parser`, for
amd64 and arm64. The tags are the version (`0.1.0`), the minor version (`0.1`)
and `latest`; from 1.0 on, the major version too (`1`). Set both in `.env`
(step 2), with the version you want:

```bash
OPENLOC_IMAGE=ghcr.io/modelfront/openloc:0.1.0
OPENLOC_PARSER_IMAGE=ghcr.io/modelfront/openloc-parser:0.1.0
```

Then start with `docker compose up -d --no-build` in step 3. Without
`--no-build`, a failed pull falls back to building the images from this
repository.

**Or build them from this repository**, to run code that is not a release.
Add `--build` to the `up` command in step 3, and leave the two image lines in
`.env` commented.

## 2. Configure

```bash
cp env.example .env
```

Open `.env` and replace every `CHANGE_ME`. Use a new random value for each
secret:

```bash
openssl rand -hex 32
```

`JWT_SECRET` is required: while it is `CHANGE_ME` or shorter than 32
characters, the app refuses to start, and `docker compose ps` shows it as
`restarting`.

Set `BASE_URL` to the exact address your users open in the browser, for
example `https://tms.example.com`. The default, `http://localhost:8080`, works
only when the browser is on the machine OpenLoc runs on. Keep `AI_SECRETS_KEY`
safe: if it changes, the provider keys stored in the app can no longer be
read.

The links in emails (invitations, password resets) start with `BASE_URL`, and
so does the redirect address of Google and Microsoft sign-in. With
[a separate address for the Portal](#a-separate-address-for-the-portal),
customers' links and the Portal's own sign-in use that address instead. To
change `BASE_URL` later, edit `.env` and run `docker compose up -d` (a
`docker compose restart` does not read `.env` again). If you use Google or
Microsoft sign-in, register the new redirect address with them too.

If a reverse proxy (Caddy, nginx, Traefik, a load balancer) sits in front of
the app, set `TRUSTED_PROXY_HOPS` to the number of proxies, usually `1`, and
make sure the proxy sends `X-Forwarded-For`. Caddy and Traefik do by default;
nginx needs `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`.
The sign-in rate limits then see each user's own address. The app never trusts
`X-Real-IP` or `True-Client-IP`. Leave the setting at `0` when users reach the
app port directly: the app then ignores every forwarding header, which a user
could otherwise fake. When the setting doesn't match the proxy, every user
shares one limit, and the app logs a warning the first time it sees the
mismatch.

## 3. Start

```bash
docker compose up -d --build     # build from this repository
docker compose up -d --no-build  # or: use the images set in .env
```

First, the `migrate` service sets up the database and exits. Then the app
starts. Check that it is up:

```bash
docker compose ps                # app shows "healthy" (after an upgrade with large TMs, once the search index is filled)
docker compose logs migrate      # says "schema is up to date"
```

## 4. Create your organization and its owner

Open `BASE_URL` (by default http://localhost:8080). A server with no
organization shows **Set up OpenLoc**, in three steps:

1. The organization name, and a tick to accept the OpenLoc Integration Store
   Terms for it (the name links to them on the Store).
2. How you sign in: **Password**, **Google** or **Microsoft**.
3. With Password: your name, your email and a password (8 to 72 characters).
   With Google or Microsoft: the page shows the redirect address to register
   in the provider's console, then asks for the client ID and secret. It saves
   them in `deploy/.env` and sends you to the provider's sign-in. You sign in
   with the provider only, with no password.

You are the owner, and you are signed in. After that the page is gone, and
everyone sees the sign-in page.

The first visitor becomes the owner, and so the admin of the whole server. Do
this right after the first start, before anyone else can reach the address.

The app writes `deploy/.env` through a mount. On Docker Desktop (Mac,
Windows) it can do that as is. On Linux the file belongs to you with mode 600,
so the setup page turns Google and Microsoft off and says why; to use them,
let the app's user write the file:

```bash
sudo setfacl -m u:$(docker compose run --rm --no-deps --entrypoint id app -u):rw .env
```

Keys already set in `.env` are used as they are and never overwritten. To
change them later, edit `.env` and run `docker compose up -d`: a
`docker compose restart` does not read `.env` again. If the keys stop working,
nobody can sign in with that provider until you fix them there.

If you edit `.env` by hand after the first start and before the setup, run
`docker compose up -d --force-recreate app` before you open the setup page.
Many editors save a new file in place of the old one, and the running app
keeps writing to the old one: the keys it saves would then be lost at the
next restart.

Or create the organization from the command line. The password is read from
`OWNER_PASSWORD`, so it never shows up in your shell history:

```bash
read -rs OWNER_PASSWORD && export OWNER_PASSWORD
docker compose run --rm -e OWNER_PASSWORD app \
  ./server create-org --name "Acme" --owner-email you@example.com
```

It prints `created organization "Acme" (id …) with owner you@example.com`. Run
it again with another name and email for each further organization. At the
first sign-in, the owner accepts the OpenLoc Integration Store Terms for the
organization before anyone can use it.

## 5. Sign in

Open `BASE_URL` and sign in with that email and password, or with Google or
Microsoft. Before you invite anyone, set up [email](#send-email): an
invitation is only sent by email.

## 6. Connect to the OpenLoc Integration Store

The Store lists integrations made for OpenLoc, such as content connectors
and quality estimation providers. The engines that come with OpenLoc (DeepL,
Google, OpenAI, Claude and others) and integrations you upload as a zip work
without it. To add integrations from the Store, connect this server once:

1. Sign in as the owner from step 4 (or, with `PLATFORM_ADMIN_EMAILS` set, as
   one of those platform admins). The **Start** page has a step
   for it, or open the account menu → **Store settings** and click
   **Connect**.
2. The Store opens. Sign in with your work email (the Store sends a code)
   or with the Google account of your work.
3. Type your company name, accept the Store Terms and say how you use
   OpenLoc:
   - **Our own business**: you translate only what your own company or
     group owns or publishes. Free, with no end date.
   - **Education or research**: free, with no end date.
   - **Localization vendor**: you translate for other companies, or offer
     them translation software or hosting. It needs a license, and starts
     with a 14-day trial; each company gets one trial. For a license, write
     to licensing@modelfront.com.
4. You come back to OpenLoc, connected. Add integrations on
   **Integrations**.

After step 3, the Store sends your browser back to the address in
`BASE_URL`, so open OpenLoc at that address before you click **Connect**.
Only your browser must reach that address: the Store never calls your server,
so no port needs to be open to the internet. `BASE_URL` must start with
`https://`; the Store accepts plain `http://` only for `localhost`. To connect
a server on another machine that has no https yet, use the SSH tunnel from
[What you need](#what-you-need).

A vendor's trial stays with the address the server first connects from, so
connect from the address you will keep. A trial started through the tunnel
stays with `localhost`.

Once a day the server sends the Store a report: the company and admin
email, the name and usage numbers of each organization on the server, the
OpenLoc version and the added integrations. By default it also carries,
per organization, how often each feature was used, the number of active
people, how many projects, files, confirmed segments, AI keys and invites
it has, and the date of each first one. An owner or admin turns this off
for their own organization with **Send feature use** on the **OpenLoc
Integration Store** page, which also deletes its feature use counts. Until
the server connects, these counts stay on the server. It
never includes users' email addresses, file names or translation content.
The **OpenLoc Integration Store** page lists what it sends. The report renews the server's key. A change we make on our side,
such as a license after your trial, reaches the server with its next daily
report; click **Sync now** on that page to get it at once.

While the server's Store access has stopped (an ended trial or license),
integrations added from the Store do not run, and **Integrations** marks them
**Stopped**. Everything else keeps working.

**Disconnect** on the same page tells the Store, so you can connect the
server again right away. Connect again with the same Store account, at the
same server address, to keep your plan.

## Optional services

- **Spell check:** add `--profile spellcheck` to `up`.

Use the same profile on every later `up`.

## A separate address for the Portal

Your customers (members with the Customer role) can sign in at an address of
their own, for example `portal.example.com`, where they see only the
translation Portal. Without it they use the same address as your team.

1. Point the name at the same server, next to the name in `BASE_URL`: a DNS
   record, and the same reverse proxy target and TLS certificate setup. The
   proxy must pass the `Host` header on. Caddy and Traefik do by default; nginx
   needs `proxy_set_header Host $host;`.
2. In `.env`, set the host name alone, without `https://` or a port. The
   address uses the scheme and port of `BASE_URL`:

   ```bash
   PORTAL_HOST=portal.example.com
   ```

3. For Google or Microsoft sign-in, register the Portal's redirect address with
   the provider too: `https://portal.example.com/api/auth/google/callback` (or
   `/microsoft/callback`).
4. Run `docker compose up -d`.

Then tell your customers the new address:

- A customer who signs in at `BASE_URL` no longer sees your organization there.
  Invitations and notifications for customers link to the Portal's address.
- An invitation sent to a customer before the change links to `BASE_URL` and
  does not let them in. Resend the pending ones in **Organization** → **People**,
  in the Customers list: the new email links to the Portal's address.
- Each address has its own sign-in. Someone who uses both signs in twice.
- `/api/v1` and the MCP server stay on `BASE_URL`, for customers' access keys too.

To go back to one address, set `PORTAL_HOST=` and run `docker compose up -d`.
Customers sign in again, at `BASE_URL`.

## Send email

You need this before you invite anyone. Invitations, password resets and
notifications are sent by email, and OpenLoc has no other way to deliver an
invitation. Without an email setup no email is sent, so only the owner from the
setup page or `create-org` can sign in: nobody can accept an invitation or
reset a password. There is no screen for this in the app: the settings below go
in `.env`.

The app sends through one of two senders: **any SMTP server** (your mail
provider, a sending service, or your own mail server) or **a Google Workspace
mailbox**. Set up one, not both: with both, the app sends no email and says so
in the log.

### Any SMTP server

Your provider's help names the SMTP host, port and login. In `.env`:

```bash
NOTIFICATION_EMAIL=tms@example.com
SMTP_HOST=smtp.example.com
SMTP_PORT=587
SMTP_USERNAME=tms@example.com
SMTP_PASSWORD='your-smtp-password'
```

- `NOTIFICATION_EMAIL` is the address the emails come from. Your provider must
  allow sending from it.
- Keep the password in single quotes. Docker Compose reads a `$` in `.env` as
  the start of a variable, also inside double quotes, so a password with `$`
  would arrive changed and the login would fail.
- `SMTP_PORT` is 587 by default. The app then upgrades the connection with
  STARTTLS and stops if the server doesn't offer it. On port 465 the
  connection is encrypted from the start.
- `SMTP_TLS` overrides that choice: `starttls`, `tls` (encrypted from the
  start), or `none`. Use `none` only for a mail relay that needs no login; the
  app refuses to send a password unencrypted, except to `localhost`.
- Leave `SMTP_USERNAME` and `SMTP_PASSWORD` empty for a relay that accepts mail
  without a login: a mail server in your own network, or a provider's relay
  that trusts your server's IP address instead of a password.

The app logs in with a username and password (PLAIN or LOGIN). A mailbox that
allows only OAuth2 for SMTP, as Microsoft 365 is moving to, doesn't work here;
a Microsoft 365 relay connector that allows your server's IP address does.

### Google Workspace

Email goes through a Google Workspace mailbox, sent by a Google Cloud service
account allowed to act as it. This needs Google Workspace, not a personal Gmail
account.

1. In a Google Cloud project, create a service account and add a **JSON key**.
   Note its **client ID** (a number).
2. In the Google Workspace Admin console, open **Security → Access and data
   control → API controls → Manage domain-wide delegation**, and add that
   client ID with the scope `https://mail.google.com/`.
3. Pick the mailbox the emails come from, for example `tms@example.com`.
4. In `.env`, set all three:

   ```bash
   NOTIFICATION_EMAIL=tms@example.com
   NOTIFICATION_SERVICE_CLIENT_ID=123456789012345678901
   NOTIFICATION_SERVICE_PRIVATE_KEY="-----BEGIN PRIVATE KEY-----\nMIIE…\n-----END PRIVATE KEY-----\n"
   ```

   Copy `private_key` from the JSON key file as it is: one line, with `\n`,
   in double quotes.

### Check that email works

1. Run `docker compose up -d`. The log shows which sender the app uses:

   ```bash
   docker compose logs app | grep 📧
   ```

   `SMTP email sender configured (smtp.example.com:587, starttls, from:
   tms@example.com)` or `Gmail API email sender configured (from:
   tms@example.com)` means the settings were read. `No email sender configured`
   or `Email sender init failed` means no email is sent; the second one gives
   the reason.
2. Send a test email: on the sign-in page, click **Forgot password?** and enter
   the owner's email. The server checks the login only now. If the email
   doesn't arrive, the log has the server's answer:

   ```bash
   docker compose logs app | grep 'email to'
   ```

   For example `password-reset email to you@example.com failed: smtp: login:
   535 …` means the server refused the username or password. With Google,
   `gmail: obtain OAuth2 token: …` means: check the client ID, the scope from
   the Google Workspace steps, and that the mailbox exists.

## Upgrade

Every version's [release notes](https://github.com/modelfront/openloc/releases)
end with **Upgrade notes**. Read those of each version between yours and the
new one, not only the newest.

**From v0.2.0 or older, upgrade to v0.3.0 first**, then to a later version.
v0.3.0 is the last version with the migrations that bring an older database
up to date; your data stays. Follow
[its own upgrade guide](https://github.com/modelfront/openloc/blob/v0.3.0/deploy/README.md#upgrade),
check that the app works, then upgrade again. From v0.3.0 on you can skip
versions: the migrations of every version in between run in order.

If you skip v0.3.0, `migrate` stops with "this database is from an older
version" and changes nothing, and `app` does not start. Upgrade to v0.3.0
with its own guide, then to the later version with the steps below.

For each upgrade:

1. **Read the Upgrade notes** and do what they ask before the upgrade: a new
   setting in `.env`, a new service's password, data to back up first.
2. **Back up** the database and the files (`pgdata` and `seaweedfsdata`):

   ```bash
   docker compose exec -T postgres pg_dump -U openloc openloc > backup.sql
   ```

   and copy the `seaweedfsdata` volume the way you back up Docker volumes.
3. **Get the new version.**
   Below, `X.Y.Z` stands for the version you upgrade to. Image tags use it
   as is (`0.3.0`); the git tag and `RELEASE_VERSION` start with `v`
   (`v0.3.0`).
   - Published images: get the new version's `docker-compose.yml` too, as a
     version can add or remove services. In a checkout of this repository:

     ```bash
     git fetch --tags
     git checkout vX.Y.Z
     ```

     Without a checkout, replace your `docker-compose.yml` with the one from
     the version's `deploy/` folder. Your `.env` stays as it is. Set the new
     version in it, then pull:

     ```bash
     OPENLOC_IMAGE=ghcr.io/modelfront/openloc:X.Y.Z
     OPENLOC_PARSER_IMAGE=ghcr.io/modelfront/openloc-parser:X.Y.Z
     ```

     ```bash
     docker compose pull
     docker compose up -d --no-build
     ```

   - Built from this repository: check out the version's tag, set
     `RELEASE_VERSION` in `.env` to it, then build:

     ```bash
     git fetch --tags
     git checkout vX.Y.Z
     docker compose up -d --build
     ```

4. **Check it.** The `migrate` service runs the migrations, installs the
   integrations the version comes with, and exits; `app` starts only when it
   succeeds. `docker compose logs migrate` shows both, and names a migration
   or integration that failed. **About** (account menu) shows the version
   you run.

To go back, restore both backups and start the older version. Starting an
older image does not undo migrations.

## Everyday tasks

| Task | Command |
|---|---|
| Upgrade | see [Upgrade](#upgrade) |
| App log | `docker compose logs -f app` |
| Stop (data is kept) | `docker compose down` |
| Back up the database | `docker compose exec -T postgres pg_dump -U openloc openloc > backup.sql` |
| Check the search index against the database | `docker compose exec app ./server tm-index-check`; add `--repair` to queue the differences for indexing |
| Rebuild the search index | `docker compose exec app ./server tm-reindex`: builds a new index beside the live one, then swaps it in |

An upgrade runs `migrate` again before the app starts. **`docker compose down -v`
deletes all data**: the database, the files and Redis.

Going back to an older version can leave long background tasks
(pre-translation, quality estimation, organization deletes) waiting in Redis,
because some older versions do not run that queue. They start again once you
upgrade.

Back up two volumes: `pgdata` (the database) and `seaweedfsdata` (the
uploaded and translated files).

## Good to know

- **Invitation and password-reset links go only by email.** They never appear
  in the app or its log. Without [email](#send-email), keep the owner's
  password safe: it can't be reset.
- **Managing several organizations:** list your email in
  `PLATFORM_ADMIN_EMAILS` and run `up -d` again. The operator console is then
  available to you.
- **Issue reports:** users report bugs, enhancements and feature requests,
  ask questions and give feedback from the app, and follow them under
  **Reported issues**. The reports go to the
  OpenLoc support team's issue tracker (`TRACKER_URL`), reached with the
  Store connection: a server without it offers no issue reporting. The
  tracker receives each report (its text, files, screenshots and recorded
  steps) and, on every report and every visit to **Reported issues**, the
  member's name, email and role and the organization's name; membership
  changes and organization deletes are sent to it too. Set `TRACKER_URL=`
  (empty) to turn reporting off.
- **The About page** (account menu → **About**) shows the release and commit
  of the image you run, and who runs the server: set `HOST_NAME` and, for a
  link, `HOST_URL` in `.env`. Unset, it says "Self-hosted". An image you
  build yourself (`up -d --build`) takes its release from `RELEASE_VERSION`
  in `.env`.
- **The Playground and guided tours** are on: `DEMO_ORG=true` in `.env`. The
  app builds the Playground, a shared read-only organization with sample
  data, at start and refreshes it daily. To turn it off, set `DEMO_ORG=` and
  run `up -d` again; the app then offers no tours.
- **AI and machine translation providers must be public.** The app refuses to
  call a provider address on a private network (10.x, 172.16–31.x,
  192.168.x, localhost) and does not use `HTTPS_PROXY`.
- **Google and Microsoft sign-in** (`GOOGLE_CLIENT_ID` and
  `GOOGLE_CLIENT_SECRET`, `MICROSOFT_CLIENT_ID` and `MICROSOFT_CLIENT_SECRET`
  in `.env`; the setup page can write them). Register the redirect address
  `BASE_URL/api/auth/google/callback` (or `/microsoft/callback`). For
  Microsoft, in the Entra app registration, open Token configuration and add the
  optional ID-token claims `email` and `xms_edov`. Without them every
  Microsoft sign-in is refused.
- **Elasticsearch** runs unmodified from Elastic's official image, under the
  Elastic License 2.0. For a self-hoster, the only limit that matters: don't
  offer Elasticsearch itself as a service to others.
- **Elasticsearch fills itself.** On the first start (and after an upgrade
  that brings it) the app copies every TM entry into the index; until that is
  done, fuzzy TM matches answer "Translation memory search is unavailable"
  (minutes for a million entries). Exact matches work throughout.
- **Elasticsearch needs no backup.** Its index is a copy of the translation
  memories in Postgres. After you restore Postgres from a backup, rebuild it:

  ```bash
  docker compose exec app ./server tm-reindex
  ```

- **Monitoring:** the app serves Prometheus metrics at
  `http://app:9091/metrics` inside the stack (`METRICS_ADDR` moves it): stuck
  jobs, background queues, failed tasks, server errors, and whether the
  database, Redis and file storage answer. The port is not published, so the
  internet never reaches it. Scrape it from a Prometheus in the same Docker
  network, or publish it to this machine only by adding
  `"127.0.0.1:9091:9091"` under the app's `ports`. The numbers hold no
  customer data. The list is in
  [the architecture guide](../docs/architecture.md#monitoring).
- **One copy of each service.** There is no failover.

## Troubleshooting

| You see | Do this |
|---|---|
| The app shows `restarting` in `docker compose ps` | Run `docker compose logs app` and find the error below. |
| `set JWT_SECRET in deploy/.env` (or another name) | That setting is empty in `.env`. |
| `JWT_SECRET must be at least 32 characters` or `still the CHANGE_ME placeholder` | Set `JWT_SECRET` in `.env` to the output of `openssl rand -hex 32`. Everyone signs in again. |
| Microsoft sign-in fails and returns to the login page | Add the `email` and `xms_edov` ID-token claims in the Entra app registration (see "Good to know"). |
| The build stops with `killed` or exit code 137 | Give Docker more memory (see "What you need"). |
| The build stops with `JavaScript heap out of memory` (exit code 134) | The frontend build has a fixed Node heap. Raise it, with that much memory free for Docker: `docker compose build --build-arg WEB_BUILD_HEAP_MB=2500 app`, then start with `docker compose up -d` (without `--build`, which builds again with the default). |
| `denied` or `not found` when pulling `ghcr.io/…` | Check that the tag in `.env` exists on `ghcr.io/modelfront/openloc`, or build with `--build`. |
| The app doesn't start | `docker compose logs migrate` and `docker compose logs app`. |
| `elasticsearch` keeps restarting, or `make selfhost` says `dependency elasticsearch failed to start` | Docker is short of memory: Elasticsearch needs about 2 GB free at start. `docker stats` shows what uses it; stop other stacks or give Docker more memory, then start again. |
| `port is already allocated` | Another program or stack uses `APP_PORT`. Set another `APP_PORT` in `.env`; for a second stack on the same machine, also give it its own name: `docker compose -p <name> …` on every command. |
| `create-org` prints nothing | Older Compose versions need `run -T` when the output isn't a terminal. |
| `an account for this email already exists` | Sign in with that account, or pick another owner email. |
| Invitations arrive nowhere | See [Send email](#send-email): the log says whether email is set up. |
