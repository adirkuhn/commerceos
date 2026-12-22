import { Ban, Mail } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useDateFormat } from '../format/DateFormatProvider'
import type { IncomingEmail } from './types'

/** The mail a document came in with: who sent it, what it was about. With
 * onIgnore (a draft without payments), its sender can be ignored from now
 * on, which deletes the draft. */
export function ReceivedEmail({ email, onIgnore }: { email: IncomingEmail; onIgnore?: () => void }) {
  const { t } = useTranslation('incoming')
  const { formatDateTime } = useDateFormat()
  return (
    <div role="note" aria-label={t('email.title')} data-testid="incoming-email"
      className="px-5 py-2 border-b border-line bg-sunken text-xs text-ink-3 flex flex-wrap items-center gap-x-4 gap-y-1">
      <span className="flex items-center gap-1.5 font-medium text-ink-2"><Mail size={13} aria-hidden />{t('email.title')}</span>
      <span><span className="text-ink-4">{t('email.from')}:</span> {email.from}</span>
      {email.subject && <span className="min-w-0 truncate"><span className="text-ink-4">{t('email.subject')}:</span> {email.subject}</span>}
      {email.received_at && <span><span className="text-ink-4">{t('email.received')}:</span> {formatDateTime(email.received_at)}</span>}
      {onIgnore && (
        <button type="button" onClick={onIgnore} data-testid="incoming-ignore-sender"
          className="ml-auto flex items-center gap-1 px-2 py-1 rounded-lg text-xs text-ink-3 hover:text-danger hover:bg-hover">
          <Ban size={12} aria-hidden /> {t('email.ignoreSender')}
        </button>
      )}
    </div>
  )
}
