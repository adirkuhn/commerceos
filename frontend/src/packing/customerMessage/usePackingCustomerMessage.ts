import { useEffect, useState } from 'react'
import i18next from 'i18next'
import * as packingApi from '../../scanner/api'
import type { PackingCustomerMessageChoice, PackingCustomerMessagePreview } from '../../scanner/types'
import { apiErrorText } from '../../api/apiErrorText'

// The note is the customer's to read: the same limit as the server's.
export const MAX_CUSTOMER_NOTE = 500
const PREVIEW_DELAY_MS = 400

export interface PackingCustomerMessage {
  preview: PackingCustomerMessagePreview | null
  loading: boolean
  error: string
  // The message can go: a rule, an enabled template and a recipient.
  ready: boolean
  send: boolean
  setSend: (send: boolean) => void
  note: string
  setNote: (note: string) => void
  // What complete-packing sends; undefined leaves it to the order's default.
  choice: () => PackingCustomerMessageChoice | undefined
}

// "Message the customer" on the review screen (#297): previews the message
// finishing would send about what packing refunds and replaces, with the
// shop's template, and holds staff's choice. On by default when the
// message can go, off for Bol orders (the server says, default_on).
// enabled is false with nothing refunded or replaced: no call at all.
export function usePackingCustomerMessage(token: string, sessionId: string, enabled: boolean): PackingCustomerMessage {
  const [preview, setPreview] = useState<PackingCustomerMessagePreview | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')
  const [chosen, setChosen] = useState<boolean | null>(null)
  const [note, setNote] = useState('')

  useEffect(() => {
    if (!enabled || !token) return
    let live = true
    const timer = setTimeout(() => {
      setLoading(true)
      Promise.resolve()
        .then(() => packingApi.previewPackingCustomerMessage(token, sessionId, note.slice(0, MAX_CUSTOMER_NOTE)))
        .then(p => { if (live) { setPreview(p); setError('') } })
        .catch(err => { if (live) setError(apiErrorText(err) ?? i18next.t('packing:customerMessage.previewFailed')) })
        .finally(() => { if (live) setLoading(false) })
    }, note ? PREVIEW_DELAY_MS : 0)
    return () => { live = false; clearTimeout(timer) }
  }, [token, sessionId, enabled, note])

  const ready = preview?.message?.state === 'ready'
  const send = ready && (chosen ?? !!preview?.default_on)
  return {
    preview: enabled ? preview : null, loading, error, ready, send, setSend: setChosen, note, setNote,
    choice: () => {
      if (!enabled || !preview || preview.change_kind === 'none') return undefined
      // A message that can't go is off: "Refund under review" still tells
      // the customer about the refund.
      return { send, note: send ? note.trim().slice(0, MAX_CUSTOMER_NOTE) : '' }
    },
  }
}
