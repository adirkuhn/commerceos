// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { useBolOfferLinks } from '../useBolOfferLinks'

vi.mock('../../../integrations/api', () => ({ listBolOfferLinks: vi.fn() }))
import * as integrationsApi from '../../../integrations/api'

beforeEach(() => { vi.clearAllMocks() })

describe('useBolOfferLinks', () => {
  it('loads the links and reloads on demand', async () => {
    vi.mocked(integrationsApi.listBolOfferLinks).mockResolvedValue([{ sku_code: 'W-1', ean: '', state: 'not_linked', offer_ean_products: [] }])
    const { result } = renderHook(() => useBolOfferLinks('tok', 'conn-1', 'prod-1'))
    await waitFor(() => expect(result.current.loading).toBe(false))
    expect(result.current.links).toHaveLength(1)
    expect(integrationsApi.listBolOfferLinks).toHaveBeenCalledWith('tok', 'conn-1', 'prod-1')

    act(() => result.current.reload())
    await waitFor(() => expect(integrationsApi.listBolOfferLinks).toHaveBeenCalledTimes(2))
  })

  it('keeps the error', async () => {
    vi.mocked(integrationsApi.listBolOfferLinks).mockRejectedValue(new Error('boom'))
    const { result } = renderHook(() => useBolOfferLinks('tok', 'conn-1', 'prod-1'))
    await waitFor(() => expect(result.current.error).toBe('boom'))
  })
})
