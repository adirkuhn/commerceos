// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { LedgerAccount } from '../types'

vi.mock('../stockBooksApi', async importOriginal => ({
  ...(await importOriginal<typeof import('../stockBooksApi')>()),
  getStockBooks: vi.fn(), updateStockBooks: vi.fn(), getStockOpening: vi.fn(), postStockOpening: vi.fn(),
}))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn().mockResolvedValue({ default_currency: 'EUR' }) }))

import * as api from '../stockBooksApi'
import { StockBooksSection } from '../StockBooksSection'

const accounts: LedgerAccount[] = [
  { id: 'eq', code: '0500', name: 'Capital', type: 'equity', taxonomy: '', role: '', archived: false },
  { id: 'cogs', code: '7000', name: 'Cost of goods', type: 'cost_of_sales', taxonomy: '', role: '', archived: false },
]

const off = { ledger: true, enabled: false, from: null, accounts: api.STOCK_ROLES.map(role => ({ role })) }
const on = {
  ledger: true, enabled: true, from: '2026-07-01',
  accounts: api.STOCK_ROLES.map((role, i) => ({ role, account_id: `id-${i}`, code: `${3000 + i}`, name: `Account ${i}` })),
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.getStockOpening).mockResolvedValue({ date: '2026-06-30', total: 120000, skus: 3, unvalued: 1 })
})

describe('StockBooksSection', () => {
  it('starts keeping stock in the books from a date with a picked account', async () => {
    vi.mocked(api.getStockBooks).mockResolvedValue(off)
    vi.mocked(api.updateStockBooks).mockResolvedValue(on)
    const changed = vi.fn()
    render(<StockBooksSection token="t" accounts={accounts} canEdit onAccountsChanged={changed} />)

    expect(await screen.findByText(/Off: purchases of goods are costs/)).toBeInTheDocument()
    await userEvent.clear(screen.getByLabelText('Start date'))
    await userEvent.type(screen.getByLabelText('Start date'), '2026-07-01')
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Cost of goods sold' }), 'cogs')
    await userEvent.click(screen.getByRole('button', { name: 'Start keeping stock in the books' }))

    await waitFor(() => expect(api.updateStockBooks).toHaveBeenCalledWith('t', {
      enabled: true, from: '2026-07-01', accounts: { cost_of_sales: 'cogs' },
    }))
    expect(changed).toHaveBeenCalled()
    expect(await screen.findByText(/On since/)).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('The stock movements are being posted.')
  })

  it('posts the opening stock against a picked account', async () => {
    vi.mocked(api.getStockBooks).mockResolvedValue(on)
    vi.mocked(api.postStockOpening).mockResolvedValue({ entry_id: 'e1' })
    render(<StockBooksSection token="t" accounts={accounts} canEdit onAccountsChanged={vi.fn()} />)

    expect(await screen.findByText(/\(3 products\)/)).toBeInTheDocument()
    expect(screen.getByText(/1 product without a cost price is left out\./)).toBeInTheDocument()
    const post = screen.getByRole('button', { name: 'Post opening stock' })
    expect(post).toBeDisabled()
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Against account' }), 'eq')
    await userEvent.click(post)
    await waitFor(() => expect(api.postStockOpening).toHaveBeenCalledWith('t', 'eq'))
    expect(await screen.findByText('Opening stock posted.')).toBeInTheDocument()
  })

  it('stops after confirming', async () => {
    vi.mocked(api.getStockBooks).mockResolvedValue(on)
    vi.mocked(api.updateStockBooks).mockResolvedValue(off)
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    render(<StockBooksSection token="t" accounts={accounts} canEdit onAccountsChanged={vi.fn()} />)
    await userEvent.click(await screen.findByRole('button', { name: 'Stop' }))
    expect(confirm).toHaveBeenCalled()
    await waitFor(() => expect(api.updateStockBooks).toHaveBeenCalledWith('t', { enabled: false }))
    confirm.mockRestore()
  })

  it('is read-only for other roles', async () => {
    vi.mocked(api.getStockBooks).mockResolvedValue(off)
    render(<StockBooksSection token="t" accounts={accounts} canEdit={false} onAccountsChanged={vi.fn()} />)
    expect(await screen.findByText('Only owners and admins can change this.')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start keeping stock in the books' })).not.toBeInTheDocument()
  })
})
