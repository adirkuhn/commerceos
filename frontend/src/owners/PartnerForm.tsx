import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { input, label, primary, secondary } from '../bank/ui'
import type { PartnerInput } from './types'

// PartnerForm: a partner's name and the days they joined and left (the
// left day only once they exist).
export function PartnerForm({ initial, withLeft, submitLabel, onSubmit, onCancel }: {
  initial: PartnerInput
  withLeft: boolean
  submitLabel: string
  onSubmit: (input: PartnerInput) => Promise<void>
  onCancel: () => void
}) {
  const { t } = useTranslation('owners')
  const [name, setName] = useState(initial.name)
  const [joined, setJoined] = useState(initial.joined_on ?? '')
  const [left, setLeft] = useState(initial.left_on ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')

  const submit = async (e: React.FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError('')
    try {
      await onSubmit({ name: name.trim(), joined_on: joined || null, left_on: left || null })
    } catch (err) {
      setError(apiErrorText(err) ?? t('failed'))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} className="space-y-3">
      <div>
        <label htmlFor="partner-name" className={label}>{t('form.name')}</label>
        <input id="partner-name" required maxLength={200} value={name} onChange={e => setName(e.target.value)} className={input} />
      </div>
      <div className="grid grid-cols-2 gap-3">
        <div>
          <label htmlFor="partner-joined" className={label}>{t('form.joined')}</label>
          <input id="partner-joined" type="date" value={joined} onChange={e => setJoined(e.target.value)} className={input} />
        </div>
        {withLeft && (
          <div>
            <label htmlFor="partner-left" className={label}>{t('form.left')}</label>
            <input id="partner-left" type="date" value={left} onChange={e => setLeft(e.target.value)} className={input} />
          </div>
        )}
      </div>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} disabled={busy} className={secondary}>{t('form.cancel')}</button>
        <button type="submit" disabled={busy || !name.trim()} className={primary}>{submitLabel}</button>
      </div>
    </form>
  )
}
