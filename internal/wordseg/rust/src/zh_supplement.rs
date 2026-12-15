//! Chinese words ICU's CJ dictionary lacks, with costs on its scale, from
//! lists/zh-supplement.tsv (`word<TAB>cost` lines sorted by the word's UTF-8
//! bytes; internal/wordseg/zh-supplement/ writes it from jieba's dictionary).

use std::sync::OnceLock;

static DATA: &str = include_str!("../lists/zh-supplement.tsv");

/// Longest word looked up, in UTF-8 bytes: `MAX_LEN` characters of 4 bytes.
const MAX_LEN: usize = 20;

struct List {
    /// Every word with its cost, sorted by UTF-8 bytes, so the words that
    /// share a first character sit together.
    words: Vec<(&'static str, u32)>,
    /// Each first character with the end of its words in `words`, sorted by
    /// character; a character's words start where the previous one's end.
    firsts: Vec<(char, u32)>,
}

fn list() -> &'static List {
    static LIST: OnceLock<List> = OnceLock::new();
    LIST.get_or_init(|| {
        let words: Vec<(&'static str, u32)> = DATA
            .lines()
            .filter_map(|line| {
                let (word, cost) = line.split_once('\t')?;
                Some((word, cost.parse().ok()?))
            })
            .collect();
        let mut firsts: Vec<(char, u32)> = Vec::new();
        for (i, (word, _)) in words.iter().enumerate() {
            let Some(c) = word.chars().next() else { continue };
            match firsts.last_mut() {
                Some((last, end)) if *last == c => *end = i as u32 + 1,
                _ => firsts.push((c, i as u32 + 1)),
            }
        }
        List { words, firsts }
    })
}

/// Calls `found(length, cost)` for every listed word that starts `chars`,
/// shortest first, never longer than `max_len` characters.
pub(crate) fn words_at(chars: &[char], max_len: usize, mut found: impl FnMut(usize, u32)) {
    let List { words, firsts } = list();
    let Some(&first) = chars.first() else { return };
    let Ok(at) = firsts.binary_search_by_key(&first, |&(c, _)| c) else { return };
    let mut lo = if at == 0 { 0 } else { firsts[at - 1].1 as usize };
    let hi = firsts[at].1 as usize;

    let mut buf = [0u8; 4 * MAX_LEN];
    let mut len = first.encode_utf8(&mut buf).len();
    for (i, &c) in chars.iter().enumerate().take(max_len.min(MAX_LEN)).skip(1) {
        len += c.encode_utf8(&mut buf[len..]).len();
        let prefix = &buf[..len];
        lo += words[lo..hi].partition_point(|(w, _)| w.as_bytes() < prefix);
        match words.get(lo).filter(|_| lo < hi) {
            Some(&(w, cost)) if w.as_bytes() == prefix => found(i + 1, cost),
            Some(&(w, _)) if w.as_bytes().starts_with(prefix) => {}
            _ => return,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn found(text: &str) -> Vec<(usize, u32)> {
        let chars: Vec<char> = text.chars().collect();
        let mut out = Vec::new();
        words_at(&chars, MAX_LEN, |len, cost| out.push((len, cost)));
        out
    }

    #[test]
    fn finds_listed_words_shortest_first() {
        let got = found("服务器连接");
        assert_eq!(got.iter().map(|&(len, _)| len).collect::<Vec<_>>(), [3]);
        assert!(found("文件夹").iter().any(|&(len, _)| len == 3));
    }

    #[test]
    fn finds_nothing_for_unlisted_starts() {
        assert!(found("的").is_empty());
        assert!(found("").is_empty());
        assert!(found("ウィンドウ").is_empty());
    }

    #[test]
    fn every_listed_word_is_found() {
        let List { words, .. } = list();
        for &(word, cost) in words.iter().step_by(97) {
            let chars: Vec<char> = word.chars().collect();
            let mut hit = None;
            words_at(&chars, MAX_LEN, |len, c| {
                if len == chars.len() {
                    hit = Some(c);
                }
            });
            assert_eq!(hit, Some(cost), "{word}");
        }
    }
}
