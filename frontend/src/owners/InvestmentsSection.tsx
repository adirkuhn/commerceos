import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../api/apiErrorText'
import { EntityLink } from '../entities/EntityLink'
import { Money } from '../format/amountVisibility'
import { taxFiguresPath } from './ownersPaths'
import type { IncomeTax } from './types'

// InvestmentsSection: the year's tax figures in short, and its assets
// bought for the KIA, each one the owners may leave out.
export function InvestmentsSection({ tax, currency, canEdit, onExclude }: {
  tax: IncomeTax
  currency: string
  canEdit: boolean
  onExclude: (excludedAssetIds: string[]) => Promise<void>
}) {
  const { t } = useTranslation('owners')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const p = tax.params
  // The ticks show at once; the saved ones come back with the page, and
  // a failed save puts them back.
  const saved = tax.kia.assets.filter(a => a.not_counted === 'excluded').map(a => a.asset_id)
  const savedKey = saved.join(',')
  const [excluded, setExcluded] = useState(saved)
  useEffect(() => { setExcluded(savedKey ? savedKey.split(',') : []) }, [savedKey])
  const toggle = async (id: string, out: boolean) => {
    const before = excluded
    const next = out ? [...excluded, id] : excluded.filter(x => x !== id)
    setExcluded(next)
    setBusy(true)
    setError('')
    try {
      await onExclude(next)
    } catch (e) {
      setExcluded(before)
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }
  return (
    <section aria-labelledby="tax-investments" className="rounded-xl border border-line bg-raised p-3 space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <h2 id="tax-investments" className="text-xs font-semibold text-ink">{t('incomeTax.figures', { year: p.year })}</h2>
        <span className={`text-2xs ${p.source === 'estimated' ? 'text-warning' : 'text-ink-4'}`}>{t(`incomeTax.source.${p.source}`)}</span>
        <Link to={taxFiguresPath(tax.year_id)} className="ml-auto text-accent hover:underline">{t('incomeTax.checkFigures')}</Link>
      </div>
      <div>
        <h3 className="text-2xs font-semibold text-ink-4 caps-label mb-1">{t('incomeTax.kia')}</h3>
        <p className="text-2xs text-ink-4 mb-2">{t('incomeTax.kiaHint', { min: (p.kia_min_asset_minor / 100).toFixed(0) })}</p>
        {error && <p role="alert" className="text-danger">{error}</p>}
        {tax.kia.assets.length === 0 ? <p className="text-ink-3">{t('incomeTax.noInvestments')}</p> : (
          <ul aria-label={t('incomeTax.kia')} className="divide-y divide-line">
            {tax.kia.assets.map(a => (
              <li key={a.asset_id} className="flex items-center gap-3 py-1.5">
                <EntityLink type="fixed-asset" id={a.asset_id} className="text-accent hover:underline">{a.name}</EntityLink>
                {a.not_counted === 'below_minimum' && <span className="text-2xs text-ink-4">{t('incomeTax.belowMinimum')}</span>}
                <span className="ml-auto tabular-nums"><Money minor={a.cost_minor} currency={currency} /></span>
                {a.not_counted !== 'below_minimum' && (
                  <label className="flex items-center gap-1.5 text-2xs text-ink-3">
                    <input type="checkbox" checked={excluded.includes(a.asset_id)} disabled={!canEdit || busy}
                      onChange={e => toggle(a.asset_id, e.target.checked)} aria-label={t('incomeTax.leaveOut', { name: a.name })} />
                    {t('incomeTax.leftOut')}
                  </label>
                )}
              </li>
            ))}
          </ul>
        )}
        <div className="flex items-center gap-3 pt-2 border-t border-line mt-2">
          <span className="text-ink-3">{t('incomeTax.eligible')}</span>
          <span className="ml-auto tabular-nums"><Money minor={tax.kia.eligible_minor} currency={currency} /></span>
        </div>
        <div className="flex items-center gap-3 font-semibold">
          <span className="text-ink-3">{t('incomeTax.kiaTotal')}</span>
          <span className="ml-auto tabular-nums"><Money minor={tax.kia.deduction_minor} currency={currency} /></span>
        </div>
      </div>
    </section>
  )
}
