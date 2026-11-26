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
    expect(api.globalSearch).toHaveBeenCalledWith('t', 'creme', 3)
    expect(screen.getByRole('option', { name: 'All results for “creme”' })).toBeInTheDocument()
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
