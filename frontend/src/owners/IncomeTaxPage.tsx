import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { apiErrorText } from '../api/apiErrorText'
import { errorCodeText, input, label } from '../bank/ui'
import { EntityLink } from '../entities/EntityLink'
import { useDateFormat } from '../format/DateFormatProvider'
import { BooksHeader } from '../journal/BooksHeader'
import { getPeriods } from '../journal/api'
import type { FinancialYear } from '../journal/types'
import { useQueryString } from '../routing/useQueryState'
import { getIncomeTax, setIncomeTaxCorrections, setIncomeTaxFacts, setIncomeTaxKIA } from './api'
import { CompanyFigures } from './CompanyFigures'
import { CopyAmount } from './CopyAmount'
import { CorrectionsEditor } from './CorrectionsEditor'
import { DeductionsSection } from './DeductionsSection'
import { InvestmentsSection } from './InvestmentsSection'
import { PARTNERS_PATH, profitSplitPath } from './ownersPaths'
import { defaultYear } from './taxValues'
import type { IncomeTax, PartnerFacts, PartnerTax } from './types'

// A labelled amount row of the partner's figures.
function Row({ label: text, minor, currency, strong }: { label: string; minor: number; currency: string; strong?: boolean }) {
  return (
    <div className={`flex items-center gap-3 py-1 ${strong ? 'font-semibold border-t border-line pt-2' : ''}`}>
      <span className="text-ink-3">{text}</span>
      <span className="ml-auto"><CopyAmount minor={minor} currency={currency} label={text} /></span>
    </div>
  )
}

function PartnerFigures({ p, currency, canEdit, onSave }: {
  p: PartnerTax
  currency: string
  canEdit: boolean
  onSave: (cs: PartnerTax['corrections']) => Promise<void>
}) {
  const { t } = useTranslation('owners')
  const c = p.capital
  return (
    <div className="grid gap-6 lg:grid-cols-2 items-start">
      <section aria-labelledby="tax-profit" className="rounded-xl border border-line bg-raised p-3 space-y-1">
        <h2 id="tax-profit" className="text-xs font-semibold text-ink mb-1">{t('incomeTax.profit')}</h2>
        <Row label={t('split.fee')} minor={p.labour_fee_minor} currency={currency} />
        <Row label={t('incomeTax.interest')} minor={p.interest_minor} currency={currency} />
        <Row label={t('incomeTax.shareOfRest')} minor={p.share_minor} currency={currency} />
        <Row label={t('incomeTax.profitShare')} minor={p.profit_share_minor} currency={currency} strong />
        <div className="pt-2">
          <h3 className="text-2xs font-semibold text-ink-4 caps-label mb-1">{t('incomeTax.corrections')}</h3>
          <p className="text-2xs text-ink-4 mb-2">{t('incomeTax.correctionsHint')}</p>
          <CorrectionsEditor key={p.partner_id} corrections={p.corrections} canEdit={canEdit} onSave={onSave} />
        </div>
        <Row label={t('incomeTax.profitFromBusiness')} minor={p.profit_minor} currency={currency} strong />
      </section>
      <section aria-labelledby="tax-capital" className="rounded-xl border border-line bg-raised p-3 space-y-1">
        <h2 id="tax-capital" className="text-xs font-semibold text-ink mb-1">{t('incomeTax.capital')}</h2>
        <Row label={t('incomeTax.capitalStart')} minor={c.start_minor} currency={currency} />
        <Row label={t('incomeTax.capitalProfit')} minor={c.profit_minor} currency={currency} />
        <Row label={t('incomeTax.capitalDeposits')} minor={c.deposits_minor} currency={currency} />
        <Row label={t('incomeTax.capitalWithdrawals')} minor={c.withdrawals_minor} currency={currency} />
        {c.other_minor !== 0 && <Row label={t('incomeTax.capitalOther')} minor={c.other_minor} currency={currency} />}
        <Row label={t('incomeTax.capitalEnd')} minor={c.end_minor} currency={currency} strong />
      </section>
    </div>
  )
}

// IncomeTaxPage (/bookkeeping/income-tax?year=&partner=): what a partner
// copies into their income-tax return for a year. Owners and admins only.
export function IncomeTaxPage({ token, currency, canPost }: { token: string; currency: string; canPost: boolean }) {
  const { t } = useTranslation('owners')
  const { formatDate } = useDateFormat()
  const [yearParam, setYearParam] = useQueryString('year')
  const [partnerParam, setPartnerParam] = useQueryString('partner')
  const [years, setYears] = useState<FinancialYear[] | null>(null)
  const [tax, setTax] = useState<IncomeTax | null>(null)
  const [error, setError] = useState('')

  useEffect(() => {
    if (!canPost) return
    getPeriods(token).then(p => setYears(p.years), e => setError(apiErrorText(e) ?? t('failed')))
  }, [token, canPost, t])

  const year = years ? defaultYear(years, yearParam) : undefined
  const yearId = year?.id
  useEffect(() => {
    if (!yearId) return
    let live = true
    setTax(null)
    getIncomeTax(token, yearId).then(r => { if (live) { setTax(r); setError('') } }, e => { if (live) setError(apiErrorText(e) ?? t('failed')) })
    return () => { live = false }
  }, [token, yearId, t])

  const partner = tax?.partners.find(p => p.partner_id === partnerParam) ?? tax?.partners[0]
  const span = (y: { start_date: string; end_date: string }) => `${formatDate(y.start_date)} – ${formatDate(y.end_date)}`
  const save = async (cs: PartnerTax['corrections']) => {
    if (!tax || !partner) return
    setTax(await setIncomeTaxCorrections(token, tax.year_id, partner.partner_id, cs))
  }
  const setFacts = async (f: PartnerFacts) => {
    if (!tax || !partner) return
    setTax(await setIncomeTaxFacts(token, tax.year_id, partner.partner_id, f))
  }
  const exclude = async (ids: string[]) => {
    if (!tax) return
    setTax(await setIncomeTaxKIA(token, tax.year_id, ids))
  }

  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader page="incomeTax" intro={t('incomeTax.intro')} />
      {!canPost && <p className="px-5 py-8 text-center text-xs text-ink-3">{t('incomeTax.ownersOnly')}</p>}
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {canPost && years && years.length === 0 && <p className="px-5 py-8 text-center text-xs text-ink-3">{t('incomeTax.noYears')}</p>}
      {canPost && years && year && (
        <div className="p-5 space-y-5 text-xs">
          <div className="flex flex-wrap items-end gap-4">
            <div>
              <label htmlFor="tax-year" className={label}>{t('incomeTax.year')}</label>
              <select id="tax-year" value={year.id} onChange={e => setYearParam(e.target.value)} className={input}>
                {[...years].sort((a, b) => b.start_date.localeCompare(a.start_date)).map(y => (
                  <option key={y.id} value={y.id}>{span(y)}{y.status === 'closed' ? '' : ` (${t('years.open')})`}</option>
                ))}
              </select>
            </div>
            {tax && tax.partners.length > 1 && partner && (
              <div>
                <label htmlFor="tax-partner" className={label}>{t('split.partner')}</label>
                <select id="tax-partner" value={partner.partner_id} onChange={e => setPartnerParam(e.target.value)} className={input}>
                  {tax.partners.map(p => <option key={p.partner_id} value={p.partner_id}>{p.name}</option>)}
                </select>
              </div>
            )}
            {partner && (
              <p className="text-ink-3">
                <EntityLink type="partner" id={partner.partner_id} className="text-accent hover:underline">{partner.name}</EntityLink>
              </p>
            )}
          </div>
          <p className="text-2xs text-ink-4 max-w-3xl">{t('incomeTax.disclaimer')}</p>
          {tax && !tax.closed && <p className="text-warning">{t('incomeTax.yearOpen')}</p>}
          {tax && tax.split_problem && (
            <p role="alert" className="text-warning">
              {errorCodeText(tax.split_problem.code)}{' '}
              <Link to={profitSplitPath(tax.year_id)} className="text-accent hover:underline">{t('years.edit')}</Link>
            </p>
          )}
          {tax && tax.partners.length === 0 && (
            <p className="text-ink-3">{t('incomeTax.noPartners')} <Link to={PARTNERS_PATH} className="text-accent hover:underline">{t('partners.heading')}</Link></p>
          )}
          {tax && partner && <PartnerFigures p={partner} currency={currency} canEdit={canPost} onSave={save} />}
          {tax && partner && (
            <div className="grid gap-6 lg:grid-cols-2 items-start">
              <DeductionsSection key={partner.partner_id} p={partner} params={tax.params} currency={currency} canEdit={canPost} onFacts={setFacts} />
              <InvestmentsSection tax={tax} currency={currency} canEdit={canPost} onExclude={exclude} />
            </div>
          )}
          {tax && <CompanyFigures tax={tax} currency={currency} />}
        </div>
      )}
    </div>
  )
}
