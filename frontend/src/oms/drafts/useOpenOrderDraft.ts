import { useEffect, useState } from 'react'
import { getCustomer } from '../../customers/api'
import type { Customer } from '../../customers/types'
import { listPriceList } from '../../pricelist/api'
import type { PriceListRow } from '../../pricelist/types'
import type { OrderDraft } from '../create/orderDraft'
import { getOrderDraft } from './draftsApi'
import { draftFromContent } from './orderDraftContent'
import { showApiError } from '../../components/common/errorToast'

// A saved draft order opened in the form: its lines at their products'
// current VAT rate and stock, and its customer. Null draft until loaded
// (or with no draftId); error is the failed request, for the page to word.
export function useOpenOrderDraft(token: string, draftId: string | null) {
  const [draft, setDraft] = useState<OrderDraft | null>(null)
  const [customer, setCustomer] = useState<Customer | null>(null)
  const [error, setError] = useState<unknown>(null)

  useEffect(() => {
    if (!draftId) return
    let cancelled = false
    getOrderDraft(token, draftId).then(async d => {
      const codes = [...new Set((d.content.line_items ?? []).filter(li => li.sku_id && li.sku_code).map(li => li.sku_code!))]
      const [pages, c] = await Promise.all([
        Promise.all(codes.map(code => listPriceList(token, { search: code, perPage: 20 }).then(p => p.rows))),
        d.content.customer_id ? getCustomer(token, d.content.customer_id).catch(err => { showApiError(err); return null }) : Promise.resolve(null),
      ])
      if (cancelled) return
      const rows = new Map<string, PriceListRow>(pages.flat().map(r => [r.sku_id, r]))
      setDraft(draftFromContent(d.content, rows))
      setCustomer(c)
    }).catch(err => {
      if (!cancelled) setError(err)
    })
    return () => { cancelled = true }
  }, [token, draftId])

  return { draft, customer, error }
}
