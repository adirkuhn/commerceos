import clsx from 'clsx'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import type { AutosaveStatus } from './useAutosave'

// Where an autosaved document stands, in the editor's head: waiting for
// something to be filled in, saving, saved, or not saved (with retry).
export function SaveStatus({ status, error, waiting, final, onRetry }: {
  status: AutosaveStatus
  error: unknown
  // Why the change cannot be saved yet, e.g. a half-typed line.
  waiting?: string
  // Saved over a final document rather than a draft.
  final?: boolean
  onRetry: () => void
}) {
  const { t } = useTranslation('documents')
  const base = 'text-2xs font-normal'
  if (status === 'error') {
    return (
      <span role="alert" data-testid="save-status" className={clsx(base, 'text-danger')}>
        {t('autosave.error', { reason: apiErrorText(error) ?? t('autosave.failed') })}{' '}
        <button type="button" onClick={onRetry} className="underline hover:no-underline">{t('autosave.retry')}</button>
      </span>
    )
  }
  if (waiting) return <span role="status" data-testid="save-status" className={clsx(base, 'text-warning')}>{t('autosave.waiting', { reason: waiting })}</span>
  const text = status === 'pending' ? t('autosave.pending')
    : status === 'saving' ? t('autosave.saving')
      : status === 'saved' ? (final ? t('autosave.savedFinal') : t('autosave.saved'))
        : ''
  return <span role="status" aria-live="polite" data-testid="save-status" className={clsx(base, status === 'pending' ? 'text-warning' : 'text-ink-4')}>{text}</span>
}
