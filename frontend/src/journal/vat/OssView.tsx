import { Fragment, useCallback, useEffect, useState } from 'react'
import clsx from 'clsx'
import { ChevronDown, ChevronRight, Download, Lock } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../../api/apiErrorText'
import { Money } from '../../format/amountVisibility'
import { useDateFormat } from '../../format/DateFormatProvider'
import { input, primary, secondary } from '../../bank/ui'
import { exportOss, fileOssReturn, getOss, setOssRate, setOssRegistration } from './api'
import type { Oss, OssQuarter, OssRate } from './types'
import { ConfirmDialog } from './VatView'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'

const percent = (bp: number) => (bp / 100).toLocaleString(undefined, { maximumFractionDigits: 2 })

// The one-stop shop (/bookkeeping/vat/oss): whether the shop is
// registered, its EU distance sales against the EUR 10,000 threshold, the
// rate it charges per EU country, and the quarterly OSS returns. Owners
// and admins change and file; everyone reads.
export function OssView({ token, canPost }: { token: string; canPost: boolean }) {
  const { t } = useTranslation('journal')
  const [oss, setOss] = useState<Oss | null>(null)
  const [error, setError] = useState('')
  const [saving, setSaving] = useState(false)
  const [filing, setFiling] = useState<OssQuarter | null>(null)

  const load = useCallback(() => {
    getOss(token).then(o => { setOss(o); setError('') }).catch(e => setError(apiErrorText(e) ?? t('loadFailed')))
  }, [token, t])
  useEffect(load, [load])

  async function register(on: boolean) {
    setSaving(true)
    try {
      setOss(await setOssRegistration(token, on))
      setError('')
    } catch (e) {
      setError(apiErrorText(e) ?? t('vat.oss.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  if (!oss) return error ? <p role="alert" className="px-5 py-3 text-xs text-danger">{error}</p> : null
  const share = Math.min(100, Math.round((oss.this_year.sales_minor / oss.threshold_minor) * 100))
  return (
    <div className="p-5 space-y-5">
      <p className="text-xs text-ink-4">{t('vat.oss.intro')}</p>
      {error && <p role="alert" className="text-xs text-danger">{error}</p>}

      <section className="grid gap-4 md:grid-cols-2">
        <div className="rounded-xl border border-line bg-raised p-3 space-y-2">
          <label className="flex items-center gap-2 text-xs text-ink">
            <input type="checkbox" checked={oss.registered} disabled={!canPost || saving} onChange={e => register(e.target.checked)} />
            {t('vat.oss.registered')}
          </label>
          <p className="text-2xs text-ink-4">{t('vat.oss.registeredHint')}</p>
          <p role="status" className={clsx('text-xs font-medium', oss.active ? 'text-success' : 'text-ink-3')}>
            {oss.active ? t('vat.oss.active') : t('vat.oss.inactive')}
          </p>
        </div>
        <div className="rounded-xl border border-line bg-raised p-3 space-y-2">
          <h3 className="text-xs font-semibold text-ink">{t('vat.oss.threshold', { year: oss.this_year.year })}</h3>
          <div className="h-2 rounded bg-hover overflow-hidden" role="meter" aria-valuemin={0} aria-valuemax={100} aria-valuenow={share}
            aria-label={t('vat.oss.threshold', { year: oss.this_year.year })}>
            <div className={clsx('h-full', oss.this_year.status === 'over' ? 'bg-danger' : oss.this_year.status === 'near' ? 'bg-warning' : 'bg-success')}
              style={{ width: `${share}%` }} />
          </div>
          <p className="text-xs text-ink-2">
            <Money minor={oss.this_year.sales_minor} currency="EUR" /> / <Money minor={oss.threshold_minor} currency="EUR" static />
          </p>
          <p className={clsx('text-2xs', oss.this_year.status === 'below' ? 'text-ink-4' : 'text-warning')}>{t(`vat.oss.status.${oss.this_year.status}`)}</p>
          {oss.last_year.status === 'over' && <p className="text-2xs text-warning">{t('vat.oss.lastYearOver', { year: oss.last_year.year })}</p>}
        </div>
      </section>

      <Quarters token={token} oss={oss} canPost={canPost} onFile={setFiling} onError={setError} />
      <Rates token={token} rates={oss.rates} canPost={canPost} onSaved={load} />

      {filing && (
        <ConfirmDialog title={t('vat.oss.fileTitle')} body={t('vat.oss.fileIntro')} confirmText={t('vat.fileConfirm')}
          onClose={() => setFiling(null)}
          onConfirm={async () => { await fileOssReturn(token, filing.start_date); setFiling(null); load() }} />
      )}
    </div>
  )
}

function Quarters({ token, oss, canPost, onFile, onError }: {
  token: string
  oss: Oss
  canPost: boolean
  onFile: (q: OssQuarter) => void
  onError: (e: string) => void
}) {
  const { t } = useTranslation('journal')
  const { formatDate } = useDateFormat()
  const [open, setOpen] = useState<string | null>(null)
  return (
    <section aria-labelledby="oss-quarters" className="rounded-xl border border-line bg-raised overflow-hidden">
      <h3 id="oss-quarters" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('vat.oss.quarters')}</h3>
      <table className="w-full text-xs">
        <thead className="border-b border-line bg-sunken">
          <tr>
            <th className={TH}>{t('periods.period')}</th>
            <th className={`${TH} text-right`}>{t('vat.vat')}</th>
            <th className={TH}>{t('periods.status')}</th>
            <th className={TH}><span className="sr-only">{t('vat.oss.actions')}</span></th>
          </tr>
        </thead>
        <tbody>
          {oss.quarters.map(q => (
            <Fragment key={q.start_date}>
              <tr className="border-b border-line/60">
                <td className="px-3 py-2 whitespace-nowrap">
                  <button type="button" aria-expanded={open === q.start_date} className="inline-flex items-center gap-1 text-ink hover:underline"
                    onClick={() => setOpen(open === q.start_date ? null : q.start_date)}>
                    {open === q.start_date ? <ChevronDown size={12} /> : <ChevronRight size={12} />}
                    {formatDate(q.start_date)} – {formatDate(q.end_date)}
                  </button>
                </td>
                <td className="px-3 py-2 text-right tabular-nums"><Money minor={q.vat_minor} currency="EUR" /></td>
                <td className="px-3 py-2 text-2xs text-ink-3">
                  {q.filed_at ? t('vat.filedOn', { date: formatDate(q.filed_at.slice(0, 10)) }) : q.over ? t('vat.status.due') : t('vat.status.open')}
                </td>
                <td className="px-3 py-2">
                  <div className="flex justify-end gap-2">
                    <button type="button" className={secondary} onClick={() => exportOss(token, q.start_date).catch(e => onError(apiErrorText(e) ?? t('vat.exportFailed')))}>
                      <Download size={13} /> CSV
                    </button>
                    {canPost && q.over && !q.filed_at && (
                      <button type="button" className={primary} onClick={() => onFile(q)}><Lock size={13} /> {t('vat.file')}</button>
                    )}
                  </div>
                </td>
              </tr>
              {open === q.start_date && (
                <tr className="bg-sunken">
                  <td colSpan={4} className="px-3 py-2">
                    {q.lines.length === 0 ? <p className="text-2xs text-ink-4">{t('vat.oss.noSales')}</p> : (
                      <table className="w-full text-2xs">
                        <thead>
                          <tr className="text-ink-4">
                            <th className="text-left py-1">{t('vat.country')}</th>
                            <th className="text-right py-1">{t('vat.oss.rate')}</th>
                            <th className="text-right py-1">{t('vat.turnover')}</th>
                            <th className="text-right py-1">{t('vat.vat')}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {q.lines.map(l => (
                            <tr key={`${l.country}-${l.rate_basis_points}`}>
                              <td className="py-1">{l.country}</td>
                              <td className="py-1 text-right">{percent(l.rate_basis_points)}%</td>
                              <td className="py-1 text-right tabular-nums"><Money minor={l.base_minor} currency="EUR" /></td>
                              <td className="py-1 text-right tabular-nums"><Money minor={l.vat_minor} currency="EUR" /></td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    )}
                  </td>
                </tr>
              )}
            </Fragment>
          ))}
        </tbody>
      </table>
    </section>
  )
}

function Rates({ token, rates, canPost, onSaved }: { token: string; rates: OssRate[]; canPost: boolean; onSaved: () => void }) {
  const { t } = useTranslation('journal')
  const [edit, setEdit] = useState<Record<string, string>>({})
  const [error, setError] = useState('')

  async function save(r: OssRate) {
    const value = Number((edit[r.id] ?? '').replace(',', '.'))
    if (!Number.isFinite(value) || value < 0 || value > 100) {
      setError(t('vat.oss.rateInvalid'))
      return
    }
    try {
      await setOssRate(token, r.id, Math.round(value * 100))
      setEdit(e => { const n = { ...e }; delete n[r.id]; return n })
      setError('')
      onSaved()
    } catch (e) {
      setError(apiErrorText(e) ?? t('vat.oss.saveFailed'))
    }
  }

  return (
    <section aria-labelledby="oss-rates" className="rounded-xl border border-line bg-raised overflow-hidden">
      <h3 id="oss-rates" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('vat.oss.rates')}</h3>
      <p className="px-3 py-2 text-2xs text-ink-4 border-b border-line">{t('vat.oss.ratesHint')}</p>
      {error && <p role="alert" className="px-3 py-2 text-xs text-danger">{error}</p>}
      <table className="w-full text-xs">
        <thead className="border-b border-line bg-sunken">
          <tr>
            <th className={TH}>{t('vat.country')}</th>
            <th className={TH}>{t('vat.oss.tier')}</th>
            <th className={`${TH} text-right`}>{t('vat.oss.rate')}</th>
          </tr>
        </thead>
        <tbody>
          {rates.map(r => (
            <tr key={r.id} className="border-b border-line/60 last:border-0">
              <td className="px-3 py-1.5">{r.country}</td>
              <td className="px-3 py-1.5 text-ink-3">{t(`vat.oss.tiers.${r.tier}`)}</td>
              <td className="px-3 py-1.5">
                <div className="flex items-center justify-end gap-2">
                  {canPost ? (
                    <>
                      <input aria-label={t('vat.oss.rateFor', { name: r.name })} className={`${input} w-20 text-right`} inputMode="decimal"
                        value={edit[r.id] ?? percent(r.rate_basis_points)} onChange={e => setEdit(x => ({ ...x, [r.id]: e.target.value }))} />
                      <span className="text-ink-4">%</span>
                      {edit[r.id] !== undefined && <button type="button" className={secondary} onClick={() => save(r)}>{t('vat.oss.save')}</button>}
                    </>
                  ) : <span className="tabular-nums">{percent(r.rate_basis_points)}%</span>}
                </div>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  )
}
