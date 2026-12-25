import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { backdrop, input, label, overlay, panel, primary, secondary } from '../../bank/ui'
import { Dialog } from '../../components/common/Dialog'
import { parseMinor } from '../../invoices/numbers'
import { typeInvoiceTotal } from '../../mbimport/api'
import type { InvoiceTotalCase, TypedTotal } from '../../mbimport/types'

// The right total of an imported invoice Moneybird cannot give the amounts
// of, typed from its PDF: the total incl. VAT, or with more than one VAT
// rate the total of each rate (their sum is the invoice's).
export function TypedTotalDialog({ token, invoice, onDone, onClose }: {
  token: string
  invoice: InvoiceTotalCase
  onDone: (c: InvoiceTotalCase) => void
  onClose: () => void
}) {
  const { t } = useTranslation('settings')
  const rates = invoice.vat_rates.length > 1 ? invoice.vat_rates : []
  const [total, setTotal] = useState('')
  const [perRate, setPerRate] = useState<Record<number, string>>({})
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  function typed(): TypedTotal | null {
    if (rates.length === 0) {
      const gross = parseMinor(total)
      return gross === null ? null : { gross_minor: gross }
    }
    const list = rates.map(rate => ({ vat_rate_basis_points: rate, gross_minor: parseMinor(perRate[rate] ?? '') }))
    if (list.some(r => r.gross_minor === null)) return null
    const ok = list.map(r => ({ vat_rate_basis_points: r.vat_rate_basis_points, gross_minor: r.gross_minor ?? 0 }))
    return { gross_minor: ok.reduce((sum, r) => sum + r.gross_minor, 0), rates: ok }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    const body = typed()
    if (!body) {
      setError(t('bookkeeping.importTotals.typeInvalid'))
      return
    }
    setSaving(true)
    setError('')
    try {
      onDone(await typeInvoiceTotal(token, invoice.invoice_id, body))
    } catch (err) {
      setError(apiErrorText(err) ?? t('bookkeeping.importTotals.failed'))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Dialog onClose={onClose} className={overlay} dismissible={!saving}>
      <div className={backdrop} onClick={saving ? undefined : onClose} />
      <form className={`${panel} max-w-md space-y-3`} onSubmit={submit}>
        <h3 className="text-sm font-semibold text-ink">{t('bookkeeping.importTotals.typeTitle', { number: invoice.number })}</h3>
        <p className="text-xs text-ink-3">{t('bookkeeping.importTotals.typeHint')}</p>
        {rates.length === 0 ? (
          <div>
            <label htmlFor="typed-total" className={label}>{t('bookkeeping.importTotals.typeTotal')}</label>
            <input id="typed-total" inputMode="decimal" className={input} value={total} onChange={e => setTotal(e.target.value)} autoFocus />
          </div>
        ) : rates.map(rate => (
          <div key={rate}>
            <label htmlFor={`typed-rate-${rate}`} className={label}>{t('bookkeeping.importTotals.typeRate', { rate: rate / 100 })}</label>
            <input id={`typed-rate-${rate}`} inputMode="decimal" className={input} value={perRate[rate] ?? ''}
              onChange={e => setPerRate(p => ({ ...p, [rate]: e.target.value }))} />
          </div>
        ))}
        {error && <p role="alert" className="text-xs text-danger">{error}</p>}
        <div className="flex justify-end gap-2">
          <button type="button" className={secondary} onClick={onClose} disabled={saving}>{t('bookkeeping.importTotals.cancel')}</button>
          <button type="submit" className={primary} disabled={saving}>{t('bookkeeping.importTotals.typeSave')}</button>
        </div>
      </form>
    </Dialog>
  )
}
