import { useCallback, useEffect, useState } from 'react'
import i18next from 'i18next'
import * as api from './api'
import type { Handover, HandoverPackage, HandoverPackages } from './types'
import { apiErrorText } from '../api/apiErrorText'
import { playErrorSound } from '../scanner/errorSound'
import { startOfToday } from './handlers'

export const READY_PER_PAGE = 20

interface Options {
  token: string
  handler: string
  search: string
  page: number
}

// One handler's handover desk: the packages ready for it, the ones put in
// this handover (scanned or picked from the list), today's handovers, and
// confirming. A refused scan opens a blocking alert with the error sound.
export function useHandover({ token, handler, search, page }: Options) {
  const [ready, setReady] = useState<HandoverPackages | null>(null)
  const [readyError, setReadyError] = useState('')
  const [today, setToday] = useState<Handover[]>([])
  const [basket, setBasket] = useState<HandoverPackage[]>([])
  const [scanError, setScanError] = useState<string | null>(null)
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)
  const [confirmError, setConfirmError] = useState('')
  const [confirmed, setConfirmed] = useState<Handover | null>(null)
  const [version, setVersion] = useState(0)

  useEffect(() => {
    if (!token) return
    let cancelled = false
    setReadyError('')
    api.listReady(token, { handler, q: search, page, perPage: READY_PER_PAGE })
      .then(r => { if (!cancelled) setReady(r) })
      .catch(err => { if (!cancelled) setReadyError(apiErrorText(err) ?? i18next.t('shipping:handover.loadFailed')) })
    api.listHandovers(token, startOfToday(), handler)
      .then(list => { if (!cancelled) setToday(list) })
      .catch(err => { if (!cancelled) setReadyError(apiErrorText(err) ?? i18next.t('shipping:handover.loadFailed')) })
    return () => { cancelled = true }
  }, [token, handler, search, page, version])

  // A new handler starts an empty handover.
  useEffect(() => {
    setBasket([])
    setConfirmed(null)
    setNotice('')
  }, [handler])

  const add = useCallback((p: HandoverPackage) => {
    setConfirmed(null)
    setBasket(b => {
      if (b.some(x => x.shipment_id === p.shipment_id)) {
        setNotice(i18next.t('shipping:handover.alreadyAdded', { number: p.order_number }))
        return b
      }
      setNotice(i18next.t('shipping:handover.added', { number: p.order_number }))
      return [p, ...b]
    })
  }, [])

  const remove = useCallback((shipmentId: string) => setBasket(b => b.filter(x => x.shipment_id !== shipmentId)), [])

  const scan = useCallback(async (code: string) => {
    const trimmed = code.trim()
    if (!trimmed) return false
    try {
      add(await api.scanPackage(token, handler, trimmed))
      return true
    } catch (err) {
      playErrorSound()
      setScanError(apiErrorText(err) ?? i18next.t('shipping:handover.scanFailed'))
      return false
    }
  }, [token, handler, add])

  const confirm = useCallback(async () => {
    if (basket.length === 0) return
    setBusy(true)
    setConfirmError('')
    try {
      const done = await api.confirmHandover(token, handler, basket.map(p => p.shipment_id))
      setConfirmed(done)
      setBasket([])
      setNotice('')
      setVersion(v => v + 1)
    } catch (err) {
      setConfirmError(apiErrorText(err) ?? i18next.t('shipping:handover.confirmFailed'))
    } finally {
      setBusy(false)
    }
  }, [token, handler, basket])

  const inBasket = useCallback((shipmentId: string) => basket.some(p => p.shipment_id === shipmentId), [basket])

  return {
    ready, readyError, today, basket, inBasket, add, remove, scan, scanError, dismissScanError: () => setScanError(null),
    notice, confirm, busy, confirmError, confirmed,
  }
}
