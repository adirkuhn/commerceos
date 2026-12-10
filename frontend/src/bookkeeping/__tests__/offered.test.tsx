// @vitest-environment jsdom
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AccountSelect } from '../../journal/AccountSelect'
import { offered, type LedgerAccount } from '../types'

const accounts: LedgerAccount[] = [
  { id: 'rent', code: '4000', name: 'Rent', type: 'expenses', taxonomy: '', role: '', archived: false },
  { id: 'old', code: '4900', name: 'Old costs', type: 'expenses', taxonomy: '', role: '', archived: true },
]

describe('offered', () => {
  it('leaves archived accounts out unless one is picked already', () => {
    expect(offered(accounts).map(a => a.id)).toEqual(['rent'])
    expect(offered(accounts, null, 'old').map(a => a.id)).toEqual(['rent', 'old'])
  })
})

describe('AccountSelect', () => {
  it('hides archived accounts for a new booking', () => {
    render(<AccountSelect id="x" label="Account" accounts={accounts} value="" onChange={() => {}} />)
    expect(screen.queryByRole('option', { name: '4900 Old costs' })).not.toBeInTheDocument()
    expect(screen.getByRole('option', { name: '4000 Rent' })).toBeInTheDocument()
  })

  it('still shows the archived account a line has', () => {
    render(<AccountSelect id="x" label="Account" accounts={accounts} value="old" onChange={() => {}} />)
    expect(screen.getByRole('option', { name: '4900 Old costs' })).toBeInTheDocument()
  })

  it('offers archived accounts as a filter over past entries', () => {
    render(<AccountSelect id="x" label="Account" accounts={accounts} value="" onChange={() => {}} includeArchived />)
    expect(screen.getByRole('option', { name: '4900 Old costs' })).toBeInTheDocument()
  })
})
