import { describe, expect, it } from 'vitest'
import { draftFrom, emptyLine, isEmpty, toInput, totals, yearOf, type DraftLine } from '../lines'

const line = (account: string, debit = '', credit = '', description = ''): DraftLine => ({ ...emptyLine(), account, debit, credit, description })

describe('totals', () => {
  it('adds debits and credits and gives the difference', () => {
    expect(totals([line('a', '121,00'), line('b', '', '100'), line('c', '', '21')])).toEqual({ debit: 12100, credit: 12100, difference: 0 })
    expect(totals([line('a', '10'), line('b', '', '9.5')])).toEqual({ debit: 1000, credit: 950, difference: 50 })
  })

  it('counts what does not read as zero', () => {
    expect(totals([line('a', 'abc'), line('b', '', '5')])).toEqual({ debit: 0, credit: 500, difference: -500 })
  })
})

describe('toInput', () => {
  it('turns balanced lines into input and skips blank rows', () => {
    expect(toInput([line('a', '121', '', ' till '), line('b', '', '100'), line('c', '', '21'), emptyLine()])).toEqual({
      lines: [
        { ledger_account_id: 'a', debit_minor: 12100, credit_minor: 0, description: 'till' },
        { ledger_account_id: 'b', debit_minor: 0, credit_minor: 10000, description: '' },
        { ledger_account_id: 'c', debit_minor: 0, credit_minor: 2100, description: '' },
      ],
    })
  })

  it('names the first problem', () => {
    expect(toInput([line('a', '1', '1'), line('b', '', '1')])).toEqual({ problem: 'bothSides' })
    expect(toInput([line('a', '-1'), line('b', '', '1')])).toEqual({ problem: 'amount' })
    expect(toInput([line('a'), line('b', '', '1')])).toEqual({ problem: 'amount' })
    expect(toInput([line('', '1'), line('b', '', '1')])).toEqual({ problem: 'account' })
    expect(toInput([line('a', '1')])).toEqual({ problem: 'tooFew' })
    expect(toInput([line('a', '2'), line('b', '', '1')])).toEqual({ problem: 'unbalanced' })
  })
})

describe('draftFrom', () => {
  it('starts editing from posted lines', () => {
    const d = draftFrom([
      { id: 'l1', position: 0, ledger_account_id: 'a', debit_minor: 1250, credit_minor: 0, description: 'x' },
      { id: 'l2', position: 1, ledger_account_id: 'b', debit_minor: 0, credit_minor: 1250, description: '' },
    ])
    expect(d.map(l => [l.account, l.debit, l.credit, l.description])).toEqual([['a', '12.50', '', 'x'], ['b', '', '12.50', '']])
    expect(new Set(d.map(l => l.key)).size).toBe(2)
  })
})

describe('helpers', () => {
  it('isEmpty and yearOf', () => {
    expect(isEmpty([emptyLine(), emptyLine()])).toBe(true)
    expect(isEmpty([line('a')])).toBe(false)
    expect(yearOf('2026-07-14')).toEqual({ from: '2026-01-01', to: '2026-12-31' })
  })
})
