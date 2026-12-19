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
  const detail = { product: { id: 'p1', name: 'Tee', has_variants: false }, variants: [] }
  const form = () => renderHook(() => useProductEditForm({
    token: 'tok', productId: null, tenantSettings: null,
    onCreate: payload => pmsApi.createProduct('tok', payload),
    onCreateSimple: payload => pmsApi.createSimpleProduct('tok', payload),
    onUpdate: payload => Promise.reject(payload),
  }))

  it('saves a simple product with its variant and SKU through the routes of products.create', async () => {
    const writes = recordWrites((method, path) => (method === 'GET' || path.endsWith('/simple') ? detail : { id: 'p1', name: 'Tee' }))
    const { result } = form()
    act(() => {
      result.current.setField('name', 'Tee')
      result.current.setSkuField('skuCode', 'TEE-1')
      result.current.setSkuField('price', '5')
    })
    await act(() => result.current.handleSave({ preventDefault: () => {} } as FormEvent))

    expect(result.current.formError).toBe('')
    expect(writes).toHaveLength(1)
    expectWritesCoveredBy('products.create', writes)
  })

  // #231: adding variants and SKUs needs their own rules, which the
  // "Add variants" switch of a new product checks.
  it('saves a product with variants through the routes of products.createWithVariants', async () => {
    const writes = recordWrites(method => (method === 'GET' ? detail : { id: 'p1', name: 'Tee' }))
    const { result } = form()
    act(() => {
      result.current.setField('name', 'Tee')
      result.current.setVariantsMode(true)
    })
    await act(() => result.current.handleSave({ preventDefault: () => {} } as FormEvent))

    expect(result.current.formError).toBe('')
    expectWritesCoveredBy('products.createWithVariants', writes)
  })
})
