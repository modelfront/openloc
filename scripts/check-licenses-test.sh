#!/usr/bin/env bash
# Tests scripts/check-licenses.sh and the parts of scripts/third-party-notices.sh
# it relies on, on fixtures: a gate that cannot fail is no gate, so
# `make check-licenses` runs this first. No Docker and no Go toolchain: the
# check takes notices files as arguments or meets a fake `docker` on PATH, and
# the generator's Go section meets a fake `go`.
#
#   scripts/check-licenses-test.sh
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
check="$root/scripts/check-licenses.sh"
gen="$root/scripts/third-party-notices.sh"
T="$(mktemp -d)"; trap 'rm -rf "$T"' EXIT
failures=0
future="$(( $(date +%Y) + 1 ))-01-01"
today="$(date +%F)"

# run <expected exit> <exceptions file or -> <args...>: runs the check, keeps
# its combined output in $out and checks the exit code.
run() {
  local want="$1" exc="$2"; shift 2
  [ "$exc" != - ] || exc="$T/none.toml"
  set +e
  out="$(CHECK_LICENSES_EXCEPTIONS="$exc" "$check" "$@" 2>&1)"
  local got=$?
  set -e
  [ "$got" = "$want" ] || { echo "  FAIL  exit $got, wanted $want:"; printf '%s\n' "$out" | sed 's/^/        /'; failures=$((failures + 1)); }
}
# The helpers read $out from a here-string: piped, a large output would meet
# grep -q exiting early, and pipefail would report the writer's SIGPIPE.
has()   { if grep -qF -- "$1" <<< "$out"; then echo "  ok    $2"; else echo "  FAIL  $2 (output lacks: $1)"; failures=$((failures + 1)); fi; }
lacks() { if grep -qF -- "$1" <<< "$out"; then echo "  FAIL  $2 (output has: $1)"; failures=$((failures + 1)); else echo "  ok    $2"; fi; }
same()  { if [ "$1" = "$2" ]; then echo "  ok    $3"; else echo "  FAIL  $3 (got '$1', wanted '$2')"; failures=$((failures + 1)); fi; }
has_line() { if grep -q -- "$1" <<< "$out"; then echo "  ok    $2"; else echo "  FAIL  $2 (no line matching: $1)"; failures=$((failures + 1)); fi; }

# Fixtures go through the generator itself: entry renders one record, section
# prints the heading, so the test reads exactly what an image would print.
entry()   { printf '%s\t%s\t%s\t-%s\n' "$1" "$2" "$3" "${4:+	$4}" | "$gen" render; }
section() { "$gen" section "$1"; }
# exception <file> <package> <license> <expires> [reason]: appends one entry.
exception() {
  printf '\n[[Exceptions]]\npackage = "%s"\nlicense = "%s"\nreason = "%s"\nexpires = %s\n' "$2" "$3" "${5:-r}" "$4" >> "$1"
}

# A license text that tries to end the fence and inject entries, once as is
# and once with CRLF line ends and a trailing space, which rendering strips.
printf 'MIT License\n\nPermission is hereby granted, free of charge\n````\n## %s\n### smuggled 9.9\n\nLicense: GPL-3.0\n````\n' \
  "$(section npm | head -n 1 | cut -c4-)" > "$T/tricky-LICENSE"
awk '{ printf "%s \r\n", $0 }' "$T/tricky-LICENSE" > "$T/tricky-crlf-LICENSE"

{
  section go
  entry "Go standard library and runtime" go1.26.9 "BSD-3-Clause"
  entry github.com/good/mod v1.0.0 "MIT"
  entry github.com/tricky/mod v3.0.0 "-" "$T/tricky-LICENSE"
  entry github.com/trickier/mod v3.1.0 "-" "$T/tricky-crlf-LICENSE"
  entry github.com/dual/mod v2.0.0 "Apache-2.0 OR BSD-2-Clause"
  entry "Unicode CLDR locale data (internal/langcode)" 48.2.3 "Unicode-3.0"
  section npm
  entry dompurify 3.4.16 "(MPL-2.0 OR Apache-2.0)"
  entry victory-vendor 37.3.6 "MIT AND ISC"
  entry @scope/pkg 1.0.0 "BSD"
  section py
  entry python-docx 1.2.0 "MIT License"
  entry uvloop 0.23.0 "Apache Software License / MIT License"
  entry pillow 12.3.0 "MIT-CMU"
  entry pytesseract 0.3.13 "Apache Software License"
  entry pypdfium2 5.13.0 "BSD-3-Clause, Apache-2.0, dependency licenses"
  section rust
  entry "Rust standard library (core, alloc, std)" 1.99.1 "(Apache-2.0 OR MIT) AND Unicode-3.0"
  entry dlmalloc 0.2.14 "MIT/Apache-2.0"
} > "$T/good.md"

{
  section go
  entry github.com/good/mod v1.0.0 "MIT"
  entry github.com/copyleft/mod v1.0.0 "GPL-3.0"
  entry github.com/unknown/mod v1.0.0 "see text"
  entry github.com/nofile/mod v1.0.0 "none found"
  printf '### github.com/blank/mod v1.0.0\n\nLicense: \n\n'
  entry github.com/parens/mod v1.0.0 "()"
  section npm
  entry both-apply 1.0.0 "MIT AND GPL-2.0"
  entry a-choice 1.0.0 "MIT OR GPL-2.0"
  section py
  entry classified 1.0 "MIT License / GNU General Public License v3 (GPLv3)"
  section rust
  entry icu_segmenter 2.4.0 "Unicode-3.0"
  entry copyleft-crate 1.0.0 "LGPL-2.1-or-later"
} > "$T/bad.md"

echo "permissive notices pass, including a text that tries to end its fence"
exception "$T/pypdfium2.toml" py:pypdfium2 "BSD-3-Clause, Apache-2.0, dependency licenses" "$future"
run 0 "$T/pypdfium2.toml" "$T/good.md"
has "16 packages (6 go, 3 npm, 5 py, 2 rust), 1 accepted" "counts every entry once, none inside a fence"
lacks "smuggled" "a fence is closed only by the run of backticks that opened it"
same "$(grep -c '^`````$' "$T/good.md")" 4 "the generator picks a longer fence for such texts, CRLF or not"

echo "copyleft, unknown and blank licenses fail, naming the packages"
run 1 - "$T/bad.md"
has "8 of 11 packages (6 go, 2 npm, 1 py, 2 rust)" "flags eight"
has "go:github.com/copyleft/mod v1.0.0  License: GPL-3.0" "GPL"
has "go:github.com/unknown/mod v1.0.0  License: see text" "a license the generator could not name"
has "go:github.com/nofile/mod v1.0.0  License: none found" "a package without a license file"
has_line '^  go:github.com/blank/mod v1.0.0  License: $' "a blank label"
has "go:github.com/parens/mod v1.0.0  License: ()" "a label with no license name"
has "npm:both-apply 1.0.0  License: MIT AND GPL-2.0" "AND needs every part"
has "py:classified 1.0  License: MIT License / GNU General Public License v3 (GPLv3)" "a classifier list needs every part"
has "rust:copyleft-crate 1.0.0  License: LGPL-2.1-or-later" "a Rust crate is judged like the others"
lacks "rust:icu_segmenter" "an allowed Rust crate is not named"
lacks "npm:a-choice" "OR needs one part"
lacks "go:github.com/good/mod" "an allowed package is not named"
has "with the license as printed above, a reason and an expiry date" "says what to do"

echo "a reviewed exception accepts a package while its license and date hold"
exception "$T/exc.toml" go:github.com/copyleft/mod "GPL-3.0" "$future" "example = reviewed"
exception "$T/exc.toml" go:github.com/unknown/mod "MIT" "$future" "the label changed since the review"
exception "$T/exc.toml" npm:not-shipped "GPL-3.0" "$future"
run 1 "$T/exc.toml" "$T/bad.md"
has "accepted by $T/exc.toml:" "accepted entries are listed"
has "go:github.com/copyleft/mod v1.0.0  License: GPL-3.0  (exception until $future: example = reviewed)" "matching license and date accept"
has "go:github.com/unknown/mod v1.0.0  License: see text  (its exception covers \"MIT\", not this)" "a changed label is flagged again"
has "names npm:not-shipped, which no image ships" "an unused entry warns"

echo "an expired entry fails on its own, from its expiry date on"
exception "$T/expired.toml" py:pypdfium2 "BSD-3-Clause, Apache-2.0, dependency licenses" "$future"
exception "$T/expired.toml" go:github.com/good/mod "MIT" 2020-01-01
run 1 "$T/expired.toml" "$T/good.md"; has "1 of 16 packages" "only the expired entry fails"
has "go:github.com/good/mod  exception expired on 2020-01-01" "a past date"
exception "$T/today.toml" py:pypdfium2 "BSD-3-Clause, Apache-2.0, dependency licenses" "$future"
exception "$T/today.toml" go:github.com/good/mod "MIT" "$today"
run 1 "$T/today.toml" "$T/good.md"; has "exception expired on $today" "the expiry date itself"
exception "$T/unused.toml" npm:not-shipped "GPL-3.0" "$future"
exception "$T/unused.toml" py:pypdfium2 "BSD-3-Clause, Apache-2.0, dependency licenses" "$future"
run 0 "$T/unused.toml" "$T/good.md"; has "names npm:not-shipped, which no image ships" "an unused entry alone only warns"

echo "exceptions make a clean run"
for p in "go:github.com/copyleft/mod:GPL-3.0" "go:github.com/unknown/mod:see text" "go:github.com/nofile/mod:none found" \
         "npm:both-apply:MIT AND GPL-2.0" "py:classified:MIT License / GNU General Public License v3 (GPLv3)" \
         "rust:copyleft-crate:LGPL-2.1-or-later"; do
  exception "$T/exc2.toml" "${p%%:*}:$(printf '%s' "${p#*:}" | cut -d: -f1)" "${p##*:}" "$future"
done
grep -v -e blank -e parens "$T/bad.md" > "$T/bad2.md"
run 0 "$T/exc2.toml" "$T/bad2.md"; has "6 accepted by $T/exc2.toml, the rest on the allowlist" "says what was accepted"

echo "a bad exceptions file fails"
printf '[[Exceptions]]\npackage = "npm:a"\nreason = "r"\nexpires = %s\n' "$future" > "$T/exc3.toml"
run 1 "$T/exc3.toml" "$T/good.md"; has "entry 1 needs package, license, reason and expires" "a missing field"
printf '[[Exceptions]]\npackage = "npm:a"\nlicense = "X"\nreason = "r"\nexpires = 2030-1-1\n' > "$T/exc3.toml"
run 1 "$T/exc3.toml" "$T/good.md"; has "expires must be YYYY-MM-DD" "a bad date"
printf '[[Exceptions]]\npackage = "a"\nlicense = "X"\nreason = "r"\nexpires = %s\n' "$future" > "$T/exc3.toml"
run 1 "$T/exc3.toml" "$T/good.md"; has "package must be go:<name>, npm:<name>, py:<name> or rust:<name>" "a package without its ecosystem"
printf 'garbage\n' > "$T/exc3.toml"
run 1 "$T/exc3.toml" "$T/good.md"; has "line 1: unexpected line: garbage" "a line that is not an entry"
awk '{ printf "%s\r\n", $0 }' "$T/pypdfium2.toml" > "$T/crlf.toml"
run 0 "$T/crlf.toml" "$T/good.md"; has "1 accepted" "a CRLF checkout of the file still parses"

echo "a missing or empty ecosystem section fails instead of passing"
{ section go; entry github.com/good/mod v1.0.0 "MIT"; section npm; entry a 1.0.0 "MIT"; } > "$T/nopy.md"
run 1 - "$T/nopy.md"; has "the notices list no py packages" "a missing section"
{ section go; entry github.com/good/mod v1.0.0 "MIT"; section npm; section py; } > "$T/emptynpm.md"
run 1 - "$T/emptynpm.md"; has "the notices list no npm packages" "an empty section"
grep -v -e '^## Word segmenter' -e '^### Rust standard library' -e '^### dlmalloc' "$T/good.md" > "$T/norust.md"
run 1 - "$T/norust.md"; has "the notices list no rust packages" "a missing Rust section"
{ cat "$T/good.md"; printf '### headless 1.0\n\nNo license line here.\n\n'; } > "$T/headless.md"
run 1 - "$T/headless.md"; has "package headings but" "a heading without its License: line is malformed, not skipped"
run 1 - "$T/missing.md"; has "no such notices file" "a missing file"

echo "the Go label is read from the whole text, restrictive terms first"
lic() { printf '%s' "$2" > "$T/lic-$1"; printf '%s\n' "$T/lic-$1"; }
mit="$(lic mit 'The MIT License. Permission is hereby granted, free of charge, to any person')"
same "$("$gen" label "$mit")" "MIT" "MIT"
same "$("$gen" label "$(lic apache 'Licensed under the Apache License, Version 2.0 (the "License")')")" "Apache-2.0" "Apache-2.0"
same "$("$gen" label "$(lic bsd2 'Redistribution and use in source and binary forms, with or without modification, are permitted')")" "BSD-2-Clause" "BSD-2-Clause"
same "$("$gen" label "$(lic bsd3 'Redistribution and use in source and binary forms ... may be used to endorse or promote products')")" "BSD-3-Clause" "BSD-3-Clause"
same "$("$gen" label "$(lic bsd4 'Redistribution and use in source and binary forms ... All advertising materials mentioning features ... endorse or promote')")" "BSD-4-Clause" "BSD-4-Clause"
same "$("$gen" label "$(lic isc 'Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted, provided that the above copyright notice and this permission notice appear in all copies.')")" "ISC" "ISC"
same "$("$gen" label "$(lic 0bsd 'Permission to use, copy, modify, and/or distribute this software for any purpose with or without fee is hereby granted.')")" "0BSD" "0BSD"
same "$("$gen" label "$(lic gpl3 'GNU GENERAL PUBLIC LICENSE Version 3, 29 June 2007 ... If this is what you want to do, use the GNU Lesser General Public License instead of this License.')")" "GPL-3.0" "GPL-3.0, although it ends by naming the LGPL"
same "$("$gen" label "$(lic gpl2 'GNU GENERAL PUBLIC LICENSE Version 2, June 1991 ... use the GNU Library General Public License instead of this License.')")" "GPL-2.0" "GPL-2.0, although it ends by naming the Library GPL"
same "$("$gen" label "$(lic lgpl 'GNU Lesser General Public License, version 2.1, February 1999 ... the ordinary GNU General Public License')")" "LGPL-2.1" "LGPL in title case, although it speaks of the GPL"
same "$("$gen" label "$(lic agpl 'GNU AFFERO GENERAL PUBLIC LICENSE Version 3')")" "AGPL-3.0" "AGPL-3.0"
same "$("$gen" label "$(lic mpl 'Mozilla Public License Version 2.0 ... "Secondary License" means either the GNU General Public License, Version 2.0, the GNU Lesser General Public License, Version 2.1, the GNU Affero General Public License, Version 3.0')")" "MPL-2.0" "MPL-2.0, although it names the GNU licenses"
same "$("$gen" label "$(lic commons 'MIT License. Permission is hereby granted, free of charge ... "Commons Clause" License Condition v1.0')")" "Commons Clause" "a rider on a permissive grant"
same "$("$gen" label "$(lic late "$(printf 'Permission is hereby granted, free of charge, to any person. %6000s GNU General Public License version 3' '')")")" "GPL-3.0" "a copyleft text after 4000 bytes of permissive text"
gpl="$(lic copying 'GNU GENERAL PUBLIC LICENSE Version 2, June 1991')"
same "$("$gen" label "$mit" "$gpl")" "MIT AND GPL-2.0" "two license files give both labels"
mkdir -p "$T/nf"; printf 'Copyright 2020 Someone\n' > "$T/nf/NOTICE"; printf 'Additional IP Rights Grant\n' > "$T/nf/PATENTS"
same "$("$gen" label "$mit" "$T/nf/NOTICE" "$T/nf/PATENTS")" "MIT" "NOTICE and PATENTS do not label"
same "$("$gen" label "$(lic empty '')")" "none found" "an empty file is no license file"
same "$("$gen" label)" "none found" "no file at all"
same "$("$gen" label "$(lic odd 'All rights reserved. Contact the author.')")" "see text" "an unknown text"

echo "a failing Go listing fails the generator instead of leaving a short section"
mkdir -p "$T/bin" "$T/goroot" "$T/mod"
printf 'MIT License\nPermission is hereby granted, free of charge\n' > "$T/goroot/LICENSE"
printf 'MIT License\nPermission is hereby granted, free of charge\n' > "$T/mod/LICENSE"
cat > "$T/bin/go" <<'SH'
#!/bin/sh
case "$1 $2" in
  "list -deps")   printf 'example.com/mod v1.0.0 %s\n' "$FAKE_MOD_DIR" ;;
  "env GOROOT")   echo "$FAKE_GOROOT" ;;
  "env GOVERSION") echo go1.0.0 ;;
  *) exit 1 ;;
esac
SH
chmod +x "$T/bin/go"
set +e
out="$(cd "$root" && PATH="$T/bin:$PATH" FAKE_MOD_DIR="$T/mod" FAKE_GOROOT="$T/goroot" "$gen" go 2>&1)"; got=$?
set -e
same "$got" 0 "a Go section renders"
has "### Go standard library and runtime go1.0.0" "the standard library comes first"
has_line '^### Unicode CLDR locale data (internal/langcode) [0-9][0-9.]*$' "then the CLDR data with its version"
has "License: Unicode-3.0" "labelled Unicode-3.0, not MIT"
has "UNICODE LICENSE V3" "with the Unicode license text"
has "### example.com/mod v1.0.0" "then the modules"
same "$(printf '%s\n' "$out" | grep -c '^License: MIT$')" 2 "with their labels"

echo "data vendored into the main module is listed with its license"
mkdir -p "$T/work/internal/pkg/data" "$T/work/internal/langcode"
printf 'package langcode\n\nconst CLDRVersion = "1.0"\n' > "$T/work/internal/langcode/cldr_table.go"
cp "$root/internal/langcode/LICENSE-CLDR" "$T/work/internal/langcode/LICENSE-CLDR"
printf 'Some data\tv2\n' > "$T/work/internal/pkg/data/VENDORED"
printf 'UNICODE LICENSE V3\nPermission is hereby granted, free of charge\n' > "$T/work/internal/pkg/data/LICENSE"
set +e
out="$(cd "$T/work" && PATH="$T/bin:$PATH" FAKE_MOD_DIR="$T/mod" FAKE_GOROOT="$T/goroot" "$gen" go 2>&1)"; got=$?
set -e
same "$got" 0 "a Go section with vendored data renders"
has_line '^### Some data v2$' "the data gets an entry"
has_line '^License: Unicode-3.0$' "labelled Unicode-3.0, not MIT"
rm "$T/work/internal/pkg/data/LICENSE"
set +e
out="$(cd "$T/work" && PATH="$T/bin:$PATH" FAKE_MOD_DIR="$T/mod" FAKE_GOROOT="$T/goroot" "$gen" go 2>&1)"; got=$?
set -e
same "$got" 1 "vendored data without a license file fails the generator"
has "no license file next to it" "and says why"
set +e
out="$(PATH="$T/bin:$PATH" FAKE_MOD_DIR="$T/missing" FAKE_GOROOT="$T/goroot" "$gen" go 2>&1)"; got=$?
set -e
same "$got" 1 "a module missing from the cache fails the generator"
lacks "### Go standard library" "and prints no partial section"

echo "code vendored into the web app is listed in the npm section with its license"
mkdir -p "$T/web/node_modules/dep" "$T/web/licenses/some-icons"
printf '{"name":"dep","version":"1.0.0","license":"MIT"}\n' > "$T/web/node_modules/dep/package.json"
printf 'MIT License\nPermission is hereby granted, free of charge\n' > "$T/web/node_modules/dep/LICENSE"
cat > "$T/bin/npm" <<'SH'
#!/bin/sh
[ "$1" = ls ] || exit 1
printf '%s\n' "$PWD" "$PWD/node_modules/dep"
SH
chmod +x "$T/bin/npm"
printf 'Some icons\tv3\n' > "$T/web/licenses/some-icons/VENDORED"
printf 'MIT License\nPermission is hereby granted, free of charge\n' > "$T/web/licenses/some-icons/LICENSE"
set +e
out="$(cd "$T/web" && PATH="$T/bin:$PATH" "$gen" npm 2>&1)"; got=$?
set -e
same "$got" 0 "an npm section with vendored code renders"
has "### dep 1.0.0" "the package keeps its entry"
has_line '^### Some icons v3$' "the vendored code gets an entry"
same "$(printf '%s\n' "$out" | grep -c '^License: MIT$')" 2 "both labelled MIT"
rm "$T/web/licenses/some-icons/LICENSE"
set +e
out="$(cd "$T/web" && PATH="$T/bin:$PATH" "$gen" npm 2>&1)"; got=$?
set -e
same "$got" 1 "vendored code without a license file fails the generator"
has "no license file next to it" "and says why"

echo "the Rust section prints the committed records, and fails on a missing text"
set +e
out="$(cd "$root" && "$gen" rust 2>&1)"; got=$?
set -e
same "$got" 0 "the committed Rust records render"
has_line '^## Word segmenter: Rust crates compiled into `wordseg.wasm`$' "under their heading"
has_line '^### Rust standard library (core, alloc, std) [0-9][0-9.]*$' "the standard library comes first"
has_line '^### icu_segmenter [0-9][0-9.]*$' "then the crates"
same "$(printf '%s\n' "$out" | grep -c '^### ')" "$(grep -c . "$root/internal/wordseg/licenses/crates.tsv")" "one entry per record"
# ICU's word-break dictionaries ship inside icu_segmenter_data: its entry keeps
# the crate's Unicode-3.0 label and carries their notices from ICU's LICENSE.
icu_data="$(awk '/^### icu_segmenter_data /{on=1; print; next} on && /^### /{exit} on' <<< "$out")"
out="$icu_data"
has_line '^License: Unicode-3.0$' "icu_segmenter_data keeps its Unicode-3.0 label"
for notice in "Copyright (C) 2006-2008, Google Inc." "Copyright (c) 1999 TaBE Project." \
              "Copyright 2000, 2001, 2002, 2003 Nara Institute of Science" \
              "Copyright (C) 2013 Brian Eugene Wilson, Robert Martin Campbell." \
              "Copyright (c) 2013, LeRoy Benjamin Sharon" \
              "Copyright (c) 2006-2015 International Business Machines Corporation," \
              "Copyright (c) 2011-2015 International Business Machines Corporation"; do
  has "$notice" "its entry carries: $notice"
done
# Each section whole: the ends of the TaBE and IPADIC texts (IPADIC asks that
# its NO WARRANTY paragraphs travel with every copy) and the Burmese one, last.
has "COPYING.libtabe-----END" "the Chinese/Japanese notices end with the TaBE text"
has_line '^ #  NO WARRANTY$' "the IPADIC terms keep their NO WARRANTY section"
has "COPYING.ipadic-----END" "and end whole"
has_line '^ #  SUCH DAMAGE\.$' "the Burmese notice ends whole"
mkdir -p "$T/rs/internal/wordseg/licenses/a-1.0"
printf 'MIT License\nPermission is hereby granted, free of charge\n' > "$T/rs/internal/wordseg/licenses/a-1.0/LICENSE"
printf 'a\t1.0\tMIT\tCargo.toml\tinternal/wordseg/licenses/a-1.0/LICENSE\n' > "$T/rs/internal/wordseg/licenses/crates.tsv"
set +e
out="$(cd "$T/rs" && "$gen" rust 2>&1)"; got=$?
set -e
same "$got" 0 "a record with its text renders"
has_line '^License: MIT$' "with its declared label"
printf 'b\t2.0\tMIT\tCargo.toml\tinternal/wordseg/licenses/b-2.0/LICENSE\n' >> "$T/rs/internal/wordseg/licenses/crates.tsv"
set +e
out="$(cd "$T/rs" && "$gen" rust 2>&1)"; got=$?
set -e
same "$got" 1 "a record whose text is missing fails the generator"
has "b 2.0: internal/wordseg/licenses/b-2.0/LICENSE is missing or empty" "and names it"
lacks "### a 1.0" "and prints no partial section"
printf 'c\t3.0\tMIT\tCargo.toml\n' > "$T/rs/internal/wordseg/licenses/crates.tsv"
set +e
out="$(cd "$T/rs" && "$gen" rust 2>&1)"; got=$?
set -e
same "$got" 1 "a record without a license file fails the generator"
set +e
out="$(cd "$T" && "$gen" rust 2>&1)"; got=$?
set -e
same "$got" 1 "no committed records fail the generator"

echo "the Docker path reads both images as the runtime user"
mkdir -p "$T/images"
cat > "$T/bin/docker" <<'SH'
#!/usr/bin/env bash
case "$1" in
  buildx) exit 0 ;;
  run)    [ -z "${FAKE_DOCKER_FAIL:-}" ] || exit 1; cat "$FAKE_DOCKER_DIR/$3.md" ;;
  *)      exit 1 ;;
esac
SH
chmod +x "$T/bin/docker"
{ section go; entry github.com/good/mod v1.0.0 "MIT"; section rust; entry dlmalloc 0.2.14 "MIT/Apache-2.0"; section npm; entry a 1.0.0 "MIT"; } > "$T/images/openloc:check-licenses.md"
{ section py; entry pypdfium2 5.13.0 "BSD-3-Clause, Apache-2.0, dependency licenses"; } > "$T/images/openloc-docparser:check-licenses.md"
set +e
out="$(cd "$root" && PATH="$T/bin:$PATH" FAKE_DOCKER_DIR="$T/images" "$check" 2>&1)"; got=$?
set -e
same "$got" 0 "two images, the repo's own dependency-license-exceptions.toml"
has "accepted by dependency-license-exceptions.toml" "the committed pypdfium2 entry matches the label the image prints"
set +e
out="$(cd "$root" && PATH="$T/bin:$PATH" FAKE_DOCKER_DIR="$T/images" FAKE_DOCKER_FAIL=1 "$check" 2>&1)"; got=$?
set -e
same "$got" 1 "an image without readable LICENSE or notices fails"
has "missing or unreadable for the runtime user" "and says so"

# The pre-installed integrations are WASM modules built on pkg/extsdk's guest
# side; the modules only that side links ship in the image too.
out="$(cd "$root" && "$gen" go 2>&1)"
has_line '^### github.com/extism/go-pdk ' "the Go notices cover the integrations' guest modules"

if [ "$failures" -gt 0 ]; then echo "check-licenses-test: $failures failure(s)"; exit 1; fi
echo "check-licenses-test: all passed"
