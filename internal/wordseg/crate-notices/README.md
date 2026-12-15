# Notices beyond a crate's license file

`../crates.sh` copies `<crate>-<version>/` here next to the license files that
version of the crate ships, into `../licenses/<crate>-<version>/`, so the
notices print them under that crate's entry. A folder for a version the module
does not link fails the build: after an upgrade, the notices must be checked
and the folder renamed.

`icu_segmenter_data-2.4.0/NOTICE-icu-dictionaries`: the crate's data holds
ICU's word-break dictionaries, whose notices are sections of ICU's LICENSE, not
of the crate's. After an ICU4X upgrade, take the ICU export tag the new release
built its data from (`TESTED_ICUEXPORT_TAG` in ICU4X's
`provider/source/src/lib.rs` at the release tag), copy the dictionary sections
of ICU's LICENSE at that tag and the copyright lines of the dictionary files
it has no section for (`icu4c/source/data/brkitr/dictionaries/*.txt`), verbatim, update the ICU4X version and the tag in
the file's first lines, rename the folder for the new crate version, then
`make -C ..` and commit `../licenses/`.
