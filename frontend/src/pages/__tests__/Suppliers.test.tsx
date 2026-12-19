// @vitest-environment jsdom
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { clearRulesCache } from '../../auth/useCanWrite'
import i18next from 'i18next'
import Suppliers from '../Suppliers'
import { renderAt } from '../../test/renderAt'
import { act } from 'react'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import type { Supplier } from '../../suppliers/types'

// Stands in for CommandPalette's openRecord: a `navigate()` call to a
// per-record URL fired while Suppliers is already mounted, without
// Suppliers itself remounting.
function NavigateToSupplierButton({ id }: { id: string }) {
  const navigate = useNavigate()
  return <button onClick={() => navigate(`/suppliers/${id}`)}>simulate search result click</button>
}

// role / rules: a read-only user and the rules their groups hold.
const auth = vi.hoisted(() => ({ role: undefined as string | undefined, rules: [] as string[] }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'test-token', user: auth.role ? { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 } : null,
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))

vi.mock('../../suppliers/api', () => ({
  listSuppliers: vi.fn(),
  createSupplier: vi.fn(),
  updateSupplier: vi.fn(),
  deleteSupplier: vi.fn(),
  listSupplierDuplicates: vi.fn(() => Promise.resolve([])),
  mergeSuppliers: vi.fn(),
}))

import * as suppliersApi from '../../suppliers/api'
import { acceptConfirm, dismissConfirm } from '../../test/confirm'

function supplier(overrides: Partial<Supplier> = {}): Supplier {
  return {
    id: 'supplier-1', tenant_id: 'tenant-1', name: 'Acme Foods',
    email: '', phone: '', country: '', lead_time_days: null, status: 'active', notes: '',
    created_at: '', updated_at: '',
    details: { address_1: '', address_2: '', postcode: '', city: '', vat_number: '', kvk_number: '', iban: '', bic: '' },
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = undefined
  auth.rules = []
  clearRulesCache()
  vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([])
})

describe('Suppliers list', () => {
  it('shows an empty state when there are no suppliers', async () => {
    render(<MemoryRouter><Suppliers /></MemoryRouter>)

    expect(await screen.findByText('No suppliers yet')).toBeInTheDocument()
  })

  it('renders its texts in pt-BR', async () => {
    await i18next.changeLanguage('pt-BR')
    try {
      render(<MemoryRouter><Suppliers /></MemoryRouter>)
      expect(await screen.findByText('Nenhum fornecedor ainda')).toBeInTheDocument()
    } finally {
      await i18next.changeLanguage('en')
    }
  })

  it('lists suppliers', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)

    expect(await screen.findByText('Acme Foods')).toBeInTheDocument()
  })

  it('filters by search', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier(), supplier({ id: 'supplier-2', name: 'Beta Supply' })])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await screen.findByText('Acme Foods')

    await userEvent.type(screen.getByPlaceholderText('Search by name or country...'), 'Beta')

    expect(screen.queryByText('Acme Foods')).not.toBeInTheDocument()
    expect(screen.getByText('Beta Supply')).toBeInTheDocument()
  })

  it('deleting a row does not also navigate to the edit page', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByTitle('Delete'))

    await acceptConfirm()
    await waitFor(() => expect(suppliersApi.deleteSupplier).toHaveBeenCalledWith('test-token', 'supplier-1'))
    expect(screen.queryByText('Add supplier')).toBeInTheDocument()
  })

  it('does not delete when the confirm dialog is dismissed', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByTitle('Delete'))

    await dismissConfirm()
    expect(suppliersApi.deleteSupplier).not.toHaveBeenCalled()
    expect(screen.getByText('Acme Foods')).toBeInTheDocument()
  })

  it('shows country, lead time, and status in the row', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier({ country: 'US', lead_time_days: 14, status: 'inactive' })])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)

    expect(await screen.findByText('US')).toBeInTheDocument()
    expect(screen.getByText('14d')).toBeInTheDocument()
    expect(screen.getByText('inactive')).toBeInTheDocument()
  })

  it('paginates when there are more than 20 suppliers', async () => {
    const many = Array.from({ length: 25 }, (_, i) => supplier({ id: `supplier-${i}`, name: `Supplier ${String(i).padStart(2, '0')}` }))
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue(many)

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await screen.findByText('Supplier 00')

    expect(screen.queryByText('Supplier 20')).not.toBeInTheDocument()
    expect(screen.getByText('Page 1 of 2')).toBeInTheDocument()

    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))

    expect(await screen.findByText('Supplier 20')).toBeInTheDocument()
    expect(screen.queryByText('Supplier 00')).not.toBeInTheDocument()
  })
})

describe('Supplier edit page', () => {
  it('opens the edit page when clicking anywhere on a row, not just the Edit button', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByText('Acme Foods'))

    expect(await screen.findByDisplayValue('Acme Foods')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeInTheDocument()
  })

  it('opening Add Supplier shows a blank create form', async () => {
    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Add supplier' }))

    expect(await screen.findByText('New supplier', { selector: 'h1' })).toBeInTheDocument()
    expect(screen.getByLabelText('Name')).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Create supplier' })).toBeInTheDocument()
  })

  it('creates a new supplier and returns to the list', async () => {
    vi.mocked(suppliersApi.createSupplier).mockResolvedValue(supplier({ id: 'supplier-2', name: 'Beta Supply' }))

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Add supplier' }))
    await userEvent.type(await screen.findByLabelText('Name'), 'Beta Supply')
    await userEvent.click(screen.getByRole('button', { name: 'Create supplier' }))

    await waitFor(() => expect(suppliersApi.createSupplier).toHaveBeenCalledWith('test-token', expect.objectContaining({ name: 'Beta Supply' })))
    expect(await screen.findByText('Beta Supply')).toBeInTheDocument()
  })

  it('submits all fields including lead time and status', async () => {
    vi.mocked(suppliersApi.createSupplier).mockResolvedValue(supplier({ id: 'supplier-2', name: 'Beta Supply' }))

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Add supplier' }))
    await userEvent.type(await screen.findByLabelText('Name'), 'Beta Supply')
    await userEvent.type(screen.getByLabelText('Email'), 'hi@beta.example')
    await userEvent.type(screen.getByLabelText('Phone'), '+1 555-0100')
    await userEvent.type(screen.getByLabelText('Country'), 'US')
    await userEvent.type(screen.getByLabelText('Lead time (days)'), '14')
    await userEvent.type(screen.getByLabelText('Payment term (days)'), '30')
    await userEvent.selectOptions(screen.getByLabelText('Status'), 'inactive')
    await userEvent.type(screen.getByLabelText('Notes'), 'net-30')
    await userEvent.click(screen.getByRole('button', { name: 'Create supplier' }))

    await waitFor(() => expect(suppliersApi.createSupplier).toHaveBeenCalledWith('test-token', {
      name: 'Beta Supply', email: 'hi@beta.example', phone: '+1 555-0100', country: 'US',
      lead_time_days: 14, payment_term_days: 30, default_ledger_account_id: null, status: 'inactive', notes: 'net-30',
      details: { address_1: '', address_2: '', postcode: '', city: '', vat_number: '', kvk_number: '', iban: '', bic: '' },
    }))
  })

  it('prefills and saves the address, tax ids and bank account', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier({
      details: { address_1: 'Hoofdstraat 1', address_2: '', postcode: '1234 AB', city: 'Utrecht', vat_number: '', kvk_number: '12345678', iban: '', bic: '' },
    })])
    vi.mocked(suppliersApi.updateSupplier).mockResolvedValue(supplier())

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByText('Acme Foods'))
    expect(await screen.findByLabelText('City')).toHaveValue('Utrecht')
    await userEvent.type(screen.getByLabelText('IBAN'), 'NL91ABNA0417164300')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(suppliersApi.updateSupplier).toHaveBeenCalledWith('test-token', 'supplier-1', expect.objectContaining({
      details: { address_1: 'Hoofdstraat 1', address_2: '', postcode: '1234 AB', city: 'Utrecht', vat_number: '', kvk_number: '12345678', iban: 'NL91ABNA0417164300', bic: '' },
    })))
  })

  it('shows an error if creating fails and stays on the form', async () => {
    vi.mocked(suppliersApi.createSupplier).mockRejectedValue(new Error('name already taken'))

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByRole('button', { name: 'Add supplier' }))
    await userEvent.type(await screen.findByLabelText('Name'), 'Beta Supply')
    await userEvent.click(screen.getByRole('button', { name: 'Create supplier' }))

    expect(await screen.findByText('name already taken')).toBeInTheDocument()
    expect(screen.getByLabelText('Name')).toBeInTheDocument()
  })

  it('renames a supplier and returns to the list', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])
    vi.mocked(suppliersApi.updateSupplier).mockResolvedValue(supplier({ name: 'Acme Foods Ltd' }))

    const { router } = renderAt(<Suppliers />, '/suppliers')
    await userEvent.click(await screen.findByText('Acme Foods'))

    const input = await screen.findByLabelText('Name')
    await userEvent.clear(input)
    await userEvent.type(input, 'Acme Foods Ltd')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(suppliersApi.updateSupplier).toHaveBeenCalledWith(
      'test-token', 'supplier-1', expect.objectContaining({ name: 'Acme Foods Ltd' }),
    ))
    // The editor's heading also shows the new name -- wait until we're
    // actually back on the list URL before asserting on it.
    // (router state flips before React commits, so wait on the list's own UI)
    await screen.findByRole('button', { name: /Add supplier/ })
    expect(router.state.location.pathname).toBe('/suppliers')
    expect(await screen.findByText('Acme Foods Ltd')).toBeInTheDocument()
  })

  it('prefills fields when editing an existing supplier', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier({
      email: 'hi@acme.example', phone: '+1 555-0100', country: 'US', lead_time_days: 14, status: 'inactive', notes: 'net-30',
    })])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByText('Acme Foods'))

    expect(await screen.findByLabelText('Email')).toHaveValue('hi@acme.example')
    expect(screen.getByLabelText('Phone')).toHaveValue('+1 555-0100')
    expect(screen.getByLabelText('Country')).toHaveValue('US')
    expect(screen.getByLabelText('Lead time (days)')).toHaveValue(14)
    expect(screen.getByLabelText('Status')).toHaveValue('inactive')
    expect(screen.getByLabelText('Notes')).toHaveValue('net-30')
  })

  it('prefills fields when deep-linking straight to an existing supplier, before the list has loaded', async () => {
    // Reproduces the reported bug: navigating directly to
    // /suppliers/<id> (global search, a direct URL, a hard refresh) mounts
    // SupplierEditPage before useSuppliers' list fetch resolves, so
    // `supplier` is null on first render. Without a hydration guard the
    // form's useState initializers never re-run once the real supplier
    // arrives, leaving every field permanently blank.
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier({
      email: 'hi@acme.example', phone: '+1 555-0100', country: 'US', lead_time_days: 14, status: 'inactive', notes: 'net-30',
    })])

    render(<MemoryRouter initialEntries={['/suppliers/supplier-1']}><Suppliers /></MemoryRouter>)

    expect(await screen.findByLabelText('Email')).toHaveValue('hi@acme.example')
    expect(screen.getByLabelText('Phone')).toHaveValue('+1 555-0100')
    expect(screen.getByLabelText('Country')).toHaveValue('US')
    expect(screen.getByLabelText('Lead time (days)')).toHaveValue(14)
    expect(screen.getByLabelText('Status')).toHaveValue('inactive')
  })

  // Regression: global search's CommandPalette navigates to
  // "/suppliers/<id>" without unmounting whatever page is currently
  // showing. The old ?id= scheme read the query param straight off
  // searchParams (which does update live), so Suppliers/Customers never
  // actually had this bug -- this guards against a future regression back
  // toward local state.
  it('opens the supplier when navigated to its URL while already mounted on the list (search result click)', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(
      <MemoryRouter initialEntries={['/suppliers']}>
        <NavigateToSupplierButton id="supplier-1" />
        <Suppliers />
      </MemoryRouter>,
    )
    await screen.findByText('Acme Foods')

    await userEvent.click(screen.getByText('simulate search result click'))

    expect(await screen.findByLabelText('Email')).toBeInTheDocument()
  })

  it('Discard returns to the list without saving', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])

    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await userEvent.click(await screen.findByText('Acme Foods'))
    await userEvent.type(await screen.findByLabelText('Name'), ' extra')
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))

    expect(suppliersApi.updateSupplier).not.toHaveBeenCalled()
    expect(await screen.findByText('Acme Foods')).toBeInTheDocument()
  })
})

describe('Suppliers URLs', () => {
  it('page (?page=) is read from the URL', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue(Array.from({ length: 25 }, (_, i) => supplier({ id: `s${i}`, name: `Sup ${i}` })))
    renderAt(<Suppliers />, '/suppliers', '/suppliers?page=2')
    expect(await screen.findByText('Page 2 of 2')).toBeInTheDocument()
  })

  it('Back from an opened supplier returns to the list page it came from', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])
    const { router } = renderAt(<Suppliers />, '/suppliers', '/suppliers?q=ac')
    await userEvent.click(await screen.findByText(supplier().name))
    expect(router.state.location.pathname).toBe(`/suppliers/${supplier().id}`)
    await act(() => router.navigate(-1))
    expect(router.state.location.pathname + router.state.location.search).toBe('/suppliers?q=ac')
  })

  it('an unknown supplier id shows not-found', async () => {
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])
    renderAt(<Suppliers />, '/suppliers', '/suppliers/nope')
    expect(await screen.findByText('Supplier not found')).toBeInTheDocument()
  })
})

describe('Suppliers list for a read-only user (#210)', () => {
  it('offers no actions without the rules', async () => {
    auth.role = 'customer_user'
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])
    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await screen.findByText('Acme Foods')
    await act(async () => { await Promise.resolve() })

    expect(screen.queryByRole('button', { name: 'Add supplier' })).not.toBeInTheDocument()
    expect(screen.queryByTitle('Delete')).not.toBeInTheDocument()
  })

  it('offers the actions their rules grant', async () => {
    auth.role = 'customer_user'
    auth.rules = ['contacts.suppliers.create', 'contacts.suppliers.delete']
    vi.mocked(suppliersApi.listSuppliers).mockResolvedValue([supplier()])
    render(<MemoryRouter><Suppliers /></MemoryRouter>)
    await screen.findByText('Acme Foods')

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Add supplier' })).toBeTruthy()
      expect(screen.getByTitle('Delete')).toBeTruthy()
    })
  })
})
