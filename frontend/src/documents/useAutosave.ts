import { useCallback, useEffect, useRef, useState } from 'react'
import { showApiError } from '../components/common/errorToast'

export type AutosaveStatus = 'idle' | 'pending' | 'saving' | 'saved' | 'error'

// Saves a document as it is edited: a change is saved once typing stops
// for `delay` ms. value null means "nothing to save yet" (an empty new
// document, or a half-typed line); baseline is the content as last
// loaded, so loading a document is not a change. Saves never overlap --
// what changed during a save is saved right after it. flush() saves now
// and resolves when everything is saved (before issuing or confirming);
// leaving the editor saves what is still waiting, unless cancel() threw
// the document away.
export function useAutosave<T>({ value, baseline, save, delay = 800 }: {
  value: T | null
  baseline: string | null
  save: (value: T) => Promise<void>
  delay?: number
}) {
  const key = value === null ? null : JSON.stringify(value)
  const savedKey = useRef<string | null>(baseline)
  const latest = useRef({ value, key, save })
  latest.current = { value, key, save }
  const inflight = useRef<Promise<void> | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  const [status, setStatus] = useState<AutosaveStatus>('idle')
  const [error, setError] = useState<unknown>(null)
  const cancelled = useRef(false)

  const lastBaseline = useRef(baseline)
  if (lastBaseline.current !== baseline) {
    lastBaseline.current = baseline
    savedKey.current = baseline
  }

  const run = useCallback(async () => {
    for (;;) {
      const { value: v, key: k, save: s } = latest.current
      if (v === null || k === savedKey.current) break
      setStatus('saving')
      try {
        await s(v)
      } catch (e) {
        setError(e)
        setStatus('error')
        throw e
      }
      savedKey.current = k
      setError(null)
    }
    setStatus(s => (s === 'saving' ? 'saved' : s))
  }, [])

  const start = useCallback((): Promise<void> => {
    if (timer.current) {
      clearTimeout(timer.current)
      timer.current = null
    }
    if (!inflight.current) {
      inflight.current = run().finally(() => { inflight.current = null })
    }
    return inflight.current
  }, [run])

  useEffect(() => {
    if (key === null || key === savedKey.current) return
    if (!inflight.current) setStatus('pending')
    timer.current = setTimeout(() => { start().catch(() => { /* run() keeps the error for SaveStatus */ }) }, delay)
    return () => {
      if (timer.current) clearTimeout(timer.current)
    }
  }, [key, delay, start])

  // Leaving the page with a change not yet saved asks first.
  const unsaved = status === 'pending' || status === 'saving'
  useEffect(() => {
    if (!unsaved) return
    const warn = (e: BeforeUnloadEvent) => { e.preventDefault() }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [unsaved])

  // Leaving the editor saves what is still waiting.
  useEffect(() => () => {
    const { key: k, value: v } = latest.current
    if (v !== null && k !== savedKey.current && !cancelled.current) start().catch(showApiError)
  }, [start])

  // Drops what is waiting (the document is being thrown away).
  const cancel = useCallback(async () => {
    cancelled.current = true
    if (timer.current) clearTimeout(timer.current)
    if (inflight.current) await inflight.current.catch(() => { /* the document is thrown away: its save no longer matters */ })
  }, [])

  const flush = useCallback(async () => {
    // A save already running may be for older content: wait for it, then
    // save whatever is left.
    if (inflight.current) await inflight.current
    await start()
  }, [start])

  return { status, error, flush, cancel }
}
