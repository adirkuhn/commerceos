import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router-dom'
import { useAuth } from '../../auth/AuthContext'
import { apiErrorText } from '../../api/apiErrorText'
import { formatMonthName } from '../../format/date'
import { input, label } from '../../bank/ui'
import { getPeriods, listLedgerRoles, setFiscalYearStart, setVATFrequency } from '../../journal/api'
import { VAT_FREQUENCIES, type LedgerRoleStatus, type Periods, type VATFrequency } from '../../journal/types'
import { getOss, setOssRegistration } from '../../journal/vat/api'
import type { Oss } from '../../journal/vat/types'
import { listLedgerAccounts } from '../api'
import { ChartHeldBanner } from '../ChartHeldBanner'
import { StockBooksSection } from '../StockBooksSection'
import type { LedgerAccount } from '../types'
import { BooksStartPanel } from './BooksStartPanel'
import { LedgerRolesPanel } from './LedgerRolesPanel'
import { ImportedInvoiceTotalsPanel } from './ImportedInvoiceTotalsPanel'
import { OrderTotalRepairPanel } from './OrderTotalRepairPanel'
import { POSDiscountRepairPanel } from './POSDiscountRepairPanel'

// Same roles as the backend's bookkeeping writes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']
const OWNER_ROLES = ['customer_owner', 'super_admin']

// Settings > Bookkeeping (Financial on, chart set up): the one place for
// how the books are kept -- which account has each use the books rely
// on, the day the books start, the month the financial year starts in, how often VAT is filed and
// OSS registration, stock in the books and the fixed asset accounts. The
// Periods, VAT and Fixed assets screens show these and link here.
export function BookkeepingSettingsSection() {
  const { t } = useTranslation('settings')
  const { token, user } = useAuth()
  const tok = token ?? ''
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [accounts, setAccounts] = useState<LedgerAccount[] | null>(null)
  const [roles, setRoles] = useState<LedgerRoleStatus[]>([])
  const [periods, setPeriods] = useState<Periods | null>(null)
  const [oss, setOss] = useState<Oss | null>(null)
  const [error, setError] = useState('')

  const reloadChart = useCallback(async () => {
    const [list, r] = await Promise.all([listLedgerAccounts(tok), listLedgerRoles(tok)])
    setAccounts(list)
    setRoles(r)
  }, [tok])

  useEffect(() => {
    let live = true
    listLedgerAccounts(tok)
      .then(async list => {
        if (!live) return
        setAccounts(list)
        if (list.length === 0) return
        const [r, p, o] = await Promise.all([listLedgerRoles(tok), getPeriods(tok), getOss(tok)])
        if (!live) return
        setRoles(r)
        setPeriods(p)
        setOss(o)
      })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('bookkeeping.loadFailed')) })
    return () => { live = false }
  }, [tok, t])

  return (
    <div className="max-w-3xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('bookkeeping.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{t('bookkeeping.intro')}</p>
      </div>
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {accounts === null && !error && <p className="text-sm text-ink-4">{t('bookkeeping.loading')}</p>}
      {accounts?.length === 0 && (
        <p className="text-sm text-ink-3">
          {t('bookkeeping.noChart')} <Link to="/settings/chart" className="text-accent hover:underline">{t('bookkeeping.noChartLink')}</Link>
        </p>
      )}
      {accounts && accounts.length > 0 && (
        <>
          <ChartHeldBanner hideLink />
          {periods && <YearAndVat token={tok} periods={periods} oss={oss} canEdit={canEdit} onPeriods={setPeriods} onOss={setOss} />}
          {periods && <BooksStartPanel token={tok} from={periods.books_from ?? ''} isOwner={OWNER_ROLES.includes(user?.role ?? '')} onPeriods={setPeriods} />}
          <LedgerRolesPanel token={tok} accounts={accounts} roles={roles} canEdit={canEdit} onChanged={() => { reloadChart().catch(() => { /* the list shown stays */ }) }} />
          <StockBooksSection token={tok} accounts={accounts} canEdit={canEdit}
            onAccountsChanged={() => { reloadChart().catch(() => { /* the list shown stays */ }) }} />
          {canEdit && <OrderTotalRepairPanel token={tok} />}
          {canEdit && <ImportedInvoiceTotalsPanel token={tok} />}
          {canEdit && <POSDiscountRepairPanel token={tok} />}
        </>
      )}
    </div>
  )
}

function YearAndVat({ token, periods, oss, canEdit, onPeriods, onOss }: {
  token: string
  periods: Periods
  oss: Oss | null
  canEdit: boolean
  onPeriods: (p: Periods) => void
  onOss: (o: Oss) => void
}) {
  const { t, i18n } = useTranslation('settings')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [saved, setSaved] = useState('')

  async function save(what: string, fn: () => Promise<void>) {
    setBusy(true)
    setError('')
    setSaved('')
    try {
      await fn()
      setSaved(what)
    } catch (e) {
      setError(apiErrorText(e) ?? t('bookkeeping.saveFailed'))
    } finally {
      setBusy(false)
    }
  }

  return (
    <section aria-labelledby="bk-year-title" className="space-y-4" data-testid="bookkeeping-year-vat">
      <h3 id="bk-year-title" className="text-base font-semibold text-ink">{t('bookkeeping.yearAndVat')}</h3>
      <div className="grid gap-4 sm:grid-cols-2">
        <div>
          <label htmlFor="bk-start-month" className={label}>{t('bookkeeping.startMonth')}</label>
          <select id="bk-start-month" className={input} value={periods.fiscal_year_start_month} disabled={!canEdit || busy}
            onChange={e => save(t('bookkeeping.startMonth'), async () => onPeriods(await setFiscalYearStart(token, Number(e.target.value))))}>
            {Array.from({ length: 12 }, (_, i) => i + 1).map(m => <option key={m} value={m}>{formatMonthName(m, i18n.language)}</option>)}
          </select>
          <p className="mt-1 text-2xs text-ink-4">{t('bookkeeping.startMonthHint')}</p>
        </div>
        <div>
          <label htmlFor="bk-vat-frequency" className={label}>{t('bookkeeping.vatFrequency')}</label>
          <select id="bk-vat-frequency" className={input} value={periods.vat_frequency} disabled={!canEdit || busy}
            onChange={e => save(t('bookkeeping.vatFrequency'), async () => onPeriods(await setVATFrequency(token, e.target.value as VATFrequency)))}>
            {VAT_FREQUENCIES.map(f => <option key={f} value={f}>{t(`bookkeeping.freq.${f}`)}</option>)}
          </select>
          <p className="mt-1 text-2xs text-ink-4">{t('bookkeeping.vatFrequencyHint')}</p>
        </div>
      </div>
      {oss && (
        <div>
          <label className="flex items-center gap-2 text-sm text-ink">
            <input type="checkbox" checked={oss.registered} disabled={!canEdit || busy}
              onChange={e => { const on = e.target.checked; void save(t('bookkeeping.oss'), async () => onOss(await setOssRegistration(token, on))) }} />
            {t('bookkeeping.oss')}
          </label>
          <p className="mt-1 text-2xs text-ink-4">
            {t('bookkeeping.ossHint')} <Link to="/bookkeeping/vat/oss" className="text-accent hover:underline">{t('bookkeeping.ossLink')}</Link>
          </p>
        </div>
      )}
      {!canEdit && <p className="text-xs text-ink-4">{t('bookkeeping.readOnly')}</p>}
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}
      {saved && <p role="status" className="text-xs text-success">{t('bookkeeping.saved', { what: saved })}</p>}
    </section>
  )
}
