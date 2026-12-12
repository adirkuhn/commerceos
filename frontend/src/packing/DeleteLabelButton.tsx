import { useTranslation } from 'react-i18next'
import { Trash2 } from 'lucide-react'

interface Props {
  onClick: () => void
  busy: boolean
  className: string
}

// Delete label, next to Print label: asks first, see shipping/useDeleteLabel.
export function DeleteLabelButton({ onClick, busy, className }: Props) {
  const { t } = useTranslation('shipping')
  return (
    <button type="button" onClick={onClick} disabled={busy} className={className} data-testid="delete-label">
      <Trash2 size={13} aria-hidden className="inline -mt-0.5 mr-1" />
      {busy ? t('deleteLabel.deleting') : t('deleteLabel.button')}
    </button>
  )
}

// What the delete did ("Label cancelled.") or why it failed.
export function DeleteLabelOutcome({ outcome, error }: { outcome: string; error: string }) {
  if (error) return <p role="alert" className="text-2xs text-danger">{error}</p>
  if (outcome) return <p role="status" className="text-2xs text-ink-3">{outcome}</p>
  return null
}
