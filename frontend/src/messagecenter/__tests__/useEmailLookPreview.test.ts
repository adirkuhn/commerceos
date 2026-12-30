// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../api', () => ({
  listMessageTemplateDefaults: vi.fn(),
  previewMessageTemplate: vi.fn(),
}))
import * as api from '../api'
import { useEmailLookPreview } from '../hooks/useEmailLookPreview'

const outForDelivery = {
  key: 'shipment_out_for_delivery', trigger_subject: 'shipping.shipment.stage_reached' as const, name: 'Out for delivery', description: '',
  category: 'tracking' as const, channels: ['email' as const], subject: 'S', body: 'B', text_body: 'T', text_language: 'nl',
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(api.listMessageTemplateDefaults).mockResolvedValue([outForDelivery])
  vi.mocked(api.previewMessageTemplate).mockResolvedValue({ subject: 's', html: '<p>ok</p>', text: 't' })
})

// #387: the email look previews a built-in email with the colour being tried.
describe('useEmailLookPreview', () => {
  it('renders the built-in "Out for delivery" in the shop’s language with the colour', async () => {
    const { result } = renderHook(() => useEmailLookPreview('tok', '#ffd60a', '', true))
    await waitFor(() => expect(result.current.html).toBe('<p>ok</p>'))
    expect(api.previewMessageTemplate).toHaveBeenCalledWith('tok', {
      trigger_subject: 'shipping.shipment.stage_reached', subject: 'S', body: 'B', text_body: 'T', language: 'nl', brand_color: '#ffd60a',
    })
  })

  it('asks nothing for an unfinished colour or when switched off', async () => {
    renderHook(() => useEmailLookPreview('tok', '#ffd', '', true))
    renderHook(() => useEmailLookPreview('tok', '#ffd60a', '', false))
    await new Promise(r => setTimeout(r, 400))
    expect(api.previewMessageTemplate).not.toHaveBeenCalled()
  })

  it('tells a failed preview', async () => {
    vi.mocked(api.previewMessageTemplate).mockRejectedValue(new Error('down'))
    const { result } = renderHook(() => useEmailLookPreview('tok', '', '', true))
    await waitFor(() => expect(result.current.error).not.toBe(''))
  })
})
