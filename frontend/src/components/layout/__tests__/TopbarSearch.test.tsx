// @vitest-environment jsdom
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AppProvider } from '../../../context/AppContext'

vi.mock('../../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 't', user: { role: 'customer_owner' }, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))
const api = vi.hoisted(() => ({ globalSearch: vi.fn() }))
vi.mock('../../../search/api', () => api)
const modules = vi.hoisted(() => ({ off: new Set<string>() }))
vi.mock('../../../modules/ModulesProvider', () => ({
  useModules: () => ({ modules: null, ready: true, isOn: (id: string) => !modules.off.has(id), setEnabled: vi.fn() }),
}))

import TopbarSearch from '../TopbarSearch'

function Where() {
  const l = useLocation()
  return <p data-testid="where">{l.pathname + l.search}</p>
}

function renderBox() {
  return render(
    <MemoryRouter initialEntries={['/']}>
      <AppProvider>
        <TopbarSearch />
        <Routes><Route path="*" element={<Where />} /></Routes>
      </AppProvider>
    </MemoryRouter>,
  )
}

const RESULT = {
  products: [{ id: 'p1', name: 'Crème brûlée', slug: 'creme' }],
  suppliers: [{ id: 's1', name: 'Crème Supplies', email: 'info@example.com' }],
  customers: [{ id: 'c1', first_name: 'Jan', last_name: 'Voorbeeld', display_name: 'Jan Voorbeeld' }],
  sales_orders: [],
}

beforeEach(() => {
  vi.clearAllMocks()
  modules.off = new Set()
  api.globalSearch.mockResolvedValue(RESULT)
})

const box = () => screen.getByRole('combobox', { name: 'Search everything...' })

describe('TopbarSearch', () => {
  it('offers places to go when empty, with their shortcuts', async () => {
    renderBox()
    await userEvent.click(box())

    const places = screen.getByRole('group', { name: 'Go to' })
    expect(within(places).getByRole('option', { name: /Sales Orders/ })).toHaveTextContent('⇧O')
    expect(within(places).getByRole('option', { name: /Inventory/ })).toBeInTheDocument()
    expect(api.globalSearch).not.toHaveBeenCalled()
  })

  it('leaves out places of modules that are off', async () => {
    modules.off = new Set(['warehouse'])
    renderBox()
    await userEvent.click(box())

    expect(screen.queryByRole('option', { name: /Inventory/ })).not.toBeInTheDocument()
  })

  it('jumps to it with Ctrl K', async () => {
    renderBox()
    await userEvent.keyboard('{Control>}k{/Control}')
    await waitFor(() => expect(box()).toHaveFocus())
  })

  it('shows a few results per kind with the words marked, and a link to all', async () => {
    renderBox()
    await userEvent.type(box(), 'creme')

    const products = await screen.findByRole('group', { name: 'Products' })
    expect(within(products).getByText('Crème').tagName).toBe('MARK')
    expect(screen.getByRole('group', { name: 'Suppliers' })).toBeInTheDocument()
    expect(api.globalSearch).toHaveBeenCalledWith('t', 'creme', 10)
    expect(screen.getByRole('option', { name: 'All results for “creme”' })).toBeInTheDocument()
  })

  it('groups results by kind: a heading with the count, a few rows and a way to all of that kind', async () => {
    const customers = ['a', 'b', 'c', 'd'].map(id => ({ id, first_name: 'Jan', last_name: id, display_name: `Jan ${id}` }))
    api.globalSearch.mockResolvedValue({ ...RESULT, customers })
    renderBox()
    await userEvent.type(box(), 'jan')

    const group = await screen.findByRole('group', { name: 'Customers' })
    expect(within(group).getByTestId('search-group-count')).toHaveTextContent('4')
    expect(within(group).getAllByRole('option')).toHaveLength(4)
    expect(within(screen.getByRole('group', { name: 'Products' })).queryByRole('option', { name: /Show all/ })).toBeNull()

    await userEvent.click(within(group).getByRole('option', { name: 'Show all customers (4)' }))
    expect(screen.getByTestId('where')).toHaveTextContent('/search?q=jan&type=customers')
  })

  it('says there are more than it counted', async () => {
    const customers = Array.from({ length: 10 }, (_, i) => ({ id: `c${i}`, first_name: 'Jan', last_name: `${i}`, display_name: `Jan ${i}` }))
    api.globalSearch.mockResolvedValue({ ...RESULT, customers })
    renderBox()
    await userEvent.type(box(), 'jan')

    const group = await screen.findByRole('group', { name: 'Customers' })
    expect(within(group).getByTestId('search-group-count')).toHaveTextContent('10+')
  })

  it('moves from one group into the next with the arrows', async () => {
    renderBox()
    await userEvent.type(box(), 'creme')
    await screen.findByRole('group', { name: 'Suppliers' })

    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}')

    expect(screen.getByTestId('where')).toHaveTextContent('/suppliers/s1')
  })

  it('opens a result with the arrows and Enter', async () => {
    renderBox()
    await userEvent.type(box(), 'voorbeeld')
    await screen.findByRole('group', { name: 'Customers' })

    await userEvent.keyboard('{ArrowDown}{ArrowUp}{Enter}')

    expect(screen.getByTestId('where')).toHaveTextContent('/customers/c1')
    expect(box()).toHaveValue('')
  })

  it('opens the all-results page', async () => {
    renderBox()
    await userEvent.type(box(), 'creme')
    await userEvent.click(await screen.findByRole('option', { name: 'All results for “creme”' }))

    expect(screen.getByTestId('where')).toHaveTextContent('/search?q=creme')
  })

  it('finds pages by name', async () => {
    renderBox()
    await userEvent.type(box(), 'quot')

    const pages = await screen.findByRole('group', { name: 'Pages' })
    expect(within(pages).getByRole('option', { name: 'Quotes (⇧Q)' })).toBeInTheDocument()
  })

  it('says when nothing matches and closes with Escape', async () => {
    api.globalSearch.mockResolvedValue({ products: [], suppliers: [], customers: [], sales_orders: [] })
    renderBox()
    await userEvent.type(box(), 'zzzz')

    expect(await screen.findByText('Nothing found for “zzzz”.')).toBeInTheDocument()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).not.toBeInTheDocument()
  })
})
