//! Writes ICU4X's Chinese/Japanese dictionary, the one the segmenter uses, to
//! stdout as `word<TAB>cost` lines. internal/wordseg/zh-supplement/make.py
//! reads it to find the words ICU lacks and to fit costs on its scale.
//!
//!   cargo run --example cjdict --target <this machine's target> > cjdict.tsv
use std::io::{BufWriter, Write};

use icu_provider::prelude::*;
use icu_segmenter::provider::{Baked, DictionaryBreakData, SegmenterDictionaryAutoV2};

fn main() -> std::io::Result<()> {
    let id = DataIdentifierBorrowed::for_marker_attributes(DataMarkerAttributes::from_str_or_panic("cjdict"));
    let response: DataResponse<SegmenterDictionaryAutoV2> =
        Baked.load(DataRequest { id, ..Default::default() }).expect("the compiled data holds cjdict");
    let DictionaryBreakData::Char16Trie(trie) = response.payload.get() else {
        panic!("cjdict is not a Char16Trie");
    };
    let mut out = BufWriter::new(std::io::stdout().lock());
    for (word, cost) in trie.iter2() {
        writeln!(out, "{word}\t{cost}")?;
    }
    out.flush()
}
