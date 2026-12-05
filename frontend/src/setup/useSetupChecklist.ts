import i18next from 'i18next'
import { useCallback, useEffect, useRef, useState } from 'react'
import { apiErrorText } from '../api/apiErrorText'
import { getSetupChecklist } from './api'
import { notifySetupChanged, onSetupChanged } from './events'
import type { SetupChecklist } from './types'

// The shop's set-up checklist, loaded on its own and again whenever a
// set-up change is announced. Nothing loads while enabled is false.
export function useSetupChecklist(token: string, enabled: boolean) {
  const [data, setData] = useState<SetupChecklist | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const self = useRef({})

  const load = useCallback(() => {
    if (!token || !enabled) return () => {}
    let cancelled = false
    getSetupChecklist(token)
      .then(d => { if (!cancelled) { setData(d); setError(null) } })
      .catch((e: unknown) => { if (!cancelled) setError(apiErrorText(e) ?? i18next.t('setup:errors.load')) })
    return () => { cancelled = true }
  }, [token, enabled])

  useEffect(() => {
    let stop = load()
    const off = onSetupChanged(() => { stop(); stop = load() }, self.current)
    return () => { stop(); off() }
  }, [load])

  // run makes a change; its answer is the new checklist, and everyone
  // else showing set-up state is told to look again.
  const run = useCallback(async (change: () => Promise<SetupChecklist | unknown>) => {
    setBusy(true)
    setError(null)
    try {
      const next = await change()
      if (next && typeof next === 'object' && 'items' in next) {
        setData(next as SetupChecklist)
        notifySetupChanged(self.current)
      } else {
        // A change elsewhere (the timezone): everyone, this one too, looks again.
        notifySetupChanged()
      }
    } catch (e) {
      setError(apiErrorText(e) ?? i18next.t('setup:errors.save'))
    } finally {
      setBusy(false)
    }
  }, [])

  return { data, error, busy, run }
}
