// @vitest-environment jsdom
import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { Highlighted, matchRanges, queryWords } from '../highlight'

describe('matchRanges', () => {
  it('finds every word, ignoring case and accents', () => {
    expect(matchRanges('Açaí Bowl', ['acai'])).toEqual([[0, 4]])
    expect(matchRanges('Jan Voorbeeld', ['JAN', 'beeld'])).toEqual([[0, 3], [8, 13]])
  })

  it('merges overlapping matches and finds repeats', () => {
    expect(matchRanges('banana', ['ana'])).toEqual([[1, 4]])
    expect(matchRanges('abcd', ['abc', 'bcd'])).toEqual([[0, 4]])
  })

  it('finds nothing for no words', () => {
    expect(matchRanges('text', [])).toEqual([])
  })
})

describe('queryWords', () => {
  it('splits on spaces', () => {
    expect(queryWords('  jan  voorbeeld ')).toEqual(['jan', 'voorbeeld'])
  })
})

describe('Highlighted', () => {
  it('marks the matched parts', () => {
    const { container } = render(<Highlighted text="Crème Supplies" words={['creme']} />)
    expect(container.querySelector('mark')?.textContent).toBe('Crème')
    expect(container.textContent).toBe('Crème Supplies')
  })
})
