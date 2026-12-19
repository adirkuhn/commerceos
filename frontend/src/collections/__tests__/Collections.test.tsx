// @vitest-environment jsdom
import { screen, waitFor, within, act } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { clearRulesCache } from '../../auth/useCanWrite'
import i18next from 'i18next'
import Collections from '../../pages/Collections'
import { renderAt } from '../../test/renderAt'
import type { Collection } from '../types'

vi.mock('../../settings/api', () => ({ getTenantSettings: vi.fn(async () => ({ language: 'en' })), updateTenantSettings: vi.fn() }))
// role / rules: a read-only user and the rules their groups hold.
const auth = vi.hoisted(() => ({ role: undefined as string | undefined, rules: [] as string[] }))
vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({
    token: 'tok', user: auth.role ? { user_id: 'u1', tenant_id: 't1', role: auth.role, exp: 0, iat: 0 } : null,
    login: vi.fn(), logout: vi.fn(), isAuthenticated: true,
  }),
}))
vi.mock('../../iam/api', () => ({ getMyPermissions: vi.fn(async () => ({ permissions: auth.rules })) }))
vi.mock('../api', () => ({
  listCollections: vi.fn(), getCollection: vi.fn(), createCollection: vi.fn(), updateCollection: vi.fn(),
  deleteCollection: vi.fn(), setCollectionProducts: vi.fn(),
}))
vi.mock('../../pms/api', () => ({ listCategories: vi.fn(), listProducts: vi.fn(), getProduct: vi.fn() }))
import * as api from '../api'
import * as pms from '../../pms/api'

const renderPage = (url = '/collections') => renderAt(<Collections />, '/collections', url)

const col = (o: Partial<Collection>): Collection => ({
  id: 'c1', name: 'Summer', slug: 'summer', description: '', seo_title: '', seo_description: '', type: 'manual', match: 'all',
  rules: [], sort: 'manual', published: true, created_at: '', updated_at: '', ...o,
})

beforeEach(() => {
  vi.clearAllMocks()
  auth.role = undefined
  auth.rules = []
  clearRulesCache()
  vi.mocked(api.listCollections).mockResolvedValue({ items: [col({}), col({ id: 'c2', name: 'Sale', slug: 'sale', type: 'smart', rules: [{ field: 'on_sale' }], published: false })], total: 2 })
  vi.mocked(pms.listCategories).mockResolvedValue([{ id: 'cat-1', tenant_id: 't', name: 'Shoes', slug: 'shoes', position: 0, created_at: '', updated_at: '' }])
  vi.mocked(pms.listProducts).mockResolvedValue({ products: [{ id: 'p1', name: 'Red shoes' } as never], total: 1 })
})

describe('Collections', () => {
  it('lists collections with how they pick products and whether stores show them', async () => {
    renderPage()
    const summer = (await screen.findByText('Summer')).closest('tr')!
    expect(within(summer).getByText('Hand-picked')).toBeInTheDocument()
    expect(within(summer).getByText('Visible')).toBeInTheDocument()
    const sale = screen.getByText('Sale').closest('tr')!
    expect(within(sale).getByText('1 condition (match all)')).toBeInTheDocument()
    expect(within(sale).getByText('Hidden')).toBeInTheDocument()
  })

  it('creates a smart collection with a category condition', async () => {
    vi.mocked(api.createCollection).mockResolvedValue(col({ id: 'new' }))
    renderPage('/collections/new')

    await userEvent.type(await screen.findByLabelText('Name'), 'Summer Shoes')
    expect(screen.getByLabelText('URL')).toHaveValue('summer-shoes')
    await userEvent.click(screen.getByLabelText('Automatically, by conditions'))
    await userEvent.selectOptions(await screen.findByLabelText('Condition 1 category'), 'cat-1')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createCollection).toHaveBeenCalledWith('tok', expect.objectContaining({
      name: 'Summer Shoes', slug: 'summer-shoes', type: 'smart', match: 'all', sort: 'newest',
      rules: [{ field: 'category', value: 'cat-1', include_subcategories: true }],
    })))
    expect(api.setCollectionProducts).not.toHaveBeenCalled()
  })

  it('creates a manual collection with hand-picked products, in one call', async () => {
    vi.mocked(api.createCollection).mockResolvedValue(col({ id: 'new' }))
    renderPage('/collections/new')

    await userEvent.type(await screen.findByLabelText('Name'), 'Picks')
    await userEvent.type(screen.getByLabelText('Search products to add'), 'red')
    await userEvent.click(await screen.findByRole('button', { name: 'Red shoes' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.createCollection).toHaveBeenCalledWith('tok', expect.objectContaining({ name: 'Picks', type: 'manual' }), ['p1']))
    expect(api.setCollectionProducts).not.toHaveBeenCalled()
  })

  it('explains what to fix instead of sending an invalid collection', async () => {
    renderPage('/collections/new')
    await userEvent.click(await screen.findByRole('button', { name: 'Save' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Give the collection a name.')
    expect(api.createCollection).not.toHaveBeenCalled()
  })

  it('opens an existing collection from its URL with product names', async () => {
    vi.mocked(api.getCollection).mockResolvedValue(col({ product_ids: ['p1'] }))
    vi.mocked(pms.getProduct).mockResolvedValue({ product: { name: 'Red shoes' } } as never)
    renderPage('/collections/c1')
    expect(await screen.findByDisplayValue('Summer')).toBeInTheDocument()
    expect(await screen.findByText('Red shoes')).toBeInTheDocument()
  })

  it('saves an existing manual collection with its products, in one call (#243)', async () => {
    vi.mocked(api.getCollection).mockResolvedValue(col({ product_ids: ['p1'] }))
    vi.mocked(pms.getProduct).mockResolvedValue({ product: { name: 'Red shoes' } } as never)
    vi.mocked(api.updateCollection).mockResolvedValue(col({ name: 'Top picks' }))
    renderPage('/collections/c1')

    const name = await screen.findByDisplayValue('Summer')
    await userEvent.clear(name)
    await userEvent.type(name, 'Top picks')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => expect(api.updateCollection).toHaveBeenCalledWith('tok', 'c1', expect.objectContaining({ name: 'Top picks', type: 'manual' }), ['p1']))
    expect(api.setCollectionProducts).not.toHaveBeenCalled()
  })

  it('deletes after confirmation', async () => {
    vi.mocked(api.deleteCollection).mockResolvedValue()
    renderPage()
    await userEvent.click(await screen.findByRole('button', { name: 'Delete Summer' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Delete collection' }))
    await waitFor(() => expect(api.deleteCollection).toHaveBeenCalledWith('tok', 'c1'))
  })
})

describe('in Brazilian Portuguese', () => {
  afterEach(async () => { await i18next.changeLanguage('en') })

  it('lists collections in pt-BR', async () => {
    await i18next.changeLanguage('pt-BR')
    renderPage()
    const summer = (await screen.findByText('Summer')).closest('tr')!
    expect(within(summer).getByText('Escolhidos a dedo')).toBeInTheDocument()
    expect(within(summer).getByText('Visível')).toBeInTheDocument()
  })
})

describe('Collections for a read-only user (#210)', () => {
  it('offers no actions without the rules', async () => {
    auth.role = 'customer_user'

    renderPage()
    await screen.findByText('Summer')
    await act(async () => { await Promise.resolve() })

    expect(screen.queryByRole('button', { name: 'Add collection' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /delete/i })).not.toBeInTheDocument()
  })

  it('offers the actions their rules grant', async () => {
    auth.role = 'customer_user'
    auth.rules = ['pms.collections.create', 'pms.collections.delete']

    renderPage()
    await screen.findByText('Summer')

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Add collection' })).toBeTruthy()
      expect(screen.getAllByRole('button', { name: /delete/i })[0]).toBeTruthy()
    })
  })
})

describe('Collection editor for a read-only user (#243)', () => {
  beforeEach(() => {
    vi.mocked(api.getCollection).mockResolvedValue(col({ product_ids: [] }))
  })

  it('offers no Save without "update collections"', async () => {
    auth.role = 'customer_user'
    auth.rules = ['pms.collections.create', 'pms.collection_products.update']

    renderPage('/collections/c1')
    await screen.findByDisplayValue('Summer')
    await act(async () => { await Promise.resolve() })

    expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  })

  it('offers Save with "update collections"', async () => {
    auth.role = 'customer_user'
    auth.rules = ['pms.collections.update']

    renderPage('/collections/c1')
    await screen.findByDisplayValue('Summer')

    expect(await screen.findByRole('button', { name: 'Save' })).toBeInTheDocument()
  })
})
