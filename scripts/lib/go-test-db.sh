# One Postgres for a whole `go test` run of the local gate, as the CI go-test
# job has. internal/testutil reads TEST_DATABASE_URL: the first package
# migrates a template there and every package clones a database from it,
# instead of each package starting a container and running every migration.
#
# The image is internal/testutil's PostgresImage (the container fallback's);
# the server flags are the CI job's. The data stays on the container's disk,
# not in memory: Docker's memory on a laptop is shared with the dev stacks.
# No fixed name or host port, so gates in several checkouts run side by side.
#
#   go_test_db_up <repo root>   start it and export TEST_DATABASE_URL; on any
#                               failure warn, remove what started, return 1
#                               (go test then falls back to a container per
#                               package)
#   go_test_db_down             remove it, its data included; safe to repeat

GO_TEST_DB_CONTAINER=""

go_test_db_up() {
  local root="$1" image name port i
  image="$(sed -n 's/^const PostgresImage = "\(.*\)"$/\1/p' "$root/internal/testutil/testutil.go" 2>/dev/null)"
  if [ -z "$image" ]; then
    echo "  ⚠ go-test: no PostgresImage in internal/testutil/testutil.go; each package starts its own Postgres" >&2
    return 1
  fi
  name="openloc-go-test-db-$$-$RANDOM"
  if ! docker run -d --name "$name" -p 127.0.0.1::5432 \
      -e POSTGRES_USER=test -e POSTGRES_PASSWORD=test \
      "$image" postgres -c fsync=off -c max_connections=500 -c max_wal_size=256MB > /dev/null; then
    echo "  ⚠ go-test: could not start a shared Postgres; each package starts its own" >&2
    docker rm -f -v "$name" > /dev/null 2>&1
    return 1
  fi
  GO_TEST_DB_CONTAINER="$name"
  port="$(docker port "$name" 5432/tcp 2>/dev/null | sed -n '1s/.*://p')"
  i=0
  until [ -n "$port" ] && docker exec "$name" pg_isready -U test -h 127.0.0.1 -q > /dev/null 2>&1; do
    i=$((i + 1))
    if [ "$i" -gt 120 ]; then
      echo "  ⚠ go-test: the shared Postgres did not get ready within 60s; each package starts its own" >&2
      go_test_db_down
      return 1
    fi
    sleep 0.5
    [ -n "$port" ] || port="$(docker port "$name" 5432/tcp 2>/dev/null | sed -n '1s/.*://p')"
  done
  export TEST_DATABASE_URL="postgres://test:test@127.0.0.1:$port/postgres?sslmode=disable"
  printf "  ✓ go-test: one Postgres for every package (%s, port %s)\n" "$name" "$port"
}

go_test_db_down() {
  [ -n "$GO_TEST_DB_CONTAINER" ] || return 0
  docker rm -f -v "$GO_TEST_DB_CONTAINER" > /dev/null 2>&1
  GO_TEST_DB_CONTAINER=""
  unset TEST_DATABASE_URL
}
