// @vitest-environment jsdom
import { screen } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { renderAt } from '../../test/renderAt'
import { expectHoverCard } from '../../test/hoverCard'
import { ProductCollections } from '../ProductCollections'
import { CodedApiError } from '../../api/codedApiError'
import { entityPath } from '../../entities/entityTypes'

vi.mock('../../auth/AuthContext', () => ({ useAuth: () => ({ token: 'tok' }) }))
vi.mock('../../collections/api', () => ({
  listProductCollections: vi.fn(),
  getCollection: vi.fn().mockRejectedValue(new Error('offline')),
}))
import * as api from '../../collections/api'

beforeEach(() => { vi.mocked(api.listProductCollections).mockReset() })

describe('ProductCollections', () => {
  it('lists the collections with their cards and links', async () => {
    vi.mocked(api.listProductCollections).mockResolvedValue([
      { id: 'c-1', name: 'Summer picks', type: 'manual', published: true },
      { id: 'c-2', name: 'New arrivals', type: 'smart', published: false },
    ])
    renderAt(<ProductCollections productId="p-1" />, '/')

    const link = await screen.findByRole('link', { name: 'Summer picks' })
    expect(link).toHaveAttribute('href', entityPath('collection', 'c-1'))
    expect(api.listProductCollections).toHaveBeenCalledWith('tok', 'p-1')
    expect(screen.getByText('Hand-picked')).toBeInTheDocument()
    expect(screen.getByText(/By conditions/)).toBeInTheDocument()
    expect(screen.getByText(/Hidden/)).toBeInTheDocument()
    await expectHoverCard(screen.getByText('New arrivals'), entityPath('collection', 'c-2'))
  })

  it('says so when the product is in no collection', async () => {
    vi.mocked(api.listProductCollections).mockResolvedValue([])
    renderAt(<ProductCollections productId="p-1" />, '/')

    expect(await screen.findByText('Not in any collection.')).toBeInTheDocument()
  })

  it('shows a failed load inline', async () => {
    vi.mocked(api.listProductCollections).mockRejectedValue(new CodedApiError('INTERNAL', 'boom'))
    renderAt(<ProductCollections productId="p-1" />, '/')

    expect(await screen.findByRole('alert')).toHaveTextContent('Something went wrong on our side')
  })

  it('a new, unsaved product only gets a hint', () => {
    renderAt(<ProductCollections productId={null} />, '/')

    expect(screen.getByText('Save the product to see its collections.')).toBeInTheDocument()
    expect(api.listProductCollections).not.toHaveBeenCalled()
  })
})
