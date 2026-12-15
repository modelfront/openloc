# Shared build of an extension zip: manifest.json + extension.wasm + EXTRA.
# A Makefile sets NAME (the zip's name before -<version>), SRCS (what the
# module is built from) and EXTRA (more files for the zip, e.g. icon.png),
# then includes this file. Upload the zip in OpenLoc under Integrations →
# New integration → Upload zip file.

VERSION := $(shell sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' manifest.json)
ZIP := $(NAME)-$(VERSION).zip
# The Go release that built the published zips. Another release compiles
# different wasm bytes, and Go never switches to an older toolchain on its own,
# so GOTOOLCHAIN forces this one (Go downloads it on first use). Change it only
# together with a new version of every integration built with this SDK.
GO_TOOLCHAIN := go1.26.9
# The SDK's level, extsdk.Level in contract.go beside this file. The zip's
# manifest gets it as sdk_level, on the line after api_version; the source
# manifest never has the field.
SDK_DIR := $(dir $(lastword $(MAKEFILE_LIST)))
SDK_LEVEL := $(shell sed -n 's/^const Level = \([0-9][0-9]*\)$$/\1/p' $(SDK_DIR)contract.go)
ifeq ($(SDK_LEVEL),)
$(error extension.mk: no "const Level = <n>" in $(SDK_DIR)contract.go)
endif

# Reproducible: the same sources, SDK and GO_TOOLCHAIN give the same bytes on
# any machine. -trimpath drops the build machine's paths, -buildvcs=false the
# commit stamp; the entries get a fixed time and mode, and -X drops zip's
# extra (UTC timestamp, uid) fields.
$(ZIP): $(SRCS) manifest.json go.mod $(EXTRA) $(SDK_DIR)contract.go
	@if grep -q '"sdk_level"' manifest.json; then echo "manifest.json: remove sdk_level, the build writes it" >&2; exit 1; fi
	GOTOOLCHAIN=$(GO_TOOLCHAIN) GOOS=wasip1 GOARCH=wasm go build -trimpath -buildvcs=false -buildmode=c-shared -o extension.wasm .
	rm -f $(NAME)-*.zip
	stage=$$(mktemp -d) && \
	  awk -v level=$(SDK_LEVEL) '{ print } /^ *"api_version": *[0-9]+,$$/ { match($$0, /^ */); printf "%s\"sdk_level\": %d,\n", substr($$0, 1, RLENGTH), level; n++ } END { if (n != 1) { print "manifest.json: want one line \"api_version\": <n>, ending with a comma" > "/dev/stderr"; exit 1 } }' manifest.json > "$$stage"/manifest.json && \
	  $(if $(EXTRA),cp $(EXTRA) "$$stage"/ &&) mv extension.wasm "$$stage"/ && \
	  chmod 644 "$$stage"/* && touch -t 202001010000 "$$stage"/* && \
	  (cd "$$stage" && zip -X -q "$(CURDIR)/$(ZIP)" manifest.json extension.wasm $(EXTRA)) && \
	  rm -rf "$$stage"

# The source archive for the OpenLoc Integration Store's source review: the
# module's folder after `go mod vendor`, so it holds every dependency, the SDK
# included. With vendor/ in place Go builds the zip from it, which is the
# build the Store repeats; a zip built before vendoring has other bytes.
SOURCE_ZIP := $(NAME)-$(VERSION)-source.zip

.PHONY: source
source:
	GOTOOLCHAIN=$(GO_TOOLCHAIN) go mod vendor
	rm -f $(ZIP)
	$(MAKE) $(ZIP)
	zip -X -q -r $(SOURCE_ZIP) go.mod $(wildcard go.sum) manifest.json $(SRCS) vendor

.PHONY: test clean
test:
	go test ./...

clean:
	rm -f extension.wasm $(NAME)-*.zip
