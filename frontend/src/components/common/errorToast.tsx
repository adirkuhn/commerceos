import { X } from 'lucide-react'
import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import i18next from 'i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { CodedApiError } from '../../api/codedApiError'

// The shared error toast: a request whose failure has no place on the page
// (a list for a picker, a side panel, a background refresh) still tells the
// user it failed, instead of leaving an empty screen. Pass showApiError to
// .catch; a page that has a place for the error shows it inline instead.

type Listener = (message: string) => void

const listeners = new Set<Listener>()

// showError shows message in the error toast.
export function showError(message: string): void {
  listeners.forEach(l => l(message))
}

// showApiError shows what a failed request said, or a plain "could not
// load" when it said nothing. Made to be passed to .catch. A module the
// shop turned off (MODULE_OFF) is not an error: what it would add to the
// page is simply not there.
export function showApiError(err: unknown): void {
  if (err instanceof CodedApiError && err.code === 'MODULE_OFF') return
  showError(apiErrorText(err) ?? i18next.t('common:errorToast.loadFailed'))
}

const SHOWN_MS = 8000

// ErrorToasts shows the errors raised by showError, each once, at the
// bottom right; each goes away after a while or when dismissed.
export function ErrorToasts() {
  const { t } = useTranslation('common')
  const [messages, setMessages] = useState<string[]>([])

  useEffect(() => {
    const timers = new Set<ReturnType<typeof setTimeout>>()
    const listener: Listener = message => {
      setMessages(ms => (ms.includes(message) ? ms : [...ms, message]))
      const timer = setTimeout(() => {
        timers.delete(timer)
        setMessages(ms => ms.filter(m => m !== message))
      }, SHOWN_MS)
      timers.add(timer)
    }
    listeners.add(listener)
    return () => {
      listeners.delete(listener)
      timers.forEach(clearTimeout)
    }
  }, [])

  if (messages.length === 0) return null
  return (
    <div className="fixed bottom-4 right-4 z-50 flex flex-col gap-2 max-w-sm">
      {messages.map(m => (
        <div key={m} role="alert" className="flex items-start gap-3 rounded-lg bg-raised border border-line shadow-lg px-4 py-3">
          <p className="text-xs text-danger flex-1">{m}</p>
          <button
            type="button" aria-label={t('errorToast.dismiss')}
            onClick={() => setMessages(ms => ms.filter(x => x !== m))}
            className="text-ink-4 hover:text-ink-2"
          >
            <X size={14} />
          </button>
        </div>
      ))}
    </div>
  )
}
