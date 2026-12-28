import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Plus, Trash2 } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { input, primary, secondary } from '../bank/ui'
import { parseMinor } from '../invoices/numbers'
import type { Correction } from './types'

interface Row { description: string; amount: string }

const toRows = (cs: Correction[]): Row[] => cs.map(c => ({ description: c.description, amount: (c.amount_minor / 100).toFixed(2) }))

/** The rows as corrections to save; null while one is not filled in right. */
export function correctionsOf(rows: Row[]): Correction[] | null {
  const out: Correction[] = []
  for (const r of rows) {
    const amount = parseMinor(r.amount)
    if (!r.description.trim() || amount === null || amount === 0) return null
    out.push({ description: r.description.trim(), amount_minor: amount })
  }
  return out
}

// CorrectionsEditor: a partner's fiscal corrections of a year, saved as a
// whole.
export function CorrectionsEditor({ corrections, canEdit, onSave }: {
  corrections: Correction[]
  canEdit: boolean
  onSave: (cs: Correction[]) => Promise<void>
}) {
  const { t } = useTranslation('owners')
  const [rows, setRows] = useState<Row[]>(() => toRows(corrections))
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState(false)

  const edit = (i: number, field: keyof Row, value: string) => {
    setSaved(false)
    setRows(rs => rs.map((r, j) => (j === i ? { ...r, [field]: value } : r)))
  }
  const valid = correctionsOf(rows)
  const save = async () => {
    if (!valid) return
    setBusy(true)
    setError('')
    try {
      await onSave(valid)
      setSaved(true)
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }

  if (!canEdit && rows.length === 0) return <p className="text-ink-4">{t('incomeTax.noCorrections')}</p>
  return (
    <div className="space-y-2">
      {rows.map((r, i) => (
        <div key={i} className="flex items-center gap-2">
          <input aria-label={t('incomeTax.correctionDescription', { n: i + 1 })} value={r.description} maxLength={200} disabled={!canEdit}
            onChange={e => edit(i, 'description', e.target.value)} className={`${input} flex-1`} placeholder={t('incomeTax.correctionPlaceholder')} />
          <input aria-label={t('incomeTax.correctionAmount', { n: i + 1 })} value={r.amount} inputMode="decimal" disabled={!canEdit}
            onChange={e => edit(i, 'amount', e.target.value)} className={`${input} w-32 text-right tabular-nums`} />
          {canEdit && (
            <button type="button" onClick={() => { setSaved(false); setRows(rs => rs.filter((_, j) => j !== i)) }} className={secondary}
              aria-label={t('incomeTax.removeCorrection', { n: i + 1 })}><Trash2 size={13} /></button>
          )}
        </div>
      ))}
      {error && <p role="alert" className="text-danger">{error}</p>}
      {canEdit && (
        <div className="flex items-center gap-2">
          <button type="button" onClick={() => { setSaved(false); setRows(rs => [...rs, { description: '', amount: '' }]) }}
            disabled={rows.length >= 20} className={secondary}><Plus size={13} /> {t('incomeTax.addCorrection')}</button>
          {saved && <span role="status" className="text-ink-3">{t('incomeTax.correctionsSaved')}</span>}
          <button type="button" onClick={save} disabled={busy || !valid} className={`${primary} ml-auto`}>{t('incomeTax.saveCorrections')}</button>
        </div>
      )}
    </div>
  )
}
