// @vitest-environment jsdom
import { act, renderHook } from '@testing-library/react'
import type { FormEvent } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useProductEditForm } from '../useProductEditForm'
import * as pmsApi from '../../api'
import { expectWritesCoveredBy, recordWrites } from '../../../test/actionWrites'

// #222: "New product" (Products) is offered for the rules of
// products.create in actionRules.json; saving a simple product with its
// SKU, against the real pms client, calls only that action's routes.
afterEach(() => { vi.unstubAllGlobals() })

describe('New product routes', () => {
  it('saves a simple product with its variant and SKU through the routes of products.create', async () => {
    const writes = recordWrites((method, path) => {
      if (method === 'GET') return { product: { id: 'p1', name: 'Tee', has_variants: false }, variants: [] }
      if (path.endsWith('/variants')) return { id: 'v1' }
      if (path.endsWith('/skus')) return { id: 's1' }
      return { id: 'p1', name: 'Tee' }
    })
    const { result } = renderHook(() => useProductEditForm({
      token: 'tok', productId: null, tenantSettings: null,
      onCreate: payload => pmsApi.createProduct('tok', payload), onUpdate: payload => Promise.reject(payload),
    }))
    act(() => {
      result.current.setField('name', 'Tee')
      result.current.setSkuField('skuCode', 'TEE-1')
      result.current.setSkuField('price', '5')
    })
    await act(() => result.current.handleSave({ preventDefault: () => {} } as FormEvent))

    expect(result.current.formError).toBe('')
    expect(writes).toHaveLength(3)
    expectWritesCoveredBy('products.create', writes)
  })
})
