#!/bin/sh
# Writes licenses/: the license texts of everything compiled into wordseg.wasm,
# and licenses/crates.tsv, one notices record per package in the format
# scripts/third-party-notices.sh renders (name, version, label, origin,
# license files relative to the repository root). The image builds and CI have
# no Rust, so the notices print from these committed files alone. Run by the
# Makefile after the build, in internal/wordseg/. POSIX sh.
#
# What it lists:
#   - the Rust standard library (core, alloc, std), from the pinned toolchain:
#     its copyright statement and license texts;
#   - BUNDLED, the crates.io crates the standard library carries that keep code
#     in the module on wasm32 (dlmalloc is the global allocator there), with
#     the texts the toolchain's COPYRIGHT-library.html reproduces;
#   - data compiled into the module from outside the crates: each SOURCE
#     file here names the data and its version ("<name><TAB><version>"), and
#     the license files next to it are the data's;
#   - every crate Cargo.lock links into the module for wasm32: normal
#     dependencies only. Build dependencies and proc macros (with the crates
#     only they use) run on the build machine and leave no code in the module,
#     so they are left out. crate-notices/<crate>-<version>/ adds the notices
#     a crate's data carries beyond the license file the crate ships, next to
#     it; a folder for a version the module does not link fails the build, so
#     an upgrade cannot carry old notices over.
set -eu

BUNDLED="dlmalloc"
out=licenses
prefix=internal/wordseg/$out
tab="$(printf '\t')"
die() { echo "crates.sh: $*" >&2; exit 1; }

[ -f rust/Cargo.lock ] || die "run this in internal/wordseg"
sysroot="$(cd rust && rustc --print sysroot)"
rust_version="$(cd rust && rustc --version | cut -d' ' -f2)"
docs="$sysroot/share/doc/rust"
copyright="$docs/COPYRIGHT-library.html"
[ -f "$copyright" ] || die "$copyright not found"

# unhtml: HTML text to plain text, for the few entities the file uses.
unhtml() {
  sed -e 's/<[^>]*>//g' -e 's/&#34;/"/g' -e "s/&#39;/'/g" -e 's/&#60;/</g' -e 's/&#62;/>/g' \
      -e 's/&quot;/"/g' -e 's/&lt;/</g' -e 's/&gt;/>/g' -e 's/&#38;/\&/g' -e 's/&amp;/\&/g'
}

# record <name> <version> <label> <origin> <dir>: one record line, with the
# files of licenses/<dir> as its license files.
record() {
  printf '%s\t%s\t%s\t%s' "$1" "$2" "$3" "$4"
  for f in $(ls "$out/$5"); do printf '\t%s/%s/%s' "$prefix" "$5" "$f"; done
  printf '\n'
}

rm -rf "$out"
mkdir -p "$out"
records=""

# The standard library: its copyright statement (the file's text up to the
# list of out-of-tree crates) and the license texts it names.
dir="rust-std-$rust_version"
mkdir -p "$out/$dir"
awk '/<h2[^>]*>Out-of-tree dependencies/ { exit } /<body/ { on = 1 } on' "$copyright" | unhtml \
  | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//' | cat -s | sed '/./,$!d' > "$out/$dir/COPYRIGHT"
for l in Apache-2.0 MIT Unicode-3.0; do cp "$docs/licenses/$l.txt" "$out/$dir/LICENSE-$l.txt"; done
records="$records$(record "Rust standard library (core, alloc, std)" "$rust_version" "(Apache-2.0 OR MIT) AND Unicode-3.0" - "$dir")
"

# Crates the standard library bundles: name, version, label and texts from
# the toolchain's copyright file, one <h3> per crate, one <pre> per text.
for name in $BUNDLED; do
  versions="$(sed -n "s|.*<h3>📦 $name-\([^<]*\)</h3>.*|\1|p" "$copyright")"
  [ "$(printf '%s\n' "$versions" | grep -c .)" = 1 ] || die "want one $name in $copyright, found: $versions"
  dir="$name-$versions"
  mkdir -p "$out/$dir"
  label="$(awk -v h="<h3>📦 $dir</h3>" '$0 ~ h { on = 1; next } on && /<h3>/ { exit }
    on && /<b>License:<\/b>/ { sub(/.*<b>License:<\/b>[[:space:]]*/, ""); sub(/<\/p>.*/, ""); print; exit }' "$copyright")"
  [ -n "$label" ] || die "$dir: no License: line in $copyright"
  awk -v h="<h3>📦 $dir</h3>" -v d="$out/$dir" '
    $0 ~ h { on = 1; next }
    on && /<h3>/ { exit }
    on && /<summary><code>/ { f = $0; sub(/.*<summary><code>/, "", f); sub(/<\/code>.*/, "", f); next }
    on && f != "" && /<pre>/ { sub(/.*<pre>/, ""); pre = 1; if ($0 == "") next }
    on && pre && /<\/pre>/ { sub(/<\/pre>.*/, ""); if ($0 !~ /^[[:space:]]*$/) print > (d "/" f); close(d "/" f); pre = 0; f = ""; next }
    on && pre { print > (d "/" f) }' "$copyright"
  for f in "$out/$dir"/*; do
    unhtml < "$f" | sed -e 's/[[:space:]]*$//' > "$f.tmp" && mv "$f.tmp" "$f"
  done
  [ -n "$(ls "$out/$dir")" ] || die "$dir: no license text in $copyright"
  records="$records$(record "$name" "$versions" "$label" - "$dir")
"
done

# Data compiled into the module: zh-supplement/SOURCE and the like.
for f in */SOURCE; do
  [ -f "$f" ] || continue
  IFS="$tab" read -r name version < "$f" || [ -n "${name:-}" ] || die "$f: want <name><TAB><version>"
  [ -n "${name:-}" ] && [ -n "${version:-}" ] || die "$f: want <name><TAB><version>"
  dir="$(dirname "$f")-$version"
  mkdir -p "$out/$dir"
  find "$(dirname "$f")" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'LICENCE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) \
    -exec cp {} "$out/$dir/" \;
  [ -n "$(ls "$out/$dir")" ] || die "$f: no license file next to it"
  records="$records$(record "$name" "$version" - - "$dir")
"
done

# The crates Cargo.lock links into the module, with the license files at the
# top of each package, as in scripts/third-party-notices.sh.
registry="${CARGO_HOME:-$HOME/.cargo}/registry/src"
crates="$(cd rust && cargo tree --locked --target wasm32-unknown-unknown -e normal,no-proc-macro \
  --prefix none --no-dedupe --format "{p}$tab{l}" | grep -v ' (' | sort -u)"
[ -n "$crates" ] || die "cargo tree listed no crates"
printf '%s\n' "$crates" | {
  while IFS="$tab" read -r nv label; do
    name="${nv% v*}"; version="${nv##* v}"
    src="$(ls -d "$registry"/*/"$name-$version" 2>/dev/null | head -n 1)"
    [ -d "$src" ] || die "$name $version is not in $registry; build first"
    mkdir -p "$out/$name-$version"
    find "$src" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'LICENCE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) \
      ! -iname '*.rs' ! -iname '*.toml' ! -iname '*.json' -exec cp {} "$out/$name-$version/" \;
    [ -n "$(ls "$out/$name-$version")" ] || die "$name $version ships no license file"
    [ ! -d "crate-notices/$name-$version" ] || cp "crate-notices/$name-$version"/* "$out/$name-$version/"
    record "$name" "$version" "${label:--}" Cargo.toml "$name-$version"
  done
} > "$out/crates.tsv.tmp"
linked="$(printf '%s\n' "$crates" | cut -f1 | sed 's/ v/-/')"
for d in crate-notices/*/; do
  [ -d "$d" ] || continue
  d="$(basename "$d")"
  printf '%s\n' "$linked" | grep -qxF -- "$d" \
    || die "crate-notices/$d: the module links no $d; refresh its notices for the version it links (crate-notices/README.md)"
done
{ printf '%s' "$records"; cat "$out/crates.tsv.tmp"; } > "$out/crates.tsv"
rm "$out/crates.tsv.tmp"
chmod -R u=rwX,go=rX "$out"
