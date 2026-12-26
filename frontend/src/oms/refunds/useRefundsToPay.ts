import { useCallback, useEffect, useState } from 'react'
import i18next from 'i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { listRefundsToPay, type ListRefundsToPayParams } from '../api'
import type { RefundToPayList } from '../types'

const EMPTY: RefundToPayList = { refunds: [], total: 0, by_state: { pending: 0, by_hand: 0, failed: 0, check_by_hand: 0 } }

// The Refunds to pay list for the filters; reload reads it again keeping
// what is on screen until the answer comes.
export function useRefundsToPay(token: string, params: ListRefundsToPayParams) {
  const [list, setList] = useState<RefundToPayList>(EMPTY)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const key = JSON.stringify(params)

  const reload = useCallback(async () => {
    if (!token) return
    setError('')
    try {
      setList(await listRefundsToPay(token, JSON.parse(key) as ListRefundsToPayParams))
    } catch (err) {
      setError(apiErrorText(err) ?? i18next.t('orders:refundsToPay.loadFailed'))
    } finally {
      setLoading(false)
    }
  }, [token, key])

  useEffect(() => {
    setLoading(true)
    void reload()
  }, [reload])

  return { list, loading, error, reload }
}
