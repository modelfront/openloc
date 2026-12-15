import { describe, expect, it } from 'vitest'
import { previewJSON } from './json-preview'

describe('previewJSON', () => {
  it('ends every non-empty array with an ellipsis, at every depth', () => {
    const out = previewJSON([{ id: '1', tm_matches: [{ score: 85 }] }])
    expect(out).toBe([
      '[',
      '  {',
      '    "id": "1",',
      '    "tm_matches": [',
      '      {',
      '        "score": 85',
      '      },',
      '      …',
      '    ]',
      '  },',
      '  …',
      ']',
    ].join('\n'))
  })

  it('prints objects, scalars and empty containers like JSON.stringify', () => {
    const value = { a: 'x', b: null, c: true, d: {}, e: [] }
    expect(previewJSON(value)).toBe(JSON.stringify(value, null, 2))
  })
})
