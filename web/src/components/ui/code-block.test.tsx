import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import { CodeBlock } from './code-block'

describe('CodeBlock', () => {
  it('is height-capped and keeps lines as written unless asked to wrap', () => {
    render(<><CodeBlock data-testid="json">{'{"a": 1}'}</CodeBlock><CodeBlock wrap data-testid="prose">Some prose</CodeBlock></>)
    expect(screen.getByTestId('json').className).toMatch(/max-h-/)
    expect(screen.getByTestId('json').className).not.toMatch(/whitespace-pre-wrap/)
    expect(screen.getByTestId('prose').className).toMatch(/whitespace-pre-wrap/)
  })
})
