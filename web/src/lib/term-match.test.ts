import { describe, it, expect, beforeAll } from 'vitest'
import { countWordOccurrences, termMatchState, conceptMatchState } from './term-match'
import { loadWordSegFromDisk } from '../test/wordseg'

beforeAll(loadWordSegFromDisk)

// These cases mirror internal/qa/checker_test.go so the client-side live
// underline agrees with the server-side QA verdict.

describe('countWordOccurrences', () => {
  it('counts whole-word occurrences case-insensitively', () => {
    expect(countWordOccurrences('The table and the TABLE.', 'table')).toBe(2)
  })

  it('does not match a sub-word (word boundary)', () => {
    // "Tabelle" must NOT be found inside the compound "Tabellerkennung".
    expect(countWordOccurrences('Die Tabellerkennung.', 'Tabelle')).toBe(0)
  })

  it('does not match a source sub-word either', () => {
    // "cat" only appears inside "category".
    expect(countWordOccurrences('Choose a category.', 'cat')).toBe(0)
  })

  it('returns 0 for an empty needle', () => {
    expect(countWordOccurrences('anything', '')).toBe(0)
  })

  it('matches flush against string edges', () => {
    expect(countWordOccurrences('table', 'table')).toBe(1)
  })

  it('does not count an apostrophe-glued fragment as a whole word', () => {
    // "company's" tokenizes to a bare "s", but it is a possessive fragment.
    expect(countWordOccurrences("a company's quality", 's')).toBe(0)
    // Contraction fragment likewise.
    expect(countWordOccurrences("I don't know", 'don')).toBe(0)
    // A genuine standalone unit symbol still counts.
    expect(countWordOccurrences('wait 5 s now', 's')).toBe(1)
  })
})

describe('termMatchState', () => {
  it('satisfied when target count >= source count', () => {
    expect(termMatchState('The table and the table.', 'Die Tabelle und die Tabelle.', 'table', 'Tabelle')).toBe('satisfied')
  })

  it('missing when target has fewer occurrences than source (undercount)', () => {
    const src = 'The provided table identifier is invalid. Please provide a valid table WID.'
    const tgt = 'Die angegebene Tabelle ist ungültig. Bitte geben Sie eine gültige Tabell-WID an.'
    expect(termMatchState(src, tgt, 'table', 'Tabelle')).toBe('missing')
  })

  it('missing when the target term is only a sub-word', () => {
    expect(termMatchState('The table.', 'Die Tabellerkennung.', 'table', 'Tabelle')).toBe('missing')
  })

  it('absent when the source term is only a sub-word (loose DB pre-filter)', () => {
    expect(termMatchState('Choose a category.', 'Wählen Sie eine Kategorie.', 'cat', 'Katze')).toBe('absent')
  })
})

// Mirrors internal/qa/checker_test.go's concept cases — must stay in lockstep.
describe('conceptMatchState (OR-within-concept)', () => {
  it('satisfied when ANY approved synonym is used', () => {
    expect(conceptMatchState('Reset your password', 'Setzen Sie Ihr Passwort zurück', ['password'], ['Passwort', 'Kennwort'])).toBe('satisfied')
  })

  it('missing when no approved synonym is present', () => {
    expect(conceptMatchState('Reset your password', 'Setzen Sie Ihr Schlüssel zurück', ['password'], ['Passwort', 'Kennwort'])).toBe('missing')
  })

  it('sums approved-synonym occurrences (2 source covered by one of each)', () => {
    const src = 'Enter your password, then confirm the password.'
    const tgt = 'Geben Sie Ihr Passwort ein, bestätigen Sie dann das Kennwort.'
    expect(conceptMatchState(src, tgt, ['password'], ['Passwort', 'Kennwort'])).toBe('satisfied')
  })

  it('uses the MAX over source synonyms to set the bar', () => {
    expect(conceptMatchState('The grid layout.', 'Das Layout.', ['table', 'grid'], ['Tabelle'])).toBe('missing')
    expect(conceptMatchState('The grid layout.', 'Das Tabelle-Layout.', ['table', 'grid'], ['Tabelle'])).toBe('satisfied')
  })

  it('absent when no source synonym occurs as a whole word', () => {
    expect(conceptMatchState('Choose a category.', 'Wählen Sie eine Kategorie.', ['cat'], ['Katze'])).toBe('absent')
  })
})

// Scripts written without spaces: the dictionary segmenter decides the word
// boundaries next to their letters, today's character rule everywhere else.
describe('text without spaces between words', () => {
  const JA_SRC = 'Click here to open a new window'
  const JA_TGT = 'ここをクリックして新しいウィンドウを開く'

  it('finds a Japanese term between other words (en→ja)', () => {
    expect(countWordOccurrences(JA_TGT, 'ウィンドウ')).toBe(1)
    expect(termMatchState(JA_SRC, JA_TGT, 'window', 'ウィンドウ')).toBe('satisfied')
  })

  it('finds the term in a ja source (ja→en)', () => {
    expect(termMatchState(JA_TGT, 'Click here to open a new window', 'ウィンドウ', 'window')).toBe('satisfied')
    expect(termMatchState(JA_TGT, 'Click here to open a new pane', 'ウィンドウ', 'window')).toBe('missing')
  })

  it('does not find a kanji inside a longer word', () => {
    expect(countWordOccurrences('窓口に行く', '窓')).toBe(0)
    expect(termMatchState('Open the window', '窓口に行く', 'window', '窓')).toBe('missing')
  })

  it('does not find a katakana word inside a compound', () => {
    expect(countWordOccurrences('ウィンドウサイズを変更', 'ウィンドウ')).toBe(0)
  })

  it('finds a term that spans two words, and each of its words', () => {
    expect(countWordOccurrences('機械翻訳エンジン', '機械翻訳')).toBe(1)
    expect(countWordOccurrences('機械翻訳エンジン', '翻訳')).toBe(1)
  })

  it('finds a Latin term glued to Japanese', () => {
    expect(countWordOccurrences('Windowsを開く', 'Windows')).toBe(1)
    expect(countWordOccurrences('JavaScriptを有効にする', 'Java')).toBe(0)
  })

  it('folds width: half-width katakana and full-width Latin', () => {
    expect(countWordOccurrences('ｳｨﾝﾄﾞｳを閉じる', 'ウィンドウ')).toBe(1)
    expect(countWordOccurrences('Ｗｉｎｄｏｗｓを再起動する', 'Windows')).toBe(1)
  })

  it('keeps voiced marks: ガラス is not カラス', () => {
    expect(countWordOccurrences('ガラスを割る', 'カラス')).toBe(0)
  })

  it('works for Chinese', () => {
    expect(termMatchState('Call the API to get user data.', '调用API获取用户数据。', 'user', '用户')).toBe('satisfied')
    expect(countWordOccurrences('请点击这里打开新窗口。', '窗')).toBe(0)
  })

  it('works for Thai', () => {
    expect(countWordOccurrences('เปิดคอมพิวเตอร์ของคุณ', 'คอมพิวเตอร์')).toBe(1)
    expect(countWordOccurrences('ฉันนั่งรถไฟไปเชียงใหม่', 'รถ')).toBe(0)
  })

  it('lets Korean particles follow a term, but not letters precede it', () => {
    expect(termMatchState('Open the window', '윈도우를 여세요', 'window', '윈도우')).toBe('satisfied')
    expect(countWordOccurrences('Windows를 설치하세요', 'Windows')).toBe(1)
    expect(countWordOccurrences('새윈도우를 여세요', '윈도우')).toBe(0)
  })

  it('sums concept synonyms in Japanese', () => {
    expect(conceptMatchState(JA_SRC, JA_TGT, ['window'], ['窓', 'ウィンドウ'])).toBe('satisfied')
    expect(conceptMatchState(JA_SRC, '窓口に行く', ['window'], ['窓', 'ウィンドウ'])).toBe('missing')
  })
})
