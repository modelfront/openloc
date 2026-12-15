//! Chinese and Japanese runs split by lowest total word cost.
//!
//! ICU4X's dictionary segmenter takes the longest dictionary word at each
//! position. Its CJ dictionary still holds a cost for every word (lower is
//! more likely), so the split here is ICU4C's instead: of all the ways to cut
//! a run into dictionary words, the one whose costs add up to the least, a
//! character that starts no one-character word costing `UNKNOWN_COST`. The
//! words of `zh_supplement` count as dictionary words too.

use icu_provider::prelude::*;
use icu_segmenter::provider::{Baked, DictionaryBreakData, SegmenterDictionaryAutoV2};

/// Longest dictionary word tried at a position, in characters.
const MAX_WORD_LEN: usize = 20;
/// Cost of one character with no one-character dictionary word.
const UNKNOWN_COST: u32 = 255;

/// Reports a code point that ICU4X 2.4 sends to the CJ dictionary
/// (`ComplexScript::ChineseOrJapanese` in icu_segmenter's
/// `rule_segmenter_v1/script_iter.rs`): Han, Hiragana and a few marks.
/// Katakana is not one: the word-break rules keep a Katakana run whole.
/// Keep this list equal to that one when icu_segmenter is bumped.
pub(crate) fn is_cj(c: char) -> bool {
    matches!(c as u32,
        0x2E80..=0x2E99
        | 0x2E9B..=0x2EF3
        | 0x2F00..=0x2FD5
        | 0x3005
        | 0x3007
        | 0x3021..=0x3029
        | 0x3038..=0x303B
        | 0x3041..=0x3096
        | 0x309D..=0x309F
        | 0x3400..=0x4DBF
        | 0x4E00..=0x9FFF
        | 0xF900..=0xFA6D
        | 0xFA70..=0xFAD9
        | 0x16FE2
        | 0x16FE3
        | 0x16FF0..=0x16FF6
        | 0x1B001..=0x1B11F
        | 0x1B132
        | 0x1B150..=0x1B152
        | 0x1F200
        | 0x20000..=0x2A6DF
        | 0x2A700..=0x2B81D
        | 0x2B820..=0x2CEAD
        | 0x2CEB0..=0x2EBE0
        | 0x2EBF0..=0x2EE5D
        | 0x2F800..=0x2FA1D
        | 0x30000..=0x3134A
        | 0x31350..=0x33479)
}

/// The CJ dictionary that `WordSegmenter::new_dictionary` uses.
pub(crate) struct Dictionary(DataPayload<SegmenterDictionaryAutoV2>);

impl Dictionary {
    pub(crate) fn load() -> Self {
        let id = DataIdentifierBorrowed::for_marker_attributes(DataMarkerAttributes::from_str_or_panic("cjdict"));
        let response: DataResponse<SegmenterDictionaryAutoV2> = Baked
            .load(DataRequest { id, ..Default::default() })
            .unwrap_or_else(|_| unreachable!("the compiled data holds cjdict"));
        Self(response.payload)
    }

    /// Calls `found(length, cost)` for every dictionary word that starts
    /// `chars`, ICU's words shortest first and then the supplement's;
    /// `length` counts characters.
    fn words_at(&self, chars: &[char], mut found: impl FnMut(usize, u32)) {
        let DictionaryBreakData::Char16Trie(trie) = self.0.get() else {
            unreachable!("cjdict is a Char16Trie")
        };
        let mut cursor = trie.cursor();
        for (i, &c) in chars.iter().take(MAX_WORD_LEN).enumerate() {
            cursor.step32(c as u32);
            if let Some(cost) = cursor.value() {
                found(i + 1, cost.max(0) as u32);
            }
            if cursor.is_empty() {
                break;
            }
        }
        crate::zh_supplement::words_at(chars, MAX_WORD_LEN, found);
    }

    /// Returns the character offsets inside `run` (never 0 or `run.len()`)
    /// where the lowest-cost split breaks it. Ties keep the split found first,
    /// as ICU4C does.
    pub(crate) fn split(&self, run: &[char]) -> Vec<usize> {
        let n = run.len();
        let mut best = vec![u32::MAX; n + 1];
        let mut prev = vec![0usize; n + 1];
        best[0] = 0;
        for i in 0..n {
            if best[i] == u32::MAX {
                continue;
            }
            let mut one_char_word = false;
            self.words_at(&run[i..], |len, cost| {
                one_char_word |= len == 1;
                let c = best[i].saturating_add(cost);
                if c < best[i + len] {
                    best[i + len] = c;
                    prev[i + len] = i;
                }
            });
            if !one_char_word {
                let c = best[i].saturating_add(UNKNOWN_COST);
                if c < best[i + 1] {
                    best[i + 1] = c;
                    prev[i + 1] = i;
                }
            }
        }
        let mut cuts = Vec::new();
        let mut j = n;
        while j > 0 {
            j = prev[j];
            if j > 0 {
                cuts.push(j);
            }
        }
        cuts.reverse();
        cuts
    }
}

/// Replaces the boundaries ICU4X put strictly inside each CJ run with the
/// lowest-cost split of that run, and keeps every other boundary, the run
/// edges included. `chars` is the input's characters with their offsets, in
/// the input's own units; `icu` is ICU4X's boundaries in the same units.
pub(crate) fn refine(icu: &[usize], chars: &[(usize, char)], len: usize, dict: &Dictionary) -> Vec<usize> {
    let mut out = Vec::with_capacity(icu.len());
    let mut icu = icu.iter().copied().peekable();
    let mut run: Vec<char> = Vec::new();
    let mut i = 0;
    while i < chars.len() {
        if !is_cj(chars[i].1) {
            i += 1;
            continue;
        }
        let start = i;
        while i < chars.len() && is_cj(chars[i].1) {
            i += 1;
        }
        let (run_start, run_end) = (chars[start].0, chars.get(i).map_or(len, |c| c.0));
        while let Some(b) = icu.next_if(|&b| b <= run_start) {
            out.push(b);
        }
        while icu.next_if(|&b| b < run_end).is_some() {}
        run.clear();
        run.extend(chars[start..i].iter().map(|c| c.1));
        out.extend(dict.split(&run).into_iter().map(|cut| chars[start + cut].0));
    }
    out.extend(icu);
    out
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pieces(text: &str) -> Vec<&str> {
        let chars: Vec<char> = text.chars().collect();
        let dict = Dictionary::load();
        let mut cuts = dict.split(&chars);
        cuts.push(chars.len());
        let mut byte = 0;
        let mut at = 0;
        cuts.iter()
            .map(|&cut| {
                let start = byte;
                byte += chars[at..cut].iter().map(|c| c.len_utf8()).sum::<usize>();
                at = cut;
                &text[start..byte]
            })
            .collect()
    }

    #[test]
    fn lowest_cost_beats_longest_match() {
        // Longest match gives 研究生|命 and 和尚|未结|婚.
        assert_eq!(pieces("研究生命起源"), ["研究", "生命", "起源"]);
        assert_eq!(pieces("和尚未结婚"), ["和", "尚未", "结婚"]);
    }

    #[test]
    fn unknown_characters_stand_alone() {
        // U+9FD0 is a Han character outside the dictionary.
        assert_eq!(pieces("\u{9FD0}\u{9FD1}"), ["\u{9FD0}", "\u{9FD1}"]);
    }

    #[test]
    fn katakana_is_not_cj() {
        assert!(!is_cj('ウ'));
        assert!(is_cj('う'));
        assert!(is_cj('𠮷'));
    }
}
