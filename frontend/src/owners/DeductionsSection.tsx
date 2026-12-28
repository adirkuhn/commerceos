import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { CopyAmount } from './CopyAmount'
import type { PartnerFacts, PartnerTax, TaxParams } from './types'

function Row({ label, minor, currency, strong }: { label: string; minor: number; currency: string; strong?: boolean }) {
  return (
    <div className={`flex items-center gap-3 py-1 ${strong ? 'font-semibold border-t border-line pt-2' : ''}`}>
      <span className="text-ink-3">{label}</span>
      <span className="ml-auto"><CopyAmount minor={minor} currency={currency} label={label} /></span>
    </div>
  )
}

// DeductionsSection: from a partner's profit to their taxable profit
// from the business (#334 phase 3), with what they say about their year.
export function DeductionsSection({ p, params, currency, canEdit, onFacts }: {
  p: PartnerTax
  params: TaxParams
  currency: string
  canEdit: boolean
  onFacts: (f: PartnerFacts) => Promise<void>
}) {
  const { t } = useTranslation('owners')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  // The ticks show at once; the saved ones come back with the page, and
  // a failed save puts them back.
  const [facts, setFacts] = useState(p.facts)
  useEffect(() => { setFacts(p.facts) }, [p.facts])
  const d = p.deductions
  const set = async (f: PartnerFacts) => {
    const before = facts
    setFacts(f)
    setBusy(true)
    setError('')
    try {
      await onFacts(f)
    } catch (e) {
      setFacts(before)
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-labelledby="tax-deductions" className="rounded-xl border border-line bg-raised p-3 space-y-1">
      <h2 id="tax-deductions" className="text-xs font-semibold text-ink mb-1">{t('incomeTax.deductions')}</h2>
      <div className="flex flex-wrap gap-4 pb-2">
        <label className="flex items-center gap-2 text-ink-2">
          <input type="checkbox" checked={facts.meets_hours} disabled={!canEdit || busy}
            onChange={e => set({ ...facts, meets_hours: e.target.checked })} />
          {t('incomeTax.meetsHours', { hours: params.hours_criterion })}
        </label>
        <label className="flex items-center gap-2 text-ink-2">
          <input type="checkbox" checked={facts.starter} disabled={!canEdit || busy}
            onChange={e => set({ ...facts, starter: e.target.checked })} />
          {t('incomeTax.starter')}
        </label>
      </div>
      {error && <p role="alert" className="text-danger">{error}</p>}
      <Row label={t('incomeTax.profitBeforeKIA')} minor={p.profit_minor} currency={currency} />
      <Row label={t('incomeTax.kiaShare')} minor={-d.kia_minor} currency={currency} />
      <Row label={t('incomeTax.profitAfterKIA')} minor={d.profit_minor} currency={currency} strong />
      <Row label={t('incomeTax.selfEmployed')} minor={-d.self_employed_minor} currency={currency} />
      <Row label={t('incomeTax.starterDeduction')} minor={-d.starter_minor} currency={currency} />
      <Row label={t('incomeTax.smeExemption', { percent: (params.sme_exemption_basis_points / 100).toFixed(2) })} minor={-d.sme_exemption_minor} currency={currency} />
      <Row label={t('incomeTax.taxable')} minor={d.taxable_minor} currency={currency} strong />
      {d.hours_not_met && <p className="text-2xs text-ink-4 pt-1">{t('incomeTax.hoursNotMet')}</p>}
      {d.self_employed_capped && <p className="text-2xs text-warning pt-1">{t('incomeTax.selfEmployedCapped')}</p>}
    </section>
  )
}
