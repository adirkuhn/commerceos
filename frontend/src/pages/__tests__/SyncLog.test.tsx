// @vitest-environment jsdom
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import SyncLog from '../SyncLog'
import { renderAt } from '../../test/renderAt'
import type { SyncLogEntry } from '../../integrations/types'

vi.mock('../../auth/AuthContext', () => ({
  useAuth: () => ({ token: 'test-token', user: null, login: vi.fn(), logout: vi.fn(), isAuthenticated: true }),
}))

vi.mock('../../integrations/api', () => ({
  listAllSyncLogs: vi.fn(),
  listSyncLogsNeedingAttention: vi.fn(),
  retryFailedSync: vi.fn(),
  dismissFailedSync: vi.fn(),
}))

import * as integrationsApi from '../../integrations/api'

function entry(overrides: Partial<SyncLogEntry> = {}): SyncLogEntry {
  return {
    id: 'log-1', listing_id: 'listing-1', product_id: 'prod-1', connection_id: 'conn-1',
    provider: 'woocommerce', external_id: '23609', direction: 'push', status: 'success',
    error_message: '', fields: { name: 'T-Shirt' }, changes: { name: { from: 'Old', to: 'T-Shirt' } },
    synced_at: '2026-08-04T10:00:00Z', product_name: 'T-Shirt', store_url: 'https://mystore.com',
    ...overrides,
  }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({ entries: [], total: 0 })
  vi.mocked(integrationsApi.listSyncLogsNeedingAttention).mockResolvedValue({ entries: [], total: 0 })
})

describe('Sync History page', () => {
  it('shows an empty state when there are no syncs', async () => {
    renderAt(<SyncLog />, '/sync-log')
    expect(await screen.findByText('No syncs yet')).toBeInTheDocument()
  })

  it('lists sync entries with product, channel, direction and status', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({ entries: [entry()], total: 1 })
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findAllByText('T-Shirt')).not.toHaveLength(0)
    expect(screen.getByText(/mystore\.com/)).toBeInTheDocument()
    expect(screen.getByText('success')).toBeInTheDocument()
    expect(screen.getByText('name:')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'T-Shirt' })).toHaveAttribute('href', '/products/prod-1')
  })

  it('falls back to product_id when product_name is missing', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({
      entries: [entry({ product_name: undefined })], total: 1,
    })
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findByText('prod-1')).toBeInTheDocument()
  })

  it('shows the original and new value for each changed field, no click needed', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({ entries: [entry()], total: 1 })
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findByText('Old')).toBeInTheDocument()
  })

  it('shows only changed fields, not the full field snapshot', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({
      entries: [entry({
        fields: { name: 'T-Shirt', description: 'unchanged text' },
        changes: { name: { from: 'Old', to: 'T-Shirt' } },
      })],
      total: 1,
    })
    renderAt(<SyncLog />, '/sync-log')

    await screen.findByText('name:')
    expect(screen.queryByText('description:')).not.toBeInTheDocument()
    expect(screen.queryByText('unchanged text')).not.toBeInTheDocument()
  })

  it('shows "No changes" when a sync recorded no field diff', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({
      entries: [entry({ changes: {} })], total: 1,
    })
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findByText('No changes')).toBeInTheDocument()
  })

  it('shows the error message for a failed sync', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({
      entries: [entry({ status: 'error', error_message: 'woo unreachable', changes: {} })], total: 1,
    })
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findByText('woo unreachable')).toBeInTheDocument()
  })

  it('surfaces a fetch error', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockRejectedValue(new Error('internal server error'))
    renderAt(<SyncLog />, '/sync-log')

    expect(await screen.findByText('internal server error')).toBeInTheDocument()
  })

  it('paginates when there are more than 20 entries', async () => {
    vi.mocked(integrationsApi.listAllSyncLogs).mockImplementation(async (_token, params = {}) => {
      const page = params.page ?? 1
      return {
        entries: [entry({ id: `log-${page}`, product_name: `Product page ${page}` })],
        total: 25,
      }
    })
    renderAt(<SyncLog />, '/sync-log')

    await screen.findByText('Product page 1')
    await userEvent.click(screen.getByRole('button', { name: 'Next page' }))
    await waitFor(() => expect(screen.getByText('Product page 2')).toBeInTheDocument())
  })

  describe('Needs attention tab', () => {
    it('switches to the needs-attention view and shows only flagged listings', async () => {
      vi.mocked(integrationsApi.listSyncLogsNeedingAttention).mockResolvedValue({
        entries: [entry({ status: 'error', error_message: 'woocommerce request failed', changes: {} })], total: 1,
      })
      renderAt(<SyncLog />, '/sync-log')

      await userEvent.click(screen.getByRole('button', { name: /Needs attention/ }))

      expect(await screen.findByText('woocommerce request failed')).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Dismiss' })).toBeInTheDocument()
    })

    it('shows a resolved empty state distinct from the "All" tab', async () => {
      renderAt(<SyncLog />, '/sync-log')

      await userEvent.click(screen.getByRole('button', { name: /Needs attention/ }))

      expect(await screen.findByText(/everything's resolved/)).toBeInTheDocument()
    })

    it('retries a failed sync and refreshes the list', async () => {
      vi.mocked(integrationsApi.listSyncLogsNeedingAttention).mockResolvedValue({
        entries: [entry({ status: 'error', changes: {} })], total: 1,
      })
      vi.mocked(integrationsApi.retryFailedSync).mockResolvedValue(null)
      renderAt(<SyncLog />, '/sync-log')
      await userEvent.click(screen.getByRole('button', { name: /Needs attention/ }))
      await screen.findByRole('button', { name: 'Retry' })

      await userEvent.click(screen.getByRole('button', { name: 'Retry' }))

      expect(integrationsApi.retryFailedSync).toHaveBeenCalledWith('test-token', 'log-1')
      await waitFor(() => expect(integrationsApi.listSyncLogsNeedingAttention).toHaveBeenCalledTimes(2))
    })

    it('dismisses a failed sync and refreshes the list', async () => {
      vi.mocked(integrationsApi.listSyncLogsNeedingAttention).mockResolvedValue({
        entries: [entry({ status: 'error', changes: {} })], total: 1,
      })
      vi.mocked(integrationsApi.dismissFailedSync).mockResolvedValue(null)
      renderAt(<SyncLog />, '/sync-log')
      await userEvent.click(screen.getByRole('button', { name: /Needs attention/ }))
      await screen.findByRole('button', { name: 'Dismiss' })

      await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))

      expect(integrationsApi.dismissFailedSync).toHaveBeenCalledWith('test-token', 'log-1')
      await waitFor(() => expect(integrationsApi.listSyncLogsNeedingAttention).toHaveBeenCalledTimes(2))
    })

    it('surfaces a retry error', async () => {
      vi.mocked(integrationsApi.listSyncLogsNeedingAttention).mockResolvedValue({
        entries: [entry({ status: 'error', changes: {} })], total: 1,
      })
      vi.mocked(integrationsApi.retryFailedSync).mockRejectedValue(new Error('sync log entry not found'))
      renderAt(<SyncLog />, '/sync-log')
      await userEvent.click(screen.getByRole('button', { name: /Needs attention/ }))
      await screen.findByRole('button', { name: 'Retry' })

      await userEvent.click(screen.getByRole('button', { name: 'Retry' }))

      expect(await screen.findByText('sync log entry not found')).toBeInTheDocument()
    })

    it('does not show Retry/Dismiss actions on the "All" tab', async () => {
      vi.mocked(integrationsApi.listAllSyncLogs).mockResolvedValue({ entries: [entry()], total: 1 })
      renderAt(<SyncLog />, '/sync-log')

      await screen.findAllByText('T-Shirt')
      expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
      expect(screen.queryByRole('button', { name: 'Dismiss' })).not.toBeInTheDocument()
    })
  })
})

describe('SyncLog URLs', () => {
  it('view (?view=) and page (?page=) are read from the URL', async () => {
    renderAt(<SyncLog />, '/sync-log', '/sync-log?view=needing-attention&page=2')
    await waitFor(() => expect(integrationsApi.listSyncLogsNeedingAttention).toHaveBeenCalledWith('test-token', expect.objectContaining({ page: 2 })))
  })
})
