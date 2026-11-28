import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { listLayouts } from './api'
import type { Layout } from './types'

// The layout a document prints in: one of the shop's, or (empty) the
// shop's default. Shows nothing while the shop has fewer than two -- there
// is nothing to choose.
export function LayoutPicker({ token, value, onChange, id = 'document-layout' }: {
  token: string
  value: string | null
  onChange: (id: string | null) => void
  id?: string
}) {
  const { t } = useTranslation('layouts')
  const [layouts, setLayouts] = useState<Layout[]>([])
  useEffect(() => {
    let live = true
    listLayouts(token).then(l => { if (live) setLayouts(l) }).catch(() => {})
    return () => { live = false }
  }, [token])

  if (layouts.length < 2 && !value) return null
  return (
    <div>
      <label htmlFor={id} className="block text-2xs font-medium text-ink-4 mb-1">{t('picker')}</label>
      <select id={id} value={value ?? ''} onChange={e => onChange(e.target.value || null)}
        className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus">
        <option value="">{t('shopDefault')}</option>
        {layouts.map(l => <option key={l.id} value={l.id}>{l.name}</option>)}
      </select>
    </div>
  )
}
