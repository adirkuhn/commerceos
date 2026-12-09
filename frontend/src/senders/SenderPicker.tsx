import { useState } from 'react'
import { Pencil } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useSenderIdentities } from './useSenderIdentities'

// Who a document or workflow goes out as: one of the shop's sender
// identities, or (empty) what it follows -- its workflow's, or the company
// profile. A pick is saved at once. A fixed document (issued, final) shows
// the sender it went out with and cannot change it.
export function SenderPicker({ token, value, onSave, emptyLabel, fixed = false, disabled = false, id = 'sender-identity' }: {
  token: string
  value: string | null
  onSave: (identityId: string | null) => Promise<void>
  /** What the empty choice is: "Follows its workflow" or "Company profile". */
  emptyLabel: string
  fixed?: boolean
  disabled?: boolean
  id?: string
}) {
  const { t } = useTranslation('senders')
  const { identities } = useSenderIdentities(token)
  const [current, setCurrent] = useState<string | null>(value)
  const [shown, setShown] = useState<string | null>(value)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  // A new value from outside (the document reloaded) replaces what was shown.
  if (value !== current) {
    setCurrent(value)
    setShown(value)
  }

  async function change(next: string | null) {
    const before = shown
    setShown(next)
    setSaving(true)
    setError('')
    try {
      await onSave(next)
    } catch (e) {
      setShown(before)
      setError(apiErrorText(e) ?? t('picker.failed'))
    } finally {
      setSaving(false)
    }
  }

  // Archived identities are offered only when already picked.
  const options = identities.filter(i => !i.archived_at || i.id === shown)
  return (
    <div>
      <div className="flex items-center justify-between mb-1">
        <label htmlFor={id} className="text-2xs font-medium text-ink-4">{t('picker.label')}</label>
        <Link to="/settings/senders" className="flex items-center gap-1 text-2xs text-accent hover:underline">
          <Pencil size={10} /> {identities.length ? t('picker.manage') : t('picker.add')}
        </Link>
      </div>
      <select id={id} value={shown ?? ''} disabled={disabled || fixed || saving} onChange={e => void change(e.target.value || null)}
        className="w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-50">
        <option value="">{emptyLabel}</option>
        {options.map(i => (
          <option key={i.id} value={i.id}>{i.archived_at ? t('picker.archivedName', { name: i.trading_name }) : i.trading_name}</option>
        ))}
      </select>
      {fixed && <p className="mt-1 text-2xs text-ink-4">{t('picker.fixed')}</p>}
      {error && <p role="alert" className="mt-1 text-2xs text-danger">{error}</p>}
    </div>
  )
}
