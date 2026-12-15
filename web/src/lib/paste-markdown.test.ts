import { describe, expect, it } from 'vitest'
import { htmlToMarkdown, pastedMarkdown } from './paste-markdown'

const clipboard = (data: Record<string, string>) =>
  ({ getData: (type: string) => data[type] ?? '' }) as unknown as DataTransfer

describe('htmlToMarkdown', () => {
  it('keeps headings, bold, inline code, lists, tables, code blocks and strikethrough', () => {
    const md = htmlToMarkdown(
      '<h2>Steps</h2><p><strong>Bold</strong> and <em>soft</em> and <code>x_y</code></p>'
      + '<ul><li>one</li><li>two</li></ul><ol><li>first</li></ol>'
      + '<table><thead><tr><th>A</th><th>B</th></tr></thead><tbody><tr><td>1</td><td>2</td></tr></tbody></table>'
      + '<pre><code class="language-go">fmt.Println()</code></pre><p><del>gone</del> <a href="https://example.com">link</a></p>',
    )
    expect(md).toBe([
      '## Steps',
      '',
      '**Bold** and _soft_ and `x_y`',
      '',
      '- one',
      '- two',
      '',
      '1. first',
      '',
      '| A   | B   |',
      '| --- | --- |',
      '| 1   | 2   |',
      '',
      '```go',
      'fmt.Println()',
      '```',
      '',
      '~~gone~~ [link](https://example.com)',
    ].join('\n'))
  })

  it('indents a nested list under its item', () => {
    expect(htmlToMarkdown('<ol start="3"><li>three<ul><li>sub</li></ul></li><li>four</li></ol>'))
      .toBe('3. three\n   - sub\n4. four')
  })

  it('fences a code block that has no <code> inside, without escaping it', () => {
    expect(htmlToMarkdown('<p>Run:</p><pre>a_b * c\n  indented</pre>')).toBe('Run:\n\n```\na_b * c\n  indented\n```')
  })

  it('fences only the code of a chat code block, not its label or copy button', () => {
    expect(htmlToMarkdown('<pre><div><div>python</div><button>Copy code</button><code>print(1)</code></div></pre>'))
      .toBe('```\nprint(1)\n```')
  })

  it('fences a whole <pre> that holds text around its code, or several codes', () => {
    expect(htmlToMarkdown('<pre>$ <code>ls</code>\nfile1</pre>')).toBe('```\n$ ls\nfile1\n```')
    expect(htmlToMarkdown('<pre><div><code>a</code></div>\n<div><code>b</code></div></pre>')).toBe('```\na\nb\n```')
  })

  it('keeps an image as its alt text, never as a data: address', () => {
    expect(htmlToMarkdown('<p>See <img alt="chart" src="data:image/png;base64,AAAA"> here</p>')).toBe('See chart here')
  })
})

describe('pastedMarkdown', () => {
  it('turns formatted text into Markdown', () => {
    expect(pastedMarkdown(clipboard({ 'text/html': '<p>A <strong>b</strong></p>', 'text/plain': 'A b' }))).toBe('A **b**')
  })

  it('keeps the bold and italics of a Google Docs paste, without making all of it bold', () => {
    const html = '<meta charset="utf-8"><b style="font-weight:normal;" id="docs-internal-guid-1"><p dir="ltr">'
      + '<span style="font-size:11pt;font-weight:400;">Plain </span><span style="font-size:11pt;font-weight:700;">bold</span>'
      + '<span style="font-weight:400;"> and </span><span style="font-weight:400;font-style:italic;">soft</span></p></b>'
    expect(pastedMarkdown(clipboard({ 'text/html': html }))).toBe('Plain **bold** and _soft_')
  })

  it('leaves an unformatted Google Docs paste alone', () => {
    const html = '<b style="font-weight:normal;" id="docs-internal-guid-1"><p><span style="font-weight:400;">file_name * 2</span></p></b>'
    expect(pastedMarkdown(clipboard({ 'text/html': html }))).toBeNull()
  })

  it('leaves plain text alone, even when it comes with styled HTML', () => {
    // An editor copies code as styled spans: converting would escape `*` and `_`.
    expect(pastedMarkdown(clipboard({ 'text/html': '<div><span style="color:red">a_b * c</span></div>', 'text/plain': 'a_b * c' }))).toBeNull()
    expect(pastedMarkdown(clipboard({ 'text/plain': '**already markdown**' }))).toBeNull()
    // An editor theme shows comments in italics.
    const editor = '<div><div><span style="color:#6a9955;font-style: italic;">// note</span></div><div><span style="color:#d4d4d4;">a_b * c</span></div></div>'
    expect(pastedMarkdown(clipboard({ 'text/html': editor, 'text/plain': '// note\na_b * c' }))).toBeNull()
    // Bold marked only by a style counts in a Google Docs copy alone.
    expect(pastedMarkdown(clipboard({ 'text/html': '<p><span style="font-weight:bold">Important</span> note</p>' }))).toBeNull()
  })
})
