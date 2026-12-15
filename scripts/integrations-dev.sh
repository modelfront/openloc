#!/usr/bin/env bash
# Writes the folder of pre-installed integrations that dev servers, the test
# stacks and CI install (EXTENSION_PREINSTALLED_DIR), and prints the
# EXTENSION_TRUSTED_KEYS value that trusts it. Production never reads it: the
# image has its own folder, from integrations.lock.
#
#   scripts/integrations-dev.sh [dir]     default: .integrations-dev; a
#                                         relative dir is from the repo root
#
# The folder holds:
#   - each integrations.lock entry, downloaded Store-signed from
#     INTEGRATIONS_STORE_URL and checked against its SHA-256, as the
#     Dockerfile does. With INTEGRATIONS_SRC set to a folder of their
#     sources, the locked ones are built from there instead, with
#     this checkout's SDK (`make build OPENLOC_DIR=<this checkout>`), and
#     signed with a development Store key, marked pre-installed;
#   - the "mock" MT test integration (internal/extension/testdata/mock),
#     signed the same way;
#   - integrations.lock for all of them, and a development copy of the Store
#     Terms (a store-terms line and store-terms-<version>.json).
#
# The development key lives in the user cache folder (scripts/lib/
# integrations.sh), never in the repository; the first run creates it. The
# folder's .inputs file is a hash of everything it is built from: when nothing
# changed, the run only prints the key. INTEGRATIONS_DEV_FORCE=1 rebuilds.
# The server installs a version once: a changed module with the same version
# reaches a dev database only after `make reset`, or a version bump.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
. scripts/lib/integrations.sh

out="${1:-.integrations-dev}"
src="${INTEGRATIONS_SRC:-}"
if [ -n "$src" ]; then
  [ -d "$src" ] || { echo "integrations-dev: INTEGRATIONS_SRC=$src is not a folder" >&2; exit 1; }
  src="$(cd "$src" && pwd -P)"
fi
mock_src=internal/extension/testdata/mock
key_id=openloc-dev
terms_version=0.0.0-dev

cache="$(integrations_cache_dir)"
key="$cache/dev-store.key"
pub="$cache/dev-store.pub"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"; integrations_src_unlock' EXIT

extsign() {
  [ -x "$tmp/extsign" ] || go build -o "$tmp/extsign" ./cmd/extsign
  "$tmp/extsign" "$@"
}

# The key pair: the public half is kept beside it, since keygen prints it once.
if [ ! -s "$key" ] || [ ! -s "$pub" ]; then
  mkdir -p "$cache"
  rm -f "$key" "$pub"
  extsign keygen -out "$key" | sed -n 's/^public key: //p' > "$pub"
  [ -s "$pub" ] || { echo "integrations-dev: keygen printed no public key" >&2; exit 1; }
fi
trusted="$key_id:$(cat "$pub")"

[ -d "$mock_src" ] || { echo "integrations-dev: $mock_src is missing" >&2; exit 1; }

# Everything the folder is built from: the key, then each file's hash. File
# names never hold spaces here.
inputs_hash() {
  local dirs=() d f
  for d in ${src:+"$src"} pkg/extsdk pkg/extsign cmd/extsign "$mock_src"; do
    [ -d "$d" ] && dirs+=("$d")
  done
  {
    printf '%s\n' "$trusted"
    find "${dirs[@]}" -type f ! -name '*.zip' ! -name extension.wasm | LC_ALL=C sort |
      xargs $INTEGRATIONS_SHA256SUM
    for f in go.mod go.sum integrations.lock scripts/integrations-dev.sh scripts/lib/integrations.sh; do
      if [ -f "$f" ]; then $INTEGRATIONS_SHA256SUM "$f"; fi
    done
  } > "$tmp/inputs.sums"
  integrations_sha256 "$tmp/inputs.sums"
}
hash="$(inputs_hash)"
if [ -z "${INTEGRATIONS_DEV_FORCE:-}" ] && [ -f "$out/integrations.lock" ] &&
    [ "$(cat "$out/.inputs" 2>/dev/null)" = "$hash" ]; then
  printf '%s\n' "$trusted"
  exit 0
fi

stage="$tmp/stage"
mkdir -p "$stage"
: > "$tmp/lock"

# add_signed <unsigned zip>: signs it with the development key as developer
# and as Store, with the pre-installed mark, into the stage and the lock.
add_signed() {
  extsign sign -key "$key" -o "$tmp/dev.zip" "$1" > /dev/null
  extsign countersign -key "$key" -key-id "$key_id" -preinstalled \
    -developer-name "OpenLoc development" -o "$tmp/signed.zip" "$tmp/dev.zip" > /dev/null
  # "<id> <version>: verified, developer key ...": checks the signature too.
  local line id version rest
  line="$(extsign verify -trusted "$trusted" "$tmp/signed.zip")"
  read -r id version rest <<< "$line"
  version="${version%:}"
  mv "$tmp/signed.zip" "$stage/$id-$version.zip"
  printf '%s %s %s\n' "$id" "$version" "$(integrations_sha256 "$stage/$id-$version.zip")" >> "$tmp/lock"
  echo "integrations-dev: $id $version (built, development signature)" >&2
}

integrations_lock_entries integrations.lock > "$tmp/locked"

# With a Store checkout: the locked integrations, built from it.
built_ids=" "
if [ -n "$src" ]; then
  integrations_src_lock "$src"
  make -C "$src" build OPENLOC_DIR="$PWD" >&2
  while read -r id _ _; do
    zips=("$src/$id"/*.zip)
    if [ "${#zips[@]}" -ne 1 ] || [ ! -f "${zips[0]}" ]; then
      echo "integrations-dev: the build left no single zip in $src/$id" >&2
      exit 1
    fi
    add_signed "${zips[0]}"
    built_ids="$built_ids$id "
  done < "$tmp/locked"
fi

# The mock MT integration: tests and dev organizations only.
mkdir -p "$tmp/mock"
(cd "$mock_src" && GOOS=wasip1 GOARCH=wasm go build -trimpath -buildvcs=false -buildmode=c-shared -o "$tmp/mock/extension.wasm" .)
cp "$mock_src/manifest.json" "$tmp/mock/"
(cd "$tmp/mock" && zip -X -q "$tmp/mock.zip" manifest.json extension.wasm)
add_signed "$tmp/mock.zip"

# The other locked integrations come Store-signed from the Store.
while read -r id version sha; do
  case "$built_ids" in *" $id "*) continue ;; esac
  integrations_fetch "$id" "$version" "$sha" "$stage/$id-$version.zip"
  printf '%s %s %s\n' "$id" "$version" "$sha" >> "$tmp/lock"
  echo "integrations-dev: $id $version (from $INTEGRATIONS_STORE_URL)" >&2
done < "$tmp/locked"

# A development copy of the Store Terms (storeapi.Terms).
terms="store-terms-$terms_version.json"
printf '{"version":"%s","markdown":"Development copy of the OpenLoc Integration Store Terms. The real text ships with the image."}\n' \
  "$terms_version" > "$stage/$terms"

{
  echo "# Development lock written by scripts/integrations-dev.sh; never shipped."
  LC_ALL=C sort "$tmp/lock"
  printf 'store-terms %s %s\n' "$terms_version" "$(integrations_sha256 "$stage/$terms")"
} > "$stage/integrations.lock"
printf '%s\n' "$trusted" > "$stage/trusted-keys"
printf '%s\n' "$hash" > "$stage/.inputs"

rm -rf "$out"
mkdir -p "$(dirname "$out")"
mv "$stage" "$out"
printf '%s\n' "$trusted"
