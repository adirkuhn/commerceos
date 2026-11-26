// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { creditNote, invoice, issued } from './fixtures'
import { StatusBadge } from '../StatusBadge'

describe('StatusBadge', () => {
  it.each([
    ['Draft', invoice()],
    ['Open', issued()],
    ['Overdue', { ...issued(), settlement: { credited_minor: 0, paid_minor: 0, balance_minor: 2725, state: 'overdue' as const } }],
    ['Paid', { ...issued(), settlement: { credited_minor: 0, paid_minor: 2725, balance_minor: 0, state: 'paid' as const } }],
    ['Refund due', { ...issued(), settlement: { credited_minor: -2725, paid_minor: 2725, balance_minor: -2725, state: 'refund_due' as const } }],
    ['Credit note', creditNote()],
    ['Draft credit note', { ...creditNote(), status: 'draft' as const, number: '' }],
  ])('says %s', (text, inv) => {
    render(<StatusBadge invoice={inv} />)
    expect(screen.getByText(text)).toBeInTheDocument()
  })
})
