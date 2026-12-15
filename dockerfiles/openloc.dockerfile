# The two build stages run on the build machine's own platform: the frontend
# output is the same for every platform, and Go cross-compiles for the target.
# Only the runtime stage is built per target, so an arm64 image needs no
# emulated npm or go build.

# ---- Stage 1: Build React frontend ----
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/node:24.21.0-alpine@sha256:ebfe2f90462722a7a4de65e91990e97fe0d401c70e0e762c5b53302f905ec1c1 AS frontend

WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --ignore-scripts

# The license notices of the production packages npm ci installed, for the
# runtime stage. web/licenses holds the texts of packages that ship none.
COPY web/licenses ./licenses
RUN --mount=type=bind,source=scripts/third-party-notices.sh,target=/notices.sh \
    sh /notices.sh npm > /app/notices-npm.md

# Declared after npm ci so changing them never busts the dependency layer.
# GIT_HASH must equal the VERSION the server runs with: Honeybadger applies the
# uploaded sourcemaps only when the two revisions match. HONEYBADGER_API_KEY enables the upload; when either is missing
# (local builds) vite skips the upload entirely.
ARG GIT_HASH
ARG HONEYBADGER_API_KEY
# The build's Node heap in MB, the same on every build machine; above it the
# build fails with "JavaScript heap out of memory". `make ci-web-build` checks
# each pull request against it, less a margin (the Makefile).
ARG WEB_BUILD_HEAP_MB=1900

COPY web/ ./
# The word segmenter the editor runs: web/src imports it as
# ../internal/wordseg/wordseg.wasm?url, so it sits next to web/ as in the repo,
# and vite emits it as a content-hashed /assets/ file.
COPY internal/wordseg/wordseg.wasm /app/internal/wordseg/wordseg.wasm
# find -delete is load-bearing: sourcemap 'hidden' still writes .map files
# into dist/, and everything in dist/ is served publicly by the Go binary.
# Upload to Honeybadger, then strip the maps from the image.
RUN VERSION=$GIT_HASH HONEYBADGER_API_KEY=$HONEYBADGER_API_KEY \
    NODE_OPTIONS=--max-old-space-size=$WEB_BUILD_HEAP_MB npm run build \
    && find dist -name '*.map' -delete

# ---- Stage 2: Build Go backend ----
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/golang:1.26.9-alpine@sha256:cdfd4fe2da6b225d8b40c6b7a105736e548e83ff56d5d8f9394446eeb5eb84e0 AS backend

RUN apk add --no-cache git

WORKDIR /app
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

# Declared after the download so the steps above are shared by every target
# platform: a declared ARG is part of each later step's cache key.
ARG TARGETOS TARGETARCH

# Copy source (excluding web/ — already built above)
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY pkg/ ./pkg/

# The frontend bind mount is unused by go build; it makes this step wait for
# the frontend stage. The vite build and the Go compile together need more
# memory than the CI build machine has, and the kernel kills vite (exit 137)
# when BuildKit runs them side by side.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=bind,from=frontend,source=/app/web/dist,target=/tmp/frontend-dist \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /server ./cmd/server

# The license notices of the modules linked into that binary (same target, so
# the same module set), for the runtime stage.
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=bind,source=scripts/third-party-notices.sh,target=/notices.sh \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH sh /notices.sh go > /app/notices-go.md

# The notices of what is compiled into internal/wordseg/wordseg.wasm, which
# the binary embeds and the web app serves, from the records committed next
# to it (no Rust toolchain here).
RUN --mount=type=bind,source=scripts/third-party-notices.sh,target=/notices.sh \
    sh /notices.sh rust > /app/notices-rust.md

# ---- Stage 3: Pre-installed integrations ----
# Downloads each zip integrations.lock pins from the Store's
# keyless path (storeapi.PreinstalledDownloadPath) and fails the build when
# its SHA-256 differs from the lock. The server checks the store's signature
# again when `server migrate` installs it. The lock's store-terms line pins
# store-terms-<version>.json, which `server integrations lock` writes beside
# the lock: it is copied, never downloaded (the Store may change the text
# behind a version), and checked against the lock here and when the server
# starts. With an empty lock only the lock is copied.
FROM --platform=$BUILDPLATFORM public.ecr.aws/docker/library/alpine:3.21.8@sha256:ce64758a109eb420d874a118f87920e625e12d3634e03b4a5573fd9f6e5d3507 AS integrations

ARG APP_STORE_URL=https://store.openloc.com

WORKDIR /integrations
COPY integrations.lock store-terms-*.json ./
RUN set -eu; \
    grep -v '^[[:space:]]*#' integrations.lock | while read -r id version sha rest; do \
      [ -n "$id" ] || continue; \
      if [ -z "$sha" ] || [ -n "$rest" ]; then echo "integrations.lock: bad line for $id" >&2; exit 1; fi; \
      if [ "$id" = store-terms ]; then \
        echo "$sha  store-terms-$version.json" | sha256sum -c -; \
        continue; \
      fi; \
      wget -q -O "$id-$version.zip" "$APP_STORE_URL/v1/preinstalled/$id/versions/$version/download"; \
      echo "$sha  $id-$version.zip" | sha256sum -c -; \
    done

# ---- Stage 4: Minimal runtime ----
FROM public.ecr.aws/docker/library/alpine:3.21.8@sha256:ce64758a109eb420d874a118f87920e625e12d3634e03b4a5573fd9f6e5d3507

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S app && adduser -S app -G app

WORKDIR /app

# Go binary
COPY --from=backend /server ./server

# React SPA (served by Go when STATIC_DIR is set)
COPY --from=frontend /app/web/dist ./static

# Database migrations, also embedded in the binary (`./server migrate`)
COPY --from=backend /app/internal/database/migrations ./migrations

# The pre-installed integrations and their lock
# (config.DefaultExtensionPreinstalledDir)
COPY --from=integrations /integrations ./integrations

# License and third-party notices: the two build stages' sections behind one
# header, so the file lists exactly what this image ships.
RUN --mount=type=bind,source=scripts/third-party-notices.sh,target=/notices.sh \
    --mount=type=bind,from=backend,source=/app/notices-go.md,target=/notices-go.md \
    --mount=type=bind,from=backend,source=/app/notices-rust.md,target=/notices-rust.md \
    --mount=type=bind,from=frontend,source=/app/notices-npm.md,target=/notices-npm.md \
    { sh /notices.sh header openloc && cat /notices-go.md /notices-rust.md /notices-npm.md; } > THIRD_PARTY_NOTICES.md \
    && chmod 0644 THIRD_PARTY_NOTICES.md
COPY --chmod=0644 LICENSE ./

RUN chown -R app:app /app

USER app

# The About page's two version lines: the commit and, for a public image, the
# release tag it is built from. Declared last, so they bust no earlier layer.
# A deployment's own VERSION or RELEASE_VERSION overrides them.
ARG GIT_HASH
ARG RELEASE_VERSION
ENV VERSION=$GIT_HASH RELEASE_VERSION=$RELEASE_VERSION

ENV STATIC_DIR=/app/static
EXPOSE 8080

CMD ["./server"]
