import { useEffect, useState } from 'react'
import { Pencil } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { listLayouts } from './api'
import type { Layout, LayoutKind } from './types'
import { showApiError } from '../components/common/errorToast'

// The layout a document prints in: one of its type's layouts, or (empty)
// the type's default -- with the way to the layouts beside it.
export function LayoutPicker({ token, kind, value, onChange, id = 'document-layout', disabled }: {
  token: string
  kind: LayoutKind
  value: string | null
  onChange: (id: string | null) => void
  id?: string
  disabled?: boolean
}) {
  const { t } = useTranslation('layouts')
  const [layouts, setLayouts] = useState<Layout[]>([])
  useEffect(() => {
    let live = true
    listLayouts(token).then(l => { if (live) setLayouts(l.filter(x => x.kind === kind)) }).catch(showApiError)
    return () => { live = false }
  }, [token, kind])

  const standard = layouts.find(l => l.is_default)
  return (
    <div>
      <div className="flex items-center justify-between mb-1">
        <label htmlFor={id} className="text-2xs font-medium text-ink-4">{t('picker')}</label>
        <Link to="/settings/layouts" className="flex items-center gap-1 text-2xs text-accent hover:underline">
          <Pencil size={10} /> {layouts.length ? t('editLayouts') : t('makeLayout')}
        </Link>
      </div>
      <select id={id} value={value ?? ''} disabled={disabled} onChange={e => onChange(e.target.value || null)}
        className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-50">
        <option value="">{t('defaultNamed', { name: standard?.name ?? t('standard') })}</option>
        {layouts.filter(l => !l.is_default || l.id === value).map(l => <option key={l.id} value={l.id}>{l.name}</option>)}
      </select>
    </div>
  )
}
