// @vitest-environment jsdom
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useCollections } from '../hooks/useCollections'
import type { CollectionInput } from '../types'
import { expectWritesCoveredBy, recordWrites } from '../../test/actionWrites'

// #222: "Add collection" is offered for the rules of collections.create
// in actionRules.json; saving a new manual collection with its products,
// against the real client, calls only that action's routes.
afterEach(() => { vi.unstubAllGlobals() })

describe('Add collection routes', () => {
  it('creates a manual collection with its products through the routes of collections.create', async () => {
    const writes = recordWrites(method => (method === 'GET' ? { items: [] } : { id: 'c1', type: 'manual' }))
    const { result } = renderHook(() => useCollections('tok'))
    await waitFor(() => expect(result.current.loading).toBe(false))

    await act(async () => {
      await result.current.save(null, { name: 'Summer', type: 'manual' } as CollectionInput, ['p1', 'p2'])
    })

    // One call: the collection with its products (#231).
    expect(writes).toEqual(['POST /api/v1/collections'])
    expectWritesCoveredBy('collections.create', writes)
  })
})
