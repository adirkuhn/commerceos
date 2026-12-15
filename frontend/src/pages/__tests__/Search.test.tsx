// @vitest-environment jsdom
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 't', user: { role: 'customer_owner' }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
const api = vi.hoisted(() => ({ globalSearch: vi.fn() }))
vi.mock('../../search/api', () => api)
vi.mock('../../modules/ModulesProvider', () => ({ useModules: () => ({ isOn: () => true }) }))
vi.mock('../../journal/api', () => ({ getEntry: vi.fn(() => new Promise(() => {})) }))
vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(() => new Promise(() => {})) }))

import Search from '../Search'
import { expectHoverCard } from '../../test/hoverCard'

const RESULT = {
  products: [{ id: 'p1', name: 'Crème brûlée', slug: 'creme' }],
  suppliers: [{ id: 's1', name: 'Crème Supplies' }],
  customers: [],
  sales_orders: [],
}

function renderAt(url: string) {
  return render(<MemoryRouter initialEntries={[url]}><Routes><Route path="/search" element={<Search />} /></Routes></MemoryRouter>)
}

beforeEach(() => {
  vi.clearAllMocks()
  api.globalSearch.mockResolvedValue(RESULT)
})

describe('Search page', () => {
  it('shows every kind with counts and links to the records', async () => {
    renderAt('/search?q=creme')

    const products = await screen.findByRole('region', { name: 'Products' })
    expect(within(products).getByRole('link', { name: 'Crème brûlée' })).toHaveAttribute('href', '/products/p1')
    expect(screen.getByRole('region', { name: 'Suppliers' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'All 2' })).toHaveAttribute('aria-pressed', 'true')
    expect(api.globalSearch).toHaveBeenCalledWith('t', 'creme', 50)
  })

  it('shows the card of a journal entry found', async () => {
    api.globalSearch.mockResolvedValue({ ...RESULT, journal_entries: [{ id: 'je-1', date: '2026-03-03', description: 'Crème correction', kind: 'manual' }] })
    renderAt('/search?q=creme')

    const entries = await screen.findByRole('region', { name: /entries/i })
    // The words searched for are marked inside the name.
    const name = within(within(entries).getByRole('link', { name: /Crème correction/ })).getByText('Crème')
    await expectHoverCard(name, '/bookkeeping/entries/je-1')
  })

  it('puts each kind under its own heading with how many were found', async () => {
    renderAt('/search?q=creme')

    const products = await screen.findByRole('region', { name: 'Products' })
    const heading = within(products).getByRole('heading', { level: 2 })
    expect(heading).toHaveTextContent('Products')
    expect(within(heading).getByTestId('search-group-count')).toHaveTextContent('1')
  })

  it('filters to one kind', async () => {
    renderAt('/search?q=creme')
    await screen.findByRole('region', { name: 'Products' })

    await userEvent.click(screen.getByRole('button', { name: 'Suppliers 1' }))

    expect(screen.queryByRole('region', { name: 'Products' })).not.toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Suppliers' })).toBeInTheDocument()
  })

  it('asks for more letters and says when nothing matches', async () => {
    renderAt('/search?q=c')
    expect(screen.getByText('Type at least two letters to search.')).toBeInTheDocument()

    api.globalSearch.mockResolvedValue({ products: [], suppliers: [], customers: [], sales_orders: [] })
    renderAt('/search?q=zzzz')
    expect(await screen.findByText('Nothing found for “zzzz”.')).toBeInTheDocument()
  })
})
