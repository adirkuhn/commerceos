// @vitest-environment jsdom
import { renderHook, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

vi.mock('../../../scanner/api', () => ({ getPackingSession: vi.fn() }))

import * as scannerApi from '../../../scanner/api'
import type { PackingSessionDetail } from '../../../scanner/types'
import { usePackedSession } from '../usePackedSession'

beforeEach(() => vi.clearAllMocks())

describe('usePackedSession', () => {
  it('reads the session and counts its scans', async () => {
    vi.mocked(scannerApi.getPackingSession).mockResolvedValue({
      session: { id: 'ps' }, line_items: [{ id: 'a', name: 'Gouda', quantity: 1 }],
      scans: [{ id: '1', action_type: 'pack', line_item_id: 'a', quantity: 1 }],
    } as unknown as PackingSessionDetail)

    const { result } = renderHook(() => usePackedSession('t', 'ps'))

    await waitFor(() => expect(result.current.scans?.lines).toEqual([{ id: 'a', name: 'Gouda', ordered: 1, scanned: 1 }]))
    expect(scannerApi.getPackingSession).toHaveBeenCalledWith('t', 'ps')
  })

  it('reports a session that could not be read', async () => {
    vi.mocked(scannerApi.getPackingSession).mockRejectedValue(new Error('gone'))
    const { result } = renderHook(() => usePackedSession('t', 'ps'))
    await waitFor(() => expect(result.current.error).toBe('gone'))
    expect(result.current.scans).toBeNull()
  })
})
