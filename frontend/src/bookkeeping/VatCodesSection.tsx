import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { useTenantSettings } from '../settings/hooks/useTenantSettings'
import { importVatCodes, listLedgerAccounts, listTaxCountries, listVatCodes, setVatCodeRevenueAccount } from './api'
import { formatRate } from './format'
import { offered, type LedgerAccount, type TaxCountry, type VatCode, type VatCodeKind } from './types'
import { showApiError } from '../components/common/errorToast'

const KINDS: VatCodeKind[] = ['sales', 'purchase', 'journal']

// Same roles as the backend's settings writes.
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

// Settings > VAT: the one place a shop's tax is set up. Pick the country
// and import its VAT codes (again later to bring them up to date); then
// the codes products, orders and documents are taxed at, by the documents
// they are for, with the boxes of the VAT return they report to. With a
// chart of accounts, each sales code shows the revenue account its
// turnover books on, which owners and admins can change.
export function VatCodesSection() {
  const { t, i18n } = useTranslation('settings')
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [revenue, setRevenue] = useState<LedgerAccount[]>([])
  const [savingRevenue, setSavingRevenue] = useState('')
  const { settings, save } = useTenantSettings(token ?? '')
  const [codes, setCodes] = useState<VatCode[] | null>(null)
  const [countries, setCountries] = useState<TaxCountry[]>([])
  const [country, setCountry] = useState('')
  const [importing, setImporting] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let live = true
    listVatCodes(token ?? '')
      .then(c => { if (live) setCodes(c) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? t('vatCodes.loadFailed')) })
    listTaxCountries(token ?? '').then(c => { if (live) setCountries(c) }).catch(showApiError)
    // Without Financial or a chart there are no accounts: no column.
    listLedgerAccounts(token ?? '')
      .then(list => { if (live) setRevenue(list.filter(a => a.type === 'revenue')) })
      .catch(showApiError)
    return () => { live = false }
  }, [token, t])

  useEffect(() => {
    if (settings?.default_tax_country) setCountry(settings.default_tax_country)
  }, [settings?.default_tax_country])

  const [savingPrices, setSavingPrices] = useState(false)
  const onPricesIncludeTax = async (on: boolean) => {
    setSavingPrices(true)
    setError('')
    try {
      await save({ prices_include_tax: on })
    } catch (err) {
      setError(apiErrorText(err) ?? t('vatCodes.pricesFailed'))
    } finally {
      setSavingPrices(false)
    }
  }

  const onRevenue = async (code: VatCode, accountId: string) => {
    setSavingRevenue(code.id)
    setError('')
    try {
      const saved = await setVatCodeRevenueAccount(token ?? '', code.id, accountId || null)
      setCodes(list => list?.map(c => (c.id === saved.id ? { ...c, revenue_account_id: saved.revenue_account_id ?? null } : c)) ?? null)
    } catch (err) {
      setError(apiErrorText(err) ?? t('vatCodes.revenueFailed'))
    } finally {
      setSavingRevenue('')
    }
  }
  const accountLabel = (id?: string | null) => {
    const a = revenue.find(x => x.id === id)
    return a ? `${a.code} ${a.name}` : t('vatCodes.salesAccount')
  }

  const countryName = (code: string) => new Intl.DisplayNames([i18n.language], { type: 'region' }).of(code) ?? code
  const hasCodes = (codes?.length ?? 0) > 0

  const onImport = async (e: FormEvent) => {
    e.preventDefault()
    if (!country) return
    setImporting(true)
    setError('')
    try {
      setCodes(await importVatCodes(token ?? '', country))
    } catch (err) {
      setError(apiErrorText(err) ?? t('vatCodes.importFailed'))
    } finally {
      setImporting(false)
    }
  }

  return (
    <div className="max-w-2xl space-y-6">
      <div>
        <h2 className="text-lg font-semibold text-ink">{t('vatCodes.title')}</h2>
        <p className="mt-1 text-sm text-ink-3">{t('vatCodes.intro')}</p>
      </div>

      <form onSubmit={onImport} className="rounded-xl border border-line bg-surface p-4 space-y-3">
        {codes !== null && !hasCodes && <p className="text-sm text-ink-2">{t('vatCodes.none')}</p>}
        <div className="flex flex-wrap items-end gap-3">
          <div className="min-w-48">
            <label htmlFor="tax-country" className="block text-2xs font-medium text-ink-4 caps-label mb-1.5">{t('vatCodes.country')}</label>
            <select id="tax-country" value={country} onChange={e => setCountry(e.target.value)}
              className="w-full px-3 py-2 text-sm rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus">
              <option value="">—</option>
              {countries.map(c => <option key={c.country} value={c.country}>{countryName(c.country)}</option>)}
            </select>
          </div>
          <button type="submit" disabled={!country || importing}
            className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50">
            {importing ? t('vatCodes.importing') : hasCodes ? t('vatCodes.update') : t('vatCodes.import')}
          </button>
        </div>
        <p className="text-2xs text-ink-4">{t('vatCodes.importHelp')}</p>
        {settings && (
          <label className="flex items-start gap-2 pt-2 border-t border-line text-sm text-ink-2">
            <input type="checkbox" className="mt-0.5" checked={settings.prices_include_tax} disabled={savingPrices}
              onChange={e => void onPricesIncludeTax(e.target.checked)} />
            <span>
              {t('vatCodes.pricesIncludeTax')}
              <span className="block text-2xs text-ink-4">{t('vatCodes.pricesIncludeTaxHelp')}</span>
            </span>
          </label>
        )}
      </form>

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {codes === null && !error && <p className="text-sm text-ink-4">{t('vatCodes.loading')}</p>}
      {codes && KINDS.map(kind => {
        const rows = codes.filter(c => c.kind === kind && !c.country)
        if (rows.length === 0) return null
        const caption = t(`vatCodes.kind.${kind}`)
        const withRevenue = kind === 'sales' && revenue.length > 0
        return (
          <table key={kind} aria-label={caption} className="w-full text-sm bg-raised rounded-xl border border-line overflow-hidden">
            <caption className="text-left text-xs font-semibold caps-label text-ink-4 pb-2">{caption}</caption>
            <thead className="text-2xs text-ink-4 caps-label">
              <tr className="border-b border-line">
                <th scope="col" className="text-left font-medium px-4 py-2">{t('vatCodes.name')}</th>
                <th scope="col" className="text-right font-medium px-4 py-2 w-20">{t('vatCodes.rate')}</th>
                <th scope="col" className="text-left font-medium px-4 py-2 w-32">{t('vatCodes.boxes')}</th>
                {withRevenue && <th scope="col" className="text-left font-medium px-4 py-2">{t('vatCodes.revenueAccount')}</th>}
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {rows.map(c => (
                <tr key={c.id} className={c.active ? undefined : 'text-ink-4'}>
                  <td className="px-4 py-2.5 text-ink">
                    {c.name}
                    {c.is_default && <span className="ml-2 rounded-full bg-accent/10 px-2 py-0.5 text-2xs font-medium text-accent">{t('vatCodes.default')}</span>}
                  </td>
                  <td className="px-4 py-2.5 text-right tabular-nums text-ink-2">{formatRate(c.rate_basis_points, i18n.language)}</td>
                  <td className="px-4 py-2.5 text-ink-3">{c.boxes.length > 0 ? c.boxes.join(', ') : '—'}</td>
                  {withRevenue && (
                    <td className="px-4 py-1.5 text-ink-2">
                      {canEdit
                        ? (
                          <select aria-label={t('vatCodes.revenueAccountFor', { name: c.name })} value={c.revenue_account_id ?? ''}
                            disabled={savingRevenue === c.id} onChange={e => void onRevenue(c, e.target.value)}
                            className="w-full max-w-64 px-2 py-1 text-sm rounded-lg bg-raised border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus disabled:opacity-50">
                            <option value="">{t('vatCodes.salesAccount')}</option>
                            {offered(revenue, c.revenue_account_id).map(a => <option key={a.id} value={a.id}>{a.code} {a.name}</option>)}
                          </select>
                        )
                        : accountLabel(c.revenue_account_id)}
                    </td>
                  )}
                </tr>
              ))}
            </tbody>
          </table>
        )
      })}
      {revenue.length > 0 && hasCodes && <p className="text-2xs text-ink-4">{t('vatCodes.revenueHelp')}</p>}
    </div>
  )
}
