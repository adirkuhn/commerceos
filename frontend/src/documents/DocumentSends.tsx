import { useEffect, useState } from 'react'
import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useDateFormat } from '../format/DateFormatProvider'
import { RailSection } from './DocumentSheet'
import type { SendState } from './sendOnce'

// A document's send as the sends list shows it.
export interface DocumentSend {
  id: string
  method: 'email' | 'manual'
  scheduled_for: string | null
  sent_at: string | null
  failed_at: string | null
  cancelled_at: string | null
  waiting: boolean
  state: SendState
  recipients?: string[]
  // An invoice's UBL file went along.
  attach_ubl?: boolean
  created_at: string
}

// How a document went (or will go) to the customer: emailed, marked as
// sent, or an email planned for later that can still be cancelled. version
// changing loads the list again.
export function DocumentSends<S extends DocumentSend>({ list, cancel, version, testId }: {
  list: () => Promise<S[]>
  cancel: (sendId: string) => Promise<S>
  version?: string
  testId: string
}) {
  const { t } = useTranslation('documents')
  const { formatDateTime } = useDateFormat()
  const [sends, setSends] = useState<S[] | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    list().then(l => { if (live) setSends(l) }).catch(() => { if (live) setSends([]) })
    return () => { live = false }
  }, [version]) // eslint-disable-line react-hooks/exhaustive-deps

  async function stop(s: S) {
    setError('')
    try {
      const done = await cancel(s.id)
      setSends(all => all?.map(x => (x.id === done.id ? done : x)) ?? null)
    } catch (e) {
      setError(apiErrorText(e) ?? t('sends.cancelFailed'))
    }
  }

  const line = (s: S) => {
    if (s.waiting && s.scheduled_for) return t('sends.planned', { when: formatDateTime(s.scheduled_for), to: (s.recipients ?? []).join(', ') })
    if (s.cancelled_at) return t('sends.cancelled', { when: formatDateTime(s.cancelled_at) })
    if (s.state === 'failed') return t('sends.failed', { when: formatDateTime(s.failed_at ?? s.created_at) })
    if (s.state === 'sending') return t('sends.sending')
    if (s.state === 'unknown') return t('sends.unknown', { when: formatDateTime(s.created_at) })
    const when = formatDateTime(s.sent_at ?? s.created_at)
    if (s.method === 'manual') return t('sends.marked', { when })
    return t(s.attach_ubl ? 'sends.emailedUbl' : 'sends.emailed', { when })
  }

  if (!sends || sends.length === 0) return null
  return (
    <RailSection title={t('sends.title')}>
      <ul className="space-y-1.5" data-testid={testId}>
        {sends.map(s => (
          <li key={s.id} data-state={s.state} className={clsx('flex items-start justify-between gap-2 text-xs',
            s.state === 'failed' || s.state === 'unknown' ? 'text-danger' : 'text-ink-2')}>
            <span>{line(s)}</span>
            {s.waiting && (
              <button type="button" onClick={() => stop(s)} className="shrink-0 text-2xs font-medium text-danger hover:underline">
                {t('sends.cancel')}
              </button>
            )}
          </li>
        ))}
      </ul>
      {error && <p role="alert" className="mt-1 text-2xs text-danger">{error}</p>}
    </RailSection>
  )
}
