// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useOrderDraftAutosave } from '../useOrderDraftAutosave'
import { createSalesOrder } from '../../api'
import type { CreateSalesOrderInput } from '../../types'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

// #222: "New order" (Sales orders) is offered for the rules of
// salesOrders.create in actionRules.json. The form saves itself as a draft
// while it is typed, and the order is then created or the draft
// discarded: against the real clients, only that action's routes.
afterEach(() => { vi.unstubAllGlobals() })

describe('New order routes', () => {
  it('saves, changes and discards its draft, and creates the order, through the routes of salesOrders.create', async () => {
    const writes = recordWrites(() => ({ id: 'd1' }))
    const content = (note: string) => ({ note } as Partial<CreateSalesOrderInput>)
    const { result, rerender } = renderHook(({ c }) => useOrderDraftAutosave({ token: 'tok', draftId: null, content: c, baseline: null }),
      { initialProps: { c: content('first') } })
    await act(async () => { await result.current.flush() })
    rerender({ c: content('second') })
    await act(async () => { await result.current.flush() })
    await act(async () => { await result.current.discard() })
    await act(async () => { await createSalesOrder('tok', { draft_id: 'd1' } as CreateSalesOrderInput) })

    expect(writes.map(w => w.split(' ')[0])).toEqual(['POST', 'PUT', 'DELETE', 'POST'])
    expectWritesCoveredBy('salesOrders.create', writes)
  })
})
