import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog } from '../../components/common/Dialog'
import { apiErrorText } from '../../api/apiErrorText'
import type { VatCode } from '../../bookkeeping/types'

// Adds a sales VAT code of the shop's own from a line: a rate in percent
// (decimals allowed) and a name, suggested from the rate.
export function AddVatCodeDialog({ add, onAdded, onClose }: {
  add: (name: string, rateBasisPoints: number) => Promise<VatCode>
  onAdded: (code: VatCode) => void
  onClose: () => void
}) {
  const { t } = useTranslation('documents')
  const [rate, setRate] = useState('')
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const basisPoints = parseRate(rate)
  const suggested = basisPoints === null ? '' : t('addVat.suggestedName', { rate: rate.trim().replace('.', ',') })

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (basisPoints === null) {
      setError(t('addVat.badRate'))
      return
    }
    setBusy(true)
    setError('')
    try {
      onAdded(await add(name.trim() || suggested, basisPoints))
    } catch (err) {
      setError(apiErrorText(err) ?? t('addVat.failed'))
      setBusy(false)
    }
  }

  const field = 'w-full rounded-lg border border-line bg-surface px-2.5 py-1.5 text-sm text-ink'
  return (
    <Dialog onClose={onClose} dismissible={!busy}>
      <form onSubmit={submit} className="w-full max-w-sm rounded-xl bg-raised border border-line shadow-2xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-ink">{t('addVat.title')}</h3>
        <label className="block space-y-1">
          <span className="text-xs font-medium text-ink-2">{t('addVat.rate')}</span>
          <input inputMode="decimal" value={rate} onChange={e => setRate(e.target.value)} className={field} aria-invalid={!!error && basisPoints === null || undefined} />
        </label>
        <label className="block space-y-1">
          <span className="text-xs font-medium text-ink-2">{t('addVat.name')}</span>
          <input value={name} onChange={e => setName(e.target.value)} placeholder={suggested} maxLength={100} className={field} />
        </label>
        <p className="text-2xs text-ink-4">{t('addVat.help')}</p>
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2 pt-1">
          <button type="button" onClick={onClose} disabled={busy} className="px-3 py-1.5 rounded-lg text-xs font-medium bg-fill text-ink-2 hover:bg-hover">
            {t('addVat.cancel')}
          </button>
          <button type="submit" disabled={busy} className="px-3 py-1.5 rounded-lg bg-accent-solid text-white text-xs font-medium hover:bg-accent-solid-hover disabled:opacity-50 transition-colors">
            {t('addVat.add')}
          </button>
        </div>
      </form>
    </Dialog>
  )
}

// parseRate reads "21", "5,5" or "5.5" (percent) as basis points; null
// when it is no rate from 0 to 100 with at most two decimals.
export function parseRate(text: string): number | null {
  const m = /^(\d{1,3})(?:[.,](\d{1,2}))?$/.exec(text.trim())
  if (!m) return null
  const bp = Number(m[1]) * 100 + Number((m[2] ?? '').padEnd(2, '0'))
  return bp <= 10000 ? bp : null
}
