# Shared by the scripts that install and check integrations: the user cache
# folder, SHA-256, the integration lines of integrations.lock and the cached
# download of a Store-signed zip. Source it; bash 3.2 safe.

# The Store the lock's zips come from, as the Dockerfile's APP_STORE_URL
# argument. Not APP_STORE_URL itself: the Makefile points that at the E2E
# fake store.
INTEGRATIONS_STORE_URL="${INTEGRATIONS_STORE_URL:-https://store.openloc.com}"

# integrations_cache_dir prints the folder for the development Store key and
# downloaded zips, outside every checkout: Go's os.UserCacheDir plus
# openloc-integrations. INTEGRATIONS_CACHE_DIR replaces it (tests).
integrations_cache_dir() {
  if [ -n "${INTEGRATIONS_CACHE_DIR:-}" ]; then
    printf '%s\n' "$INTEGRATIONS_CACHE_DIR"
  elif [ "$(uname)" = Darwin ]; then
    printf '%s\n' "$HOME/Library/Caches/openloc-integrations"
  else
    printf '%s\n' "${XDG_CACHE_HOME:-$HOME/.cache}/openloc-integrations"
  fi
}

# The SHA-256 tool, "<hash>  <file>" per file named: word-split on purpose.
if command -v sha256sum > /dev/null 2>&1; then
  INTEGRATIONS_SHA256SUM="sha256sum"
else
  INTEGRATIONS_SHA256SUM="shasum -a 256"
fi

# integrations_sha256 <file>: the lowercase hex SHA-256 of one file.
integrations_sha256() {
  local out
  out=$($INTEGRATIONS_SHA256SUM "$1")
  printf '%s\n' "${out%% *}"
}

# integrations_lock_entries <lock>: prints "<id> <version> <sha256>" for each
# integration the lock pins. Comments, blank lines and the store-terms line
# are left out; a line with another shape fails.
integrations_lock_entries() {
  local id version sha rest
  [ -f "$1" ] || return 0
  while read -r id version sha rest || [ -n "$id" ]; do
    case "$id" in ''|'#'*|store-terms) continue ;; esac
    if [ -z "$sha" ] || [ -n "$rest" ]; then
      echo "$1: bad line for $id: want <id> <version> <sha256>" >&2
      return 1
    fi
    printf '%s %s %s\n' "$id" "$version" "$sha"
  done < "$1"
}

# integrations_fetch <id> <version> <sha256> <dest>: copies the Store-signed
# zip to dest, downloading it from INTEGRATIONS_STORE_URL's keyless path
# (storeapi.PreinstalledDownloadPath) when the cache does not hold it. A zip
# whose SHA-256 differs from the lock fails and is not cached.
integrations_fetch() {
  local id="$1" version="$2" sha="$3" dest="$4"
  local dir; dir="$(integrations_cache_dir)/zips"
  local cached="$dir/$sha.zip"
  if [ ! -f "$cached" ] || [ "$(integrations_sha256 "$cached")" != "$sha" ]; then
    mkdir -p "$dir"
    local part="$cached.$$.part"
    if ! curl -fsSL --retry 3 --max-time 120 -o "$part" \
        "$INTEGRATIONS_STORE_URL/v1/preinstalled/$id/versions/$version/download"; then
      rm -f "$part"
      echo "could not download $id $version from $INTEGRATIONS_STORE_URL" >&2
      return 1
    fi
    if [ "$(integrations_sha256 "$part")" != "$sha" ]; then
      rm -f "$part"
      echo "$id $version from $INTEGRATIONS_STORE_URL: the SHA-256 differs from integrations.lock" >&2
      return 1
    fi
    mv "$part" "$cached"
  fi
  cp "$cached" "$dest"
}

# integrations_src_lock <Store integrations folder>: wait until no other run
# builds there, then hold it until this shell exits (the caller's EXIT trap
# runs integrations_src_unlock). Every run builds into the checkout's own
# folders, so two at once would overwrite each other's zips. A lock whose
# holder is gone is taken over.
integrations_src_lock() {
  INTEGRATIONS_SRC_LOCK="$(integrations_cache_dir)/build-$(printf '%s' "$1" | cksum | cut -d' ' -f1).lock"
  mkdir -p "$(dirname "$INTEGRATIONS_SRC_LOCK")"
  local said="" pid
  until mkdir "$INTEGRATIONS_SRC_LOCK" 2>/dev/null; do
    pid="$(cat "$INTEGRATIONS_SRC_LOCK/pid" 2>/dev/null || true)"
    if [ -n "$pid" ] && ! kill -0 "$pid" 2>/dev/null; then
      rm -rf "$INTEGRATIONS_SRC_LOCK"
      continue
    fi
    [ -n "$said" ] || echo "integrations: another run builds in $1, waiting" >&2
    said=1
    sleep 2
  done
  echo "$$" > "$INTEGRATIONS_SRC_LOCK/pid"
}

integrations_src_unlock() {
  [ -z "${INTEGRATIONS_SRC_LOCK:-}" ] || rm -rf "$INTEGRATIONS_SRC_LOCK"
}
