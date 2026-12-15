import { describe, it, expect } from 'vitest'
import { findTermSuggestions, suggestableTerms, type TermCandidate } from './term-suggest'
import type { TermLookupResult } from '../api/terminology'

const term = (over: Partial<TermLookupResult> = {}): TermLookupResult => ({
  id: 1, concept_id: 1, source_term: 'customer account', target_term: 'Kundenkonto', mt_translation: '',
  status: 'approved', notes: '', domain: '', term_base_id: 1,
  term_base_name: 'tb', priority: 0, ...over,
})

const cand = (target: string, source = 'src'): TermCandidate => ({ target, source })

/** What the popup offers for the text before the caret, as `insert/length`. */
const offered = (before: string, candidates: TermCandidate[], after = '') =>
  findTermSuggestions(before, after, candidates).map(o => `${o.insert}/${o.length}`)

describe('suggestableTerms', () => {
  it('offers the approved targets of the terms the source holds, in source order', () => {
    const terms = [
      term(),
      term({ id: 2, concept_id: 2, source_term: 'password', target_term: 'Passwort' }),
      term({ id: 3, concept_id: 3, source_term: 'invoice', target_term: 'Rechnung' }),
    ]
    expect(suggestableTerms(terms, 'Enter the password of your customer account.').map(c => c.target))
      .toEqual(['Passwort', 'Kundenkonto'])
  })

  it('never offers a forbidden or pending term, but offers every approved synonym', () => {
    const terms = [
      term({ id: 1, status: 'forbidden', target_term: 'Kundenaccount' }),
      term({ id: 2, status: 'pending', target_term: 'Kundenprofil' }),
      term({ id: 3, target_term: 'Kundenkonto' }),
      term({ id: 4, target_term: 'Benutzerkonto' }),
    ]
    expect(suggestableTerms(terms, 'Open your customer account').map(c => c.target))
      .toEqual(['Kundenkonto', 'Benutzerkonto'])
  })

  it('never offers a term of another domain, as underlines and F8 skip it', () => {
    const terms = [
      term({ id: 1, concept_id: 1, target_term: 'Kundenkonto', preferred: true }),
      term({ id: 2, concept_id: 2, target_term: 'Mandantenkonto', domain: 'Legal', off_domain: true }),
    ]
    expect(suggestableTerms(terms, 'Open your customer account').map(c => c.target)).toEqual(['Kundenkonto'])
  })

  it('skips a term found only inside a longer word, as the underlines do', () => {
    const terms = [term({ source_term: 'count', target_term: 'Anzahl' })]
    expect(suggestableTerms(terms, 'Open your account')).toEqual([])
  })

  it('lists a target term once when two term bases share it', () => {
    const terms = [term({ id: 1, term_base_id: 1 }), term({ id: 2, term_base_id: 2, target_term: 'kundenkonto' })]
    expect(suggestableTerms(terms, 'customer account')).toEqual([{ target: 'Kundenkonto', source: 'customer account' }])
  })
})

describe('findTermSuggestions', () => {
  const terms = [cand('Kundenkonto'), cand('Kundendienst'), cand('Passwort')]

  it('completes the start of a word from two typed letters', () => {
    expect(offered('Öffnen Sie Ihr P', terms)).toEqual([])
    expect(offered('Öffnen Sie Ihr Pa', terms)).toEqual(['Passwort/2'])
  })

  it('lists every term the typed part starts', () => {
    expect(offered('Ihr Kunden', terms)).toEqual(['Kundenkonto/6', 'Kundendienst/6'])
    expect(offered('Ihr Kundenk', terms)).toEqual(['Kundenkonto/7'])
  })

  it('matches case-insensitively and keeps the term base casing', () => {
    expect(offered('ihr kun', terms)).toEqual(['Kundenkonto/3', 'Kundendienst/3'])
  })

  it('only completes the start of a word', () => {
    expect(offered('Ihr Abpa', terms)).toEqual([])
  })

  it('offers nothing while the caret is inside a word', () => {
    expect(offered('Ihr Pa', terms, 'sswort')).toEqual([])
    expect(offered('Ihr Pa', terms, ' und')).toEqual(['Passwort/2'])
  })

  it('offers nothing once the term is typed in full', () => {
    expect(offered('Ihr Passwort', terms)).toEqual([])
  })

  it('completes a multi-word term across the space, longest typed part first', () => {
    const multi = [cand('compte client'), cand('client')]
    expect(offered('Ouvrez votre compte cl', multi)).toEqual(['compte client/9', 'client/2'])
    expect(offered('le cl', multi)).toEqual(['client/2'])
  })

  it('treats a no-break space as a space', () => {
    expect(offered('votre compte\u00a0cl', [cand('compte client')])).toEqual(['compte client/9'])
  })

  it('capitalizes a lowercase term when the word was started with a capital', () => {
    expect(offered('Com', [cand('compte client')])).toEqual(['Compte client/3'])
    expect(offered('Ihr kun', [cand('Kundenkonto')])).toEqual(['Kundenkonto/3'])
  })

  it('counts the replaced length in typed characters, even for a letter that lowercases to two', () => {
    // "İ" lowercases to "i" plus a combining dot: two characters for one typed.
    expect(offered('Git İs', [cand('İstanbul')])).toEqual(['İstanbul/2'])
    expect(offered('İzmir ve İs', [cand('İstanbul')])).toEqual(['İstanbul/2'])
  })

  it('completes mid-sentence in scripts written without spaces', () => {
    expect(offered('请打开您的客户', [cand('客户账户')])).toEqual(['客户账户/2'])
    expect(offered('アカウントのパス', [cand('パスワード')])).toEqual(['パスワード/2'])
    expect(offered('กรุณาเปิดบัญ', [cand('บัญชีลูกค้า')])).toEqual(['บัญชีลูกค้า/3'])
    // A Latin term written right after Chinese or Japanese text.
    expect(offered('打开iPh', [cand('iPhone')])).toEqual(['iPhone/3'])
    expect(offered('このWi-F', [cand('Wi-Fi')])).toEqual(['Wi-Fi/4'])
    // The long-vowel mark "ー" is Japanese too, though its script is Common.
    expect(offered('ユーザーiPh', [cand('iPhone')])).toEqual(['iPhone/3'])
    // Typing before more of the same script still completes.
    expect(offered('您的客户', [cand('客户账户')], '的')).toEqual(['客户账户/2'])
  })

  it('offers nothing when the text after the caret already finishes the term', () => {
    expect(offered('请打开客户', [cand('客户账户')], '账户设置')).toEqual([])
    expect(offered('Open your customer', [cand('customer account')], ' account now')).toEqual([])
    // Text after the caret that does not finish it leaves the offer.
    expect(offered('请打开客户', [cand('客户账户')], '的设置')).toEqual(['客户账户/2'])
  })

  it('matches a Turkish capital at a sentence start and keeps it', () => {
    expect(offered('İş', [cand('işlem')])).toEqual(['İşlem/2'])
    expect(offered('Iş', [cand('ışık')])).toEqual(['Işık/2'])
  })

  it('still needs a word start after the modifier apostrophe "ʼ", which Thai shares with Latin and Cyrillic', () => {
    expect(offered('компʼют', [cand('ютер')])).toEqual([])
  })

  it('still needs a word start in Korean, which puts spaces between words', () => {
    expect(offered('고객계', [cand('계정')])).toEqual([])
    expect(offered('고객 계정', [cand('계정 설정')])).toEqual(['계정 설정/2'])
  })

  it('stops at a tag: a tag is not part of a word', () => {
    expect(offered('Ihr ￼Pa', terms)).toEqual(['Passwort/2'])
    expect(offered('Ihr Pa￼s', terms)).toEqual([])
  })
})
