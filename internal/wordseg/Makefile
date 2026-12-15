# Builds wordseg.wasm, the word segmenter run by Go (wazero) and by the
# browser: ICU4X's dictionary word segmenter, with a lowest-cost split inside
# Chinese/Japanese runs, as one WASM module with no imports. Then writes
# licenses/ (crates.sh): the license texts of everything compiled into it and
# the notices records scripts/third-party-notices.sh prints.
#
# Reproducible: rust/rust-toolchain.toml pins the Rust release, Cargo.lock pins
# every crate (--locked), the release profile uses one codegen unit, and
# --remap-path-prefix replaces the machine's paths in the few strings that keep
# them. The build platform matters too: proc macros are compiled for it, their
# crate hashes reach every crate that uses them, and those hashes decide the
# order of the module's functions, so another platform builds the same code
# into different bytes. The committed files therefore always come from RUST_IMAGE
# on linux/arm64: built right here on such a machine (CI runs in RUST_IMAGE),
# and in RUST_IMAGE under Docker anywhere else. `make ci-wordseg` at the
# repository root checks that a rebuild leaves them unchanged.

RUST_IMAGE := public.ecr.aws/docker/library/rust:1.99.1-bookworm@sha256:e6f2cff35d0f309acf8433b4f05878ed77092602c5065cc81801177da0bb3a9c
BUILD_PLATFORM := linux/arm64
BUILD_HOST := aarch64-unknown-linux-gnu

CARGO_HOME ?= $(HOME)/.cargo
CARGO_TARGET_DIR ?= rust/target
TARGET := wasm32-unknown-unknown
RUSTFLAGS_REPRO := --remap-path-prefix=$(CARGO_HOME)/registry/src=/cargo/registry/src --remap-path-prefix=$(CURDIR)/rust=/wordseg

.PHONY: all clean test

ifeq ($(shell rustc -vV 2>/dev/null | sed -n 's/^host: //p'),$(BUILD_HOST))

all: wordseg.wasm licenses/crates.tsv

# rustup toolchain install reads rust-toolchain.toml: the release and the
# wasm32 target.
wordseg.wasm: $(wildcard rust/src/*.rs) $(wildcard rust/lists/*) rust/Cargo.toml rust/Cargo.lock rust/rust-toolchain.toml
	cd rust && rustup toolchain install
	cd rust && RUSTFLAGS="$(RUSTFLAGS_REPRO)" cargo build --locked --release --target $(TARGET)
	cp $(CARGO_TARGET_DIR)/$(TARGET)/release/wordseg.wasm $@

licenses/crates.tsv: wordseg.wasm crates.sh $(wildcard */SOURCE) $(wildcard crate-notices/*/*)
	sh crates.sh

# The Rust unit tests: the UTF-8 and UTF-16 entry points agree, the
# lowest-cost split, the supplement list.
test:
	cd rust && rustup toolchain install && cargo test --locked

else

# The repository is mounted whole, crates are cached in a named volume, and
# the image's own build output stays apart from a native one.
all:
	docker run --rm --platform $(BUILD_PLATFORM) \
	  -v "$(abspath ../..):/src" -w /src/internal/wordseg \
	  -v openloc-wordseg-cargo-registry:/usr/local/cargo/registry \
	  -e CARGO_TARGET_DIR=/src/internal/wordseg/rust/target/$(subst /,-,$(BUILD_PLATFORM)) \
	  $(RUST_IMAGE) make -B all

test:
	docker run --rm --platform $(BUILD_PLATFORM) \
	  -v "$(abspath ../..):/src" -w /src/internal/wordseg \
	  -v openloc-wordseg-cargo-registry:/usr/local/cargo/registry \
	  -e CARGO_TARGET_DIR=/src/internal/wordseg/rust/target/$(subst /,-,$(BUILD_PLATFORM)) \
	  $(RUST_IMAGE) make test

endif

clean:
	rm -rf rust/target
