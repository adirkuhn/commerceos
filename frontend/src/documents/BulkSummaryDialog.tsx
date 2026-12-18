import i18next from 'i18next'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { Dialog } from '../components/common/Dialog'

// A document a bulk action left out, and why.
export interface BulkSkipped {
  id: string
  label: string
  reason: string
  // fix: where what kept it out is put right, when it is a setting.
  fix?: { to: string; label: string }
}

/** Why a bulk action left a document out, from its error code. */
export function bulkReason(code: string | undefined): string {
  return code && i18next.exists(`errors:${code}`) ? i18next.t(`errors:${code}` as 'errors:INTERNAL') : i18next.t('errors:INTERNAL')
}

// What a bulk action did, shown once it is done: how many were handled
// (title) and which were not, with why; each left out opens on a click.
export function BulkSummaryDialog({ title, skippedTitle, skipped, onClose, onOpen }: {
  title: string
  skippedTitle: string
  skipped: BulkSkipped[]
  onClose: () => void
  onOpen: (id: string) => void
}) {
  const { t } = useTranslation('common')
  return (
    <Dialog onClose={onClose}>
      <div className="w-full max-w-md rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-ink">{title}</h3>
        {skipped.length > 0 && (
          <>
            <p className="text-xs text-ink-3">{skippedTitle}</p>
            <ul className="max-h-64 overflow-auto divide-y divide-line/60 rounded-lg border border-line">
              {skipped.map(s => (
                <li key={s.id} className="px-3 py-2 text-xs">
                  <button type="button" onClick={() => onOpen(s.id)} className="font-medium text-accent hover:underline text-left">{s.label}</button>
                  <p className="text-ink-3">{s.reason}</p>
                  {s.fix && <Link to={s.fix.to} className="font-medium text-accent hover:underline">{s.fix.label}</Link>}
                </li>
              ))}
            </ul>
          </>
        )}
        <div className="flex justify-end pt-1">
          <button type="button" onClick={onClose} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover">{t('actions.close')}</button>
        </div>
      </div>
    </Dialog>
  )
}
