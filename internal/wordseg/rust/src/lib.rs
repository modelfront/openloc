//! Word boundaries for text written without spaces (Chinese, Japanese, Thai,
//! Lao, Khmer, Burmese), built as a WebAssembly module with no imports so
//! that Go (wazero) and the browser load the same bytes with no glue code.
//!
//! ICU4X's dictionary word segmenter gives the boundaries; inside each
//! Chinese/Japanese run they come from the lowest-cost split over the same
//! dictionary instead (`cj`).
//!
//! The host owns the memory traffic: it gets a buffer from `wordseg_alloc`,
//! writes the text into it, calls `wordseg_utf8` or `wordseg_utf16` with a
//! pointer to room for `len + 1` u32 values, and reads the boundaries back.
//! A boundary is an offset in the input's own units (bytes for UTF-8, code
//! units for UTF-16); 0 and `len` are always boundaries, except that empty
//! text has only 0. Both encodings give the same boundaries for the same
//! text.

mod cj;
mod zh_supplement;

use std::alloc::{Layout, alloc, dealloc};

use icu_segmenter::WordSegmenter;
use icu_segmenter::options::WordBreakInvariantOptions;

/// Alignment of every buffer, enough for the u32 boundary output.
const ALIGN: usize = 8;

/// Returns a buffer of `size` bytes, or null when `size` is 0 or memory runs out.
#[unsafe(no_mangle)]
pub extern "C" fn wordseg_alloc(size: u32) -> *mut u8 {
    match Layout::from_size_align(size as usize, ALIGN) {
        Ok(layout) if layout.size() > 0 => unsafe { alloc(layout) },
        _ => core::ptr::null_mut(),
    }
}

/// Frees a buffer from `wordseg_alloc`; `size` is the size it was asked for.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn wordseg_free(ptr: *mut u8, size: u32) {
    if ptr.is_null() {
        return;
    }
    if let Ok(layout) = Layout::from_size_align(size as usize, ALIGN) {
        unsafe { dealloc(ptr, layout) }
    }
}

/// Writes the word boundaries of `len` bytes of UTF-8 at `text` to `out` as
/// byte offsets and returns how many it wrote. Ill-formed bytes count as
/// U+FFFD. `out` must have room for `len + 1` values.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn wordseg_utf8(text: *const u8, len: u32, out: *mut u32) -> u32 {
    let input = unsafe { input_slice(text, len) };
    let icu: Vec<usize> = segmenter().segment_utf8(input).collect();
    let bounds = cj::refine(&icu, &utf8_chars(input), input.len(), &cj::Dictionary::load());
    unsafe { write_all(&bounds, out, len) }
}

/// Writes the word boundaries of `len` UTF-16 code units at `text` to `out`
/// as code-unit offsets and returns how many it wrote. Unpaired surrogates
/// count as U+FFFD. `out` must have room for `len + 1` values.
#[unsafe(no_mangle)]
pub unsafe extern "C" fn wordseg_utf16(text: *const u16, len: u32, out: *mut u32) -> u32 {
    let input = unsafe { input_slice(text, len) };
    let icu: Vec<usize> = segmenter().segment_utf16(input).collect();
    let bounds = cj::refine(&icu, &utf16_chars(input), input.len(), &cj::Dictionary::load());
    unsafe { write_all(&bounds, out, len) }
}

fn segmenter() -> icu_segmenter::WordSegmenterBorrowed<'static> {
    WordSegmenter::new_dictionary(WordBreakInvariantOptions::default())
}

/// The characters of UTF-8 bytes with their byte offsets.
fn utf8_chars(input: &[u8]) -> Vec<(usize, char)> {
    let mut chars = Vec::with_capacity(input.len() / 2);
    let mut at = 0;
    for chunk in input.utf8_chunks() {
        chars.extend(chunk.valid().char_indices().map(|(i, c)| (at + i, c)));
        at += chunk.valid().len();
        if !chunk.invalid().is_empty() {
            chars.push((at, char::REPLACEMENT_CHARACTER));
            at += chunk.invalid().len();
        }
    }
    chars
}

/// The characters of UTF-16 code units with their code-unit offsets.
fn utf16_chars(input: &[u16]) -> Vec<(usize, char)> {
    let mut chars = Vec::with_capacity(input.len());
    let mut at = 0;
    for c in char::decode_utf16(input.iter().copied()) {
        let c = c.unwrap_or(char::REPLACEMENT_CHARACTER);
        chars.push((at, c));
        at += if (c as u32) > 0xFFFF { 2 } else { 1 };
    }
    chars
}

unsafe fn input_slice<'a, T>(ptr: *const T, len: u32) -> &'a [T] {
    if len == 0 || ptr.is_null() {
        return &[];
    }
    unsafe { core::slice::from_raw_parts(ptr, len as usize) }
}

/// Copies the boundaries to `out`, never more than `len + 1` of them.
unsafe fn write_all(bounds: &[usize], out: *mut u32, len: u32) -> u32 {
    let n = bounds.len().min(len as usize + 1);
    for (i, &b) in bounds[..n].iter().enumerate() {
        unsafe { out.add(i).write(b as u32) };
    }
    n as u32
}

#[cfg(test)]
mod tests {
    use super::*;

    fn boundaries_utf8(text: &str) -> Vec<usize> {
        let mut out = vec![0u32; text.len() + 1];
        let n = unsafe { wordseg_utf8(text.as_ptr(), text.len() as u32, out.as_mut_ptr()) };
        out[..n as usize].iter().map(|&b| b as usize).collect()
    }

    /// UTF-16 boundaries converted to byte offsets.
    fn boundaries_utf16_as_bytes(text: &str) -> Vec<usize> {
        let units: Vec<u16> = text.encode_utf16().collect();
        let mut out = vec![0u32; units.len() + 1];
        let n = unsafe { wordseg_utf16(units.as_ptr(), units.len() as u32, out.as_mut_ptr()) };
        let byte_at: Vec<usize> = {
            let mut map = vec![0; units.len() + 1];
            let (mut u, mut b) = (0, 0);
            for c in text.chars() {
                map[u] = b;
                u += c.len_utf16();
                b += c.len_utf8();
            }
            map[u] = b;
            map
        };
        out[..n as usize].iter().map(|&u| byte_at[u as usize]).collect()
    }

    fn pieces(text: &str) -> Vec<&str> {
        boundaries_utf8(text).windows(2).map(|w| &text[w[0]..w[1]]).collect()
    }

    #[test]
    fn cj_runs_use_the_lowest_cost_split() {
        assert_eq!(pieces("他们在研究生命起源。"), ["他们", "在", "研究", "生命", "起源", "。"]);
    }

    #[test]
    fn katakana_and_thai_keep_icu4x_boundaries() {
        assert_eq!(pieces("ウィンドウサイズを変更"), ["ウィンドウサイズ", "を", "変更"]);
        assert_eq!(pieces("ฉันนั่งรถไฟ"), ["ฉัน", "นั่ง", "รถไฟ"]);
    }

    #[test]
    fn edges_and_empty_text() {
        assert_eq!(boundaries_utf8(""), [0]);
        assert_eq!(boundaries_utf8("a"), [0, 1]);
        let bad = [b'a', 0xFF, 0xE7, 0xAA, 0x93, 0xE5, 0x8F, 0xA3]; // a, ill-formed byte, 窓口
        let mut out = vec![0u32; bad.len() + 1];
        let n = unsafe { wordseg_utf8(bad.as_ptr(), bad.len() as u32, out.as_mut_ptr()) };
        assert_eq!(out[n as usize - 1], bad.len() as u32);
    }

    #[test]
    fn utf8_and_utf16_agree() {
        for text in [
            "𠮷野家で😀を食べた後、Ｗｉｎｄｏｗｓ１１のＰＣで写真を見た。",
            "用户可以在项目设置中选择默认的机器翻译引擎。",
            "Node.jsとnpmをインストールしてから実行してください。",
            "𠮷𠮷野家",
            "葛󠄀城市",
        ] {
            assert_eq!(boundaries_utf8(text), boundaries_utf16_as_bytes(text), "{text}");
        }
    }
}
