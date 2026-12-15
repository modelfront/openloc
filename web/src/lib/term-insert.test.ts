import { describe, it, expect, beforeAll } from 'vitest'
import { loadWordSegFromDisk } from '../test/wordseg'
import {
  findBestMatch,
  insertAtCursor,
  smartReplace,
  getTermSelection,
} from './term-insert'

beforeAll(loadWordSegFromDisk)

// The whole-word matching behind both the hover selection and click-to-insert.
describe('getTermSelection: matching', () => {
  const sel = (text: string, term: string) => getTermSelection(text, term)

  it('finds the term, case-insensitively, at its first whole-word occurrence', () => {
    expect(sel('Reset your password.', 'password')).toEqual({ start: 11, end: 19 })
    expect(sel('Reset your Password.', 'password')).toEqual({ start: 11, end: 19 })
    expect(sel('reset your passwort zurück', 'Passwort')).toEqual({ start: 11, end: 19 })
    expect(sel('password and password again', 'password')).toEqual({ start: 0, end: 8 })
  })

  it('finds nothing in empty text, or for an empty term', () => {
    expect(sel('', 'password')).toBeNull()
    expect(sel('hello', '')).toBeNull()
  })

  it('rejects a match inside a longer word', () => {
    // "ihr" inside "Ihre", "Passwort" inside "Passwortas", "pass" inside "password".
    expect(sel('Wir schätzen Ihre Geduld.', 'ihr')).toBeNull()
    expect(sel('Setzen Sie Ihr Passwortas zurück.', 'Passwort')).toBeNull()
    expect(sel('Reset your password', 'pass')).toBeNull()
  })

  it('accepts a standalone word, punctuation being a boundary', () => {
    expect(sel('Setzen Sie Ihr Passwort zurück.', 'Ihr')).toEqual({ start: 11, end: 14 })
    expect(sel('Ihr Passwort.', 'Passwort')).toEqual({ start: 4, end: 12 })
  })

  it('skips a partial match and finds a later whole one', () => {
    expect(sel('Enter password or pass code', 'pass')).toEqual({ start: 18, end: 22 })
  })

  it('finds a Japanese word where the segmenter puts its boundaries', () => {
    expect(sel('パスワードを入力してください', 'パスワード')).toEqual({ start: 0, end: 5 })
  })

  it('treats accented letters as word characters', () => {
    expect(sel('die Übersicht', 'Über')).toBeNull()
    expect(sel('Über den Berg', 'Über')).toEqual({ start: 0, end: 4 })
  })

  it('treats a hyphen as a boundary: "E-Mail" is in "E-Mail-Adresse"', () => {
    expect(sel('Ihre E-Mail-Adresse', 'E-Mail')).toEqual({ start: 5, end: 11 })
  })

  it('finds a multi-word term, at the start or the end of the text', () => {
    expect(sel('Enter your email address here', 'email address')).toEqual({ start: 11, end: 24 })
    expect(sel('password reset', 'password')).toEqual({ start: 0, end: 8 })
    expect(sel('reset password', 'password')).toEqual({ start: 6, end: 14 })
  })

  it('handles Turkish İ case-insensitively', () => {
    expect(sel('istanbul is a city', 'İstanbul')).toEqual({ start: 0, end: 8 })
  })
})

describe('findBestMatch', () => {
  it('finds exact source term match first', () => {
    // "password" is literally in the translation
    expect(findBestMatch('enter your password here', 'password', 'Passwort')).toEqual({ index: 11, length: 8 })
  })

  it('returns null when the source term is not in the translation', () => {
    expect(findBestMatch('Setzen Sie Ihr Passwort zurück.', 'password', 'Passwortas')).toBeNull()
  })

  it('returns null when nothing matches', () => {
    expect(findBestMatch('Hallo Welt', 'password', 'Kennwort')).toBeNull()
  })

  it('handles French: mot de passe → code secret', () => {
    // Source "mot de passe" not in English
    expect(findBestMatch('password reset', 'mot de passe', 'code secret')).toBeNull()
    // But in French text it matches via source
    expect(findBestMatch('Réinitialisez votre mot de passe', 'mot de passe', 'code secret')).toEqual({ index: 20, length: 12 })
  })

})

// Click-to-insert replaces the source term where it stands in the translation.
describe('smartReplace: replacing the source term', () => {
  const replace = (text: string, source: string, target: string) => smartReplace(text, source, target, { start: 0, end: 0 })

  it('replaces the term with a longer, a shorter or an empty target', () => {
    expect(replace('das Passwort', 'Passwort', 'Sicherheitspasswort').newText).toBe('das Sicherheitspasswort')
    expect(replace('das Sicherheitspasswort', 'Sicherheitspasswort', 'PW').newText).toBe('das PW')
    expect(replace('remove password here', 'password', '').newText).toBe('remove  here')
  })

  it('puts the cursor after the inserted target', () => {
    expect(replace('das Passwort', 'Passwort', 'Sicherheitspasswort').cursor).toEqual({ start: 23, end: 23 })
  })

  it('replaces only the first occurrence', () => {
    expect(replace('Passwort und Passwort', 'Passwort', 'Kennwort').newText).toBe('Kennwort und Passwort')
  })

  it('replaces a term at the start or the end', () => {
    expect(replace('Passwort zurücksetzen', 'Passwort', 'Kennwort').newText).toBe('Kennwort zurücksetzen')
    expect(replace('Geben Sie Ihr Passwort', 'Passwort', 'Kennwort').newText).toBe('Geben Sie Ihr Kennwort')
  })
})

describe('insertAtCursor', () => {
  it('inserts at beginning when cursor is at 0', () => {
    const result = insertAtCursor('world', { start: 0, end: 0 }, 'hello ')
    expect(result.newText).toBe('hello world')
    expect(result.cursor).toEqual({ start: 6, end: 6 })
  })

  it('inserts at end', () => {
    const result = insertAtCursor('hello', { start: 5, end: 5 }, ' world')
    expect(result.newText).toBe('hello world')
    expect(result.cursor).toEqual({ start: 11, end: 11 })
  })

  it('inserts in middle', () => {
    const result = insertAtCursor('hello world', { start: 5, end: 5 }, ' beautiful')
    expect(result.newText).toBe('hello beautiful world')
    expect(result.cursor).toEqual({ start: 15, end: 15 })
  })

  it('replaces selected text', () => {
    const result = insertAtCursor('hello world', { start: 6, end: 11 }, 'everyone')
    expect(result.newText).toBe('hello everyone')
    expect(result.cursor).toEqual({ start: 14, end: 14 })
  })

  it('replaces all text when everything is selected', () => {
    const result = insertAtCursor('old text', { start: 0, end: 8 }, 'new text')
    expect(result.newText).toBe('new text')
  })

  it('handles empty text with insert', () => {
    const result = insertAtCursor('', { start: 0, end: 0 }, 'Kennwort')
    expect(result.newText).toBe('Kennwort')
    expect(result.cursor).toEqual({ start: 8, end: 8 })
  })
})

describe('smartReplace', () => {
  it('replaces source term when found in text', () => {
    const result = smartReplace(
      'Setzen Sie Ihr Passwort zurück.',
      'Passwort',
      'Kennwort',
      { start: 0, end: 0 }
    )
    expect(result.newText).toBe('Setzen Sie Ihr Kennwort zurück.')
  })

  it('falls back to cursor insert when the source term is not found', () => {
    const result = smartReplace(
      'Hallo Welt',
      'password',
      'Kennwort',
      { start: 5, end: 5 }
    )
    expect(result.newText).toBe('HalloKennwort Welt')
  })

  it('replaces selection when text is manually selected', () => {
    const result = smartReplace(
      'Hallo Welt',
      'password',
      'Kennwort',
      { start: 6, end: 10 } // "Welt" selected
    )
    expect(result.newText).toBe('Hallo Kennwort')
  })

  it('prefers source term replacement over cursor position', () => {
    // Even if cursor is at a different position, find-and-replace wins
    const result = smartReplace(
      'Setzen Sie Ihr Passwort zurück.',
      'Passwort',
      'Kennwort',
      { start: 0, end: 0 } // cursor at start, but Passwort is at index 15
    )
    expect(result.newText).toBe('Setzen Sie Ihr Kennwort zurück.')
    expect(result.cursor.start).toBe(23) // after "Kennwort"
  })

  it('handles case where source term appears in different case', () => {
    const result = smartReplace(
      'geben sie ihr passwort ein',
      'Passwort',
      'Kennwort',
      { start: 0, end: 0 }
    )
    expect(result.newText).toBe('geben sie ihr Kennwort ein')
  })

  it('falls back to cursor insert at the end of the text', () => {
    const result = smartReplace(
      'Hallo Welt',
      'password',
      'Kennwort',
      { start: 10, end: 10 },
    )
    expect(result.newText).toBe('Hallo WeltKennwort')
  })

  // When a term is partially applied, click must skip the occurrence
  // that's already correct and land on the leftover, not overwrite the correct one.
  it('skips the already-correct occurrence and replaces the leftover source term', () => {
    // First "Passwort" is correct; the second occurrence is still English "password".
    const result = smartReplace(
      'Passwort eingeben, dann password erneut eingeben.',
      'password',
      'Passwort',
      { start: 0, end: 0 },
    )
    expect(result.newText).toBe('Passwort eingeben, dann Passwort erneut eingeben.')
  })

  it('does not overwrite an already-correct occurrence — falls back to cursor insert', () => {
    // Only the correct "Passwort" is findable (the other spot has a typo the tool
    // cannot locate); the source term equals the target term, so every candidate
    // is already-correct and gets skipped → insert at the caret instead.
    const result = smartReplace(
      'Passwort ok, Passwortt falsch.',
      'Passwort',
      'Passwort',
      { start: 30, end: 30 },
    )
    expect(result.newText).toBe('Passwort ok, Passwortt falsch.Passwort')
  })
})

describe('getTermSelection', () => {
  it('returns selection range for matching term', () => {
    expect(getTermSelection('Setzen Sie Ihr Passwort zurück.', 'Passwort'))
      .toEqual({ start: 15, end: 23 })
  })

  it('returns selection range case-insensitively', () => {
    expect(getTermSelection('ihr passwort', 'Passwort'))
      .toEqual({ start: 4, end: 12 })
  })

  it('returns null when term not found', () => {
    expect(getTermSelection('Hello world', 'password')).toBeNull()
  })

  it('returns selection for term at start', () => {
    expect(getTermSelection('Passwort eingeben', 'Passwort'))
      .toEqual({ start: 0, end: 8 })
  })

  it('returns selection for multi-word term', () => {
    expect(getTermSelection('Geben Sie Ihre E-Mail-Adresse ein', 'E-Mail-Adresse'))
      .toEqual({ start: 15, end: 29 })
  })

  it('handles empty text', () => {
    expect(getTermSelection('', 'password')).toBeNull()
  })

  it('returns null when the source term is not found (no prefix matching)', () => {
    // Pins: no prefix matching
    expect(getTermSelection('Setzen Sie Ihr Passwort zurück', 'password', 'Passwortas')).toBeNull()
  })

  it('works without targetTerm (backward compatible)', () => {
    expect(getTermSelection('enter password', 'password')).toEqual({ start: 6, end: 14 })
  })
})

describe('edge cases: real-world terminology scenarios', () => {
  it('same-language: replaces exact source match', () => {
    const result = smartReplace(
      'Setzen Sie Ihr Passwort zurück.',
      'Passwort',
      'Passwortas',
      { start: 31, end: 31 }
    )
    expect(result.newText).toBe('Setzen Sie Ihr Passwortas zurück.')
  })

  it('cross-language: inserts at cursor', () => {
    // Source "password" not in German text
    const result = smartReplace(
      'Setzen Sie Ihr Passwort zurück.',
      'password',
      'Passwortas',
      { start: 31, end: 31 }
    )
    // No match found — falls back to cursor insert at end
    expect(result.newText).toBe('Setzen Sie Ihr Passwort zurück.Passwortas')
  })

  it('Spanish: replaces contraseña with term base term', () => {
    const result = smartReplace(
      'Restablezca su contraseña.',
      'contraseña',
      'clave de acceso',
      { start: 0, end: 0 }
    )
    expect(result.newText).toBe('Restablezca su clave de acceso.')
  })

  it('clicking again after replacement via source — inserts at cursor (no more false prefix match)', () => {
    // After first click: "Passwortas" is now in the text, "Passwort" (source) no longer present
    // Second click: "password" not found → falls back to cursor insert
    const result = smartReplace(
      'Setzen Sie Ihr Passwortas zurück.',
      'password',
      'Passwortas',
      { start: 25, end: 25 }
    )
    // Pins: no prefix matching, so this falls back to the cursor
    expect(result.newText).toBe('Setzen Sie Ihr PasswortasPasswortas zurück.')
  })

  it('never replaces part of a longer word: "pass" in "password"', () => {
    const result = smartReplace('Reset your password', 'pass', 'Pass', { start: 19, end: 19 })
    expect(result.newText).toBe('Reset your passwordPass')
  })

  it('multiple term base terms in one segment: sequential replacement', () => {
    const text = 'Enter your email address and password'
    const first = smartReplace(text, 'email address', 'E-Mail-Adresse', { start: 0, end: 0 })
    expect(first.newText).toBe('Enter your E-Mail-Adresse and password')
    const second = smartReplace(first.newText, 'password', 'Passwort', first.cursor)
    expect(second.newText).toBe('Enter your E-Mail-Adresse and Passwort')
  })

  it('replaces with selection when text is manually selected', () => {
    const result = smartReplace(
      'Setzen Sie Ihr Passwort zurück.',
      'password',
      'Passwortas',
      { start: 15, end: 23 } // "Passwort" manually selected
    )
    expect(result.newText).toBe('Setzen Sie Ihr Passwortas zurück.')
  })

  it('unicode text: handles accented characters', () => {
    const result = smartReplace('Réinitialisez votre mot de passe', 'mot de passe', 'code secret', { start: 0, end: 0 })
    expect(result.newText).toBe('Réinitialisez votre code secret')
  })

  it('CJK text: handles Japanese/Chinese characters', () => {
    const result = smartReplace('パスワードを入力してください', 'パスワード', '暗証番号', { start: 0, end: 0 })
    expect(result.newText).toBe('暗証番号を入力してください')
  })
})

describe('length-changing case folding', () => {
  // NFKD expands a Hangul syllable to 2-3 jamo and "…" to "...": the match must
  // still point at the term in the original text.
  it('finds a term after Hangul text', () => {
    expect(getTermSelection('한국어 password', 'password')).toEqual({ start: 4, end: 12 })
  })

  it('replaces a Hangul term after Hangul text', () => {
    expect(smartReplace('안녕 비밀번호를 입력', '비밀번호', '암호', { start: 0, end: 0 }).newText).toBe('안녕 암호를 입력')
  })

  it('finds a term after an ellipsis', () => {
    const text = 'Wait… reset your password'
    const m = getTermSelection(text, 'password')!
    expect(text.slice(m.start, m.end)).toBe('password')
  })

  it('covers a decomposed accent that ends the match', () => {
    const text = 'un café noir'
    const m = getTermSelection(text, 'café')!
    expect(text.slice(m.start, m.end)).toBe('café')
  })

  it('does not match part of one expanded character', () => {
    expect(getTermSelection('½ cup', '1')).toBeNull()
  })

  it('smartReplace overwrites the term, not its neighbours, after Hangul', () => {
    expect(smartReplace('서버 server 설정', 'server', '서버', { start: 0, end: 0 }).newText).toBe('서버 서버 설정')
  })
})

// Click-to-insert finds the source term by the same fold and word boundaries
// as the underlines and the ✓.
describe('whole words in every script', () => {
  it('does not replace 窓 inside 窓口, but the word 窓 after it', () => {
    const result = smartReplace('窓口に行く。窓を開ける', '窓', 'ウィンドウ', { start: 0, end: 0 })
    expect(result.newText).toBe('窓口に行く。ウィンドウを開ける')
  })

  it('selects a Thai word, not the same letters inside a longer word', () => {
    expect(getTermSelection('ฉันนั่งรถไฟไปเชียงใหม่', 'รถ')).toBeNull()
    expect(getTermSelection('ฉันนั่งรถไปเชียงใหม่', 'รถ')).toEqual({ start: 7, end: 9 })
  })

  it('is strict for Arabic, Hebrew, Armenian and Hindi too', () => {
    // A word inside a longer word: the article ال, the prefix ה, the article ը,
    // and मल inside कमल.
    expect(getTermSelection('هذا الكتاب جديد', 'كتاب')).toBeNull()
    expect(getTermSelection('קראתי את הספר', 'ספר')).toBeNull()
    expect(getTermSelection('Կարդացի գիրքը', 'գիրք')).toBeNull()
    expect(getTermSelection('यह कमल है', 'मल')).toBeNull()
    // The same words standing alone are found.
    expect(getTermSelection('هذا كتاب جديد', 'كتاب')).toEqual({ start: 4, end: 8 })
    expect(getTermSelection('יש ספר', 'ספר')).toEqual({ start: 3, end: 6 })
  })

  it('is strict after and before a Hindi vowel sign', () => {
    // ि ends the syllable कि right before ताब, and ें follows किताब: both are
    // marks, so neither is a word edge.
    expect(getTermSelection('यह किताब है', 'ताब')).toBeNull()
    expect(getTermSelection('ये किताबें हैं', 'किताब')).toBeNull()
    expect(smartReplace('यह किताब है', 'ताब', 'X', { start: 11, end: 11 }).newText).toBe('यह किताब हैX')
    expect(getTermSelection('यह किताब है', 'किताब')).toEqual({ start: 3, end: 8 })
  })

  it('folds width and keeps marks, like the underlines', () => {
    expect(getTermSelection('ｳｨﾝﾄﾞｳを閉じる', 'ウィンドウ')).toEqual({ start: 0, end: 6 })
    expect(getTermSelection('Das ist schön.', 'schon')).toBeNull()
    // ガラス is not カラス.
    expect(getTermSelection('ガラスを割る', 'カラス')).toBeNull()
  })
})
