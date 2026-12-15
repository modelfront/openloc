#!/usr/bin/env bash
# Starts the self-host stack in this folder (`make selfhost` from the repo root).
#
# - Creates .env from env.example when it is missing, with a new random secret
#   for every CHANGE_ME. It never changes an existing .env: a running stack keeps
#   its database password and AI_SECRETS_KEY, so a CHANGE_ME left there stops it.
# - On a release tag (vX.Y.Z) with no changed tracked files it runs that
#   release's published images; on anything else (a branch, changed files, no
#   git) it builds the images from this checkout. OPENLOC_IMAGE and
#   OPENLOC_PARSER_IMAGE, in the environment or in .env (both or neither, in
#   each), choose the published images instead.
# - Settings come from .env only: the script clears every variable of the same
#   name from the environment first, because Compose prefers the shell's value
#   and the development Makefile exports several (BASE_URL, ELASTICSEARCH_PASSWORD,
#   COMPOSE_PROJECT_NAME…).
set -euo pipefail
cd "$(dirname "$0")"

for v in $(grep -o '\${[A-Z_][A-Z0-9_]*' docker-compose.yml | cut -c3- | sort -u); do
  case $v in OPENLOC_IMAGE | OPENLOC_PARSER_IMAGE) ;; *) unset "$v" ;; esac
done
unset COMPOSE_PROJECT_NAME COMPOSE_FILE

# Compose names the stack after this folder, so a stack started from another
# checkout's deploy/ has the same name: starting here would take over its
# containers and its data.
here="$(pwd)" real="$(pwd -P)"
other="$(docker ps -a --filter label=com.docker.compose.project=deploy --format '{{.Label "com.docker.compose.project.working_dir"}}' |
  sort -u | grep -vxF -e "$here" -e "$real" | head -1 || true)"
if [ -n "$other" ]; then
  echo "The stack from $other has the same name (deploy). Stop it first (cd \"$other\" && docker compose down)," >&2
  echo "or start this one by hand under another name (docker compose -p <name> …, see deploy/README.md)." >&2
  exit 1
fi

if [ ! -f .env ]; then
  tmp="$(mktemp .env.XXXXXX)"
  while IFS= read -r line || [ -n "$line" ]; do
    case $line in *=CHANGE_ME) line="${line%CHANGE_ME}$(openssl rand -hex 32)" ;; esac
    printf '%s\n' "$line"
  done < env.example > "$tmp"
  chmod 600 "$tmp" && mv "$tmp" .env
  echo "Created deploy/.env with a new secret for every CHANGE_ME. Keep the file safe:"
  echo "if AI_SECRETS_KEY changes, the provider keys stored in the app can no longer be read."
elif grep -q '=CHANGE_ME$' .env; then
  echo "deploy/.env still has CHANGE_ME in:" >&2
  grep '=CHANGE_ME$' .env | cut -d= -f1 | sed 's/^/  /' >&2
  echo "Set each one by hand (openssl rand -hex 32). If a stack already runs with it, keep its value" >&2
  echo "where the stack needs it: the database and Elasticsearch keep the password they started with." >&2
  exit 1
fi

tag="$(git describe --tags --exact-match --match 'v[0-9]*' HEAD 2> /dev/null || true)"
[[ $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || tag=""
if [ -n "$tag" ] && [ -n "$(git status --porcelain --untracked-files=no 2> /dev/null)" ]; then
  echo "This checkout is release $tag with changed files: building from it, not using the published images."
  tag=""
fi

in_env_file=0
for name in OPENLOC_IMAGE OPENLOC_PARSER_IMAGE; do
  ! grep -q "^$name=." .env || in_env_file=$((in_env_file + 1))
done
if { [ -n "${OPENLOC_IMAGE:-}${OPENLOC_PARSER_IMAGE:-}" ] && { [ -z "${OPENLOC_IMAGE:-}" ] || [ -z "${OPENLOC_PARSER_IMAGE:-}" ]; }; } ||
  [ "$in_env_file" = 1 ]; then
  echo "Set both OPENLOC_IMAGE and OPENLOC_PARSER_IMAGE, or neither (in the environment and in deploy/.env)." >&2
  exit 1
fi
if [ -n "${OPENLOC_IMAGE:-}" ]; then
  echo "Starting the published images $OPENLOC_IMAGE and $OPENLOC_PARSER_IMAGE."
  docker compose up -d --no-build --wait
elif [ "$in_env_file" = 2 ]; then
  echo "Starting the published images set in deploy/.env."
  docker compose up -d --no-build --wait
elif [ -n "$tag" ]; then
  export OPENLOC_IMAGE="ghcr.io/modelfront/openloc:${tag#v}"
  export OPENLOC_PARSER_IMAGE="ghcr.io/modelfront/openloc-parser:${tag#v}"
  echo "This checkout is release $tag: starting its published images $OPENLOC_IMAGE and $OPENLOC_PARSER_IMAGE."
  docker compose up -d --no-build --wait
else
  echo "This checkout is not a release tag: building the images from it (needs about 6 GB of memory for Docker)."
  echo "To run a published release instead: git checkout vX.Y.Z, then make selfhost again."
  docker compose up -d --build --wait
fi

port="$(sed -n 's/^APP_PORT=//p' .env)"
cat << EOF

OpenLoc is up on http://localhost:${port:-8080} (BASE_URL in deploy/.env is the address your users open).
Open it now: the first visitor creates the organization and its owner account,
and is signed in. Do this before anyone else can reach the address.

Or create them from the command line (the password is read without showing it):

  cd deploy
  read -rs OWNER_PASSWORD && export OWNER_PASSWORD
  docker compose run --rm -e OWNER_PASSWORD app ./server create-org --name "Acme" --owner-email you@example.com

Email, upgrades and backups: deploy/README.md.
EOF
