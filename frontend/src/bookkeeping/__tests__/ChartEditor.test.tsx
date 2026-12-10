// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount } from '../types'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 't', user: { role: 'customer_owner' } }) }))
vi.mock('../api', () => ({
  createLedgerAccount: vi.fn(), updateLedgerAccount: vi.fn(), archiveLedgerAccount: vi.fn(),
  restoreLedgerAccount: vi.fn(), deleteLedgerAccount: vi.fn(),
}))

import * as api from '../api'
import { ChartEditor } from '../ChartEditor'

const base: LedgerAccount[] = [
  { id: 'bank', code: '1100', name: 'Bank', type: 'liquid_assets', taxonomy: '', role: 'bank', archived: false, usage: { booked: true, used: true } },
  { id: 'rent', code: '4000', name: 'Rent', type: 'expenses', taxonomy: '', role: '', archived: false, usage: { booked: true, used: true } },
  { id: 'office', code: '4100', name: 'Office', type: 'expenses', taxonomy: '', role: '', archived: false, usage: { booked: false, used: false } },
  { id: 'memo', code: '4200', name: 'Software', type: 'expenses', taxonomy: '', role: '', archived: false, usage: { booked: false, used: true } },
  { id: 'old', code: '4900', name: 'Old costs', type: 'expenses', taxonomy: '', role: '', archived: true, usage: { booked: true, used: true } },
]

function Harness({ start = base }: { start?: LedgerAccount[] }) {
  const [accounts, setAccounts] = useState(start)
  return <ChartEditor accounts={accounts} onChange={setAccounts} />
}

beforeEach(() => vi.clearAllMocks())

describe('ChartEditor', () => {
  it('saves a new name when the field is left', async () => {
    vi.mocked(api.updateLedgerAccount).mockResolvedValue({ ...base[1], name: 'Rent and lease' })
    render(<Harness />)
    const name = screen.getByRole('textbox', { name: 'Name of 4000 Rent' })
    await userEvent.clear(name)
    await userEvent.type(name, 'Rent and lease')
    await userEvent.tab()

    await waitFor(() => expect(api.updateLedgerAccount).toHaveBeenCalledWith('t', 'rent', { name: 'Rent and lease' }))
    expect(await screen.findByRole('textbox', { name: 'Name of 4000 Rent and lease' })).toBeInTheDocument()
  })

  it('does not save an unchanged or emptied field', async () => {
    render(<Harness />)
    const code = screen.getByRole('textbox', { name: 'Number of 4000 Rent' })
    await userEvent.click(code)
    await userEvent.tab()
    await userEvent.clear(code)
    await userEvent.tab()
    expect(api.updateLedgerAccount).not.toHaveBeenCalled()
    expect(code).toHaveValue('4000')
  })

  it('locks the type of a booked account and moves an unbooked one', async () => {
    vi.mocked(api.updateLedgerAccount).mockResolvedValue({ ...base[2], type: 'cost_of_sales' })
    render(<Harness />)
    const rentType = screen.getByRole('combobox', { name: 'Type of 4000 Rent' })
    expect(rentType).toBeDisabled()
    expect(rentType).toHaveAttribute('title', expect.stringMatching(/has entries/))

    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Type of 4100 Office' }), 'cost_of_sales')

    await waitFor(() => expect(api.updateLedgerAccount).toHaveBeenCalledWith('t', 'office', { type: 'cost_of_sales' }))
    const cos = await screen.findByRole('table', { name: 'Cost of sales' })
    expect(within(cos).getByRole('textbox', { name: 'Name of 4100 Office' })).toBeInTheDocument()
  })

  it('offers delete only for unused accounts, archive for used ones, nothing for role accounts', () => {
    render(<Harness />)
    expect(screen.getByRole('button', { name: 'Delete 4100 Office' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Archive 4000 Rent' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Archive 4200 Software' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /1100 Bank/ })).not.toBeInTheDocument()
  })

  it('deletes an unused account after asking', async () => {
    vi.mocked(api.deleteLedgerAccount).mockResolvedValue(undefined)
    render(<Harness />)
    await userEvent.click(screen.getByRole('button', { name: 'Delete 4100 Office' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))

    await waitFor(() => expect(api.deleteLedgerAccount).toHaveBeenCalledWith('t', 'office'))
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Name of 4100 Office' })).not.toBeInTheDocument())
  })

  it('archives a used account and hides it until asked', async () => {
    vi.mocked(api.archiveLedgerAccount).mockResolvedValue({ ...base[1], archived: true })
    render(<Harness />)
    expect(screen.queryByRole('textbox', { name: 'Name of 4900 Old costs' })).not.toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Archive 4000 Rent' }))
    await waitFor(() => expect(api.archiveLedgerAccount).toHaveBeenCalledWith('t', 'rent'))
    await waitFor(() => expect(screen.queryByRole('textbox', { name: 'Name of 4000 Rent' })).not.toBeInTheDocument())

    await userEvent.click(screen.getByRole('checkbox', { name: 'Show 2 archived accounts' }))
    expect(screen.getByRole('button', { name: 'Restore 4000 Rent' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restore 4900 Old costs' })).toBeInTheDocument()
  })

  it('restores an archived account', async () => {
    vi.mocked(api.restoreLedgerAccount).mockResolvedValue({ ...base[4], archived: false })
    render(<Harness />)
    await userEvent.click(screen.getByRole('checkbox', { name: 'Show 1 archived account' }))
    await userEvent.click(screen.getByRole('button', { name: 'Restore 4900 Old costs' }))
    await waitFor(() => expect(api.restoreLedgerAccount).toHaveBeenCalledWith('t', 'old'))
    expect(await screen.findByRole('button', { name: 'Archive 4900 Old costs' })).toBeInTheDocument()
  })

  it('adds an account', async () => {
    vi.mocked(api.createLedgerAccount).mockResolvedValue({ id: 'new', code: '4300', name: 'Travel', type: 'expenses', taxonomy: '', role: '', archived: false })
    render(<Harness />)
    const form = screen.getByRole('form', { name: 'Add an account' })
    await userEvent.type(within(form).getByLabelText('Number'), '4300')
    await userEvent.type(within(form).getByLabelText('Name'), 'Travel')
    await userEvent.click(within(form).getByRole('button', { name: 'Add account' }))

    await waitFor(() => expect(api.createLedgerAccount).toHaveBeenCalledWith('t', { code: '4300', name: 'Travel', type: 'expenses' }))
    expect(await screen.findByRole('button', { name: 'Delete 4300 Travel' })).toBeInTheDocument()
    expect(within(form).getByLabelText('Number')).toHaveValue('')
  })

  it('shows why a save failed', async () => {
    vi.mocked(api.updateLedgerAccount).mockRejectedValue(new Error('nope'))
    render(<Harness />)
    const code = screen.getByRole('textbox', { name: 'Number of 4100 Office' })
    await userEvent.clear(code)
    await userEvent.type(code, '4000')
    await userEvent.tab()
    expect(await screen.findByRole('alert')).toBeInTheDocument()
  })
})
