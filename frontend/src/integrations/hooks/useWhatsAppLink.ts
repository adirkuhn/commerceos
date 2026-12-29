import { useCallback, useEffect, useRef, useState } from 'react'
import { useAuth } from '../../auth/AuthContext'
import { useCanWrite } from '../../auth/useCanWrite'
import * as api from '../api'
import { apiErrorText } from '../../api/apiErrorText'
import type { WhatsAppLink } from '../types'

// shopNumberRule is the rule behind filling or replacing the shop's number.
export const shopNumberRule = 'integrations.connections.whatsapp_number'

// useWhatsAppLink reads a WhatsApp connection's real state from its gateway
// (#368) after the card is shown: the page never waits for the gateway.
// When nothing is saved and the gateway told the linked number, it fills
// the shop's number once (a user who may set it only); a typed number is
// never overwritten: useLinked replaces it on request.
export function useWhatsAppLink(connectionId: string, onNumberSaved: () => void) {
  const { token } = useAuth()
  const canSetNumber = useCanWrite(shopNumberRule)
  const [link, setLink] = useState<WhatsAppLink | null>(null)
  const [error, setError] = useState('')
  const [filled, setFilled] = useState(false)
  const [saving, setSaving] = useState(false)
  const triedFill = useRef(false)

  const load = useCallback(async () => {
    if (!token) return
    setError('')
    try {
      setLink(await api.getWhatsAppLink(token, connectionId))
    } catch (err) {
      setError(apiErrorText(err) ?? String(err))
    }
  }, [token, connectionId])

  useEffect(() => { void load() }, [load])

  const save = useCallback(async (number: string) => {
    setSaving(true)
    setError('')
    try {
      await api.setWhatsAppShopNumber(token ?? '', connectionId, `+${number}`)
      onNumberSaved()
      await load()
      return true
    } catch (err) {
      setError(apiErrorText(err) ?? String(err))
      return false
    } finally {
      setSaving(false)
    }
  }, [token, connectionId, onNumberSaved, load])

  useEffect(() => {
    if (!link?.can_fill || !link.linked_phone_e164 || !canSetNumber || triedFill.current) return
    triedFill.current = true
    void save(link.linked_phone_e164).then(ok => setFilled(ok))
  }, [link, canSetNumber, save])

  const useLinked = useCallback(async () => {
    if (link?.linked_phone_e164) await save(link.linked_phone_e164)
  }, [link, save])

  return { link, error, filled, saving, canSetNumber, useLinked, reload: load }
}
