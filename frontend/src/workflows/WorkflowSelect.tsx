import { useTranslation } from 'react-i18next'
import { useWorkflows } from './useWorkflows'

// Picks the invoice workflow something follows; the first choice follows
// the default (null).
export function WorkflowSelect({ token, id, value, onChange, className, describedBy }: {
  token: string
  id: string
  value: string | null
  onChange: (id: string | null) => void
  className?: string
  describedBy?: string
}) {
  const { t } = useTranslation('workflows')
  const list = useWorkflows(token)
  const fallback = list.find(w => w.is_default)
  return (
    <select id={id} value={value ?? ''} onChange={e => onChange(e.target.value || null)} className={className} aria-describedby={describedBy}>
      <option value="">{t('picker.followDefault', { name: fallback?.name ?? '—' })}</option>
      {list.filter(w => !w.is_default || w.id === value).map(w => <option key={w.id} value={w.id}>{w.name}</option>)}
      {value && !list.some(w => w.id === value) && <option value={value}>…</option>}
    </select>
  )
}
