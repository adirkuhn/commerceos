import { useEffect, useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { input, label, primary, secondary } from '../bank/ui'
import { useQueryString } from '../routing/useQueryState'
import { getIncomeTax, setIncomeTaxParams } from './api'
import { incomeTaxPath } from './ownersPaths'
import { fromForm, toForm, type TaxFiguresForm } from './taxFigures'
import type { TaxParams } from './types'

type Field = Exclude<keyof TaxFiguresForm, 'sources'>

const GROUPS: { title: 'entrepreneur' | 'kia'; fields: { key: Field; unit: 'eur' | 'pct' | 'hours' }[] }[] = [
  { title: 'entrepreneur', fields: [{ key: 'selfEmployed', unit: 'eur' }, { key: 'starter', unit: 'eur' }, { key: 'hours', unit: 'hours' }, { key: 'smeExemption', unit: 'pct' }] },
  { title: 'kia', fields: [{ key: 'kiaMinAsset', unit: 'eur' }, { key: 'kiaFloor', unit: 'eur' }, { key: 'kiaRate', unit: 'pct' }, { key: 'kiaRateTo', unit: 'eur' },
    { key: 'kiaFixed', unit: 'eur' }, { key: 'kiaFixedTo', unit: 'eur' }, { key: 'kiaPhaseOut', unit: 'pct' }, { key: 'kiaEnd', unit: 'eur' }] },
]

// TaxFiguresPage (/bookkeeping/income-tax/figures?year=): the figures a
// year's deductions use -- the app's for the years it knows, to check;
// the shop may set its own, or go back to the app's.
export function TaxFiguresPage({ token, canPost }: { token: string; canPost: boolean }) {
  const { t } = useTranslation('owners')
  const navigate = useNavigate()
  const id = useId()
  const [yearId] = useQueryString('year')
  const [params, setParams] = useState<TaxParams | null>(null)
  const [form, setForm] = useState<TaxFiguresForm | null>(null)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    if (!yearId) return
    let live = true
    getIncomeTax(token, yearId).then(r => { if (live) { setParams(r.params); setForm(toForm(r.params)) } },
      e => { if (live) setError(apiErrorText(e) ?? t('failed')) })
    return () => { live = false }
  }, [token, yearId, t])

  const save = async (own: boolean) => {
    if (!yearId || !form) return
    const input = own ? fromForm(form) : null
    if (own && !input) return
    setBusy(true)
    setError('')
    setNotice('')
    try {
      const r = await setIncomeTaxParams(token, yearId, input)
      setParams(r.params)
      setForm(toForm(r.params))
      setNotice(own ? t('taxFigures.saved') : t('taxFigures.reset'))
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    } finally {
      setBusy(false)
    }
  }

  const valid = form ? fromForm(form) !== null : false
  return (
    <div className="flex flex-col h-full overflow-auto">
      <div className="flex flex-wrap items-center gap-3 px-5 py-3 border-b border-line bg-sunken shrink-0">
        <button type="button" onClick={() => navigate(yearId ? incomeTaxPath(yearId) : '/bookkeeping/income-tax')} className={secondary}
          aria-label={t('taxFigures.back')}><ArrowLeft size={13} /></button>
        <h1 className="text-sm font-semibold text-ink">{params ? t('taxFigures.title', { year: params.year }) : t('taxFigures.titleNoYear')}</h1>
        {params && <span className={`text-2xs ${params.source === 'estimated' ? 'text-warning' : 'text-ink-4'}`}>{t(`incomeTax.source.${params.source}`)}</span>}
      </div>
      <div className="p-5 space-y-5 text-xs max-w-3xl">
        {error && <p role="alert" className="text-danger">{error}</p>}
        {notice && <p role="status" className="text-success">{notice}</p>}
        {params?.source === 'estimated' && <p className="text-warning">{t('taxFigures.estimated')}</p>}
        <p className="text-2xs text-ink-4">{t('taxFigures.hint')}</p>
        {form && GROUPS.map(g => (
          <fieldset key={g.title} className="rounded-xl border border-line p-4">
            <legend className="px-1 text-xs font-semibold text-ink">{t(`taxFigures.${g.title}`)}</legend>
            <div className="grid gap-3 sm:grid-cols-2">
              {g.fields.map(f => (
                <div key={f.key}>
                  <label htmlFor={`${id}-${f.key}`} className={label}>{t(`taxFigures.field.${f.key}`)} ({t(`taxFigures.unit.${f.unit}`)})</label>
                  <input id={`${id}-${f.key}`} inputMode="decimal" value={form[f.key]} disabled={!canPost || busy}
                    onChange={e => setForm({ ...form, [f.key]: e.target.value })} className={`${input} text-right tabular-nums w-full`} />
                </div>
              ))}
            </div>
          </fieldset>
        ))}
        {form && (
          <div>
            <label htmlFor={`${id}-sources`} className={label}>{t('taxFigures.sources')}</label>
            <textarea id={`${id}-sources`} rows={3} value={form.sources} disabled={!canPost || busy}
              onChange={e => setForm({ ...form, sources: e.target.value })} className={`${input} w-full font-mono`} />
            <ul className="mt-1 space-y-0.5">
              {params?.sources.map(s => (
                <li key={s}><a href={s} target="_blank" rel="noreferrer" className="text-2xs text-accent hover:underline break-all">{s}</a></li>
              ))}
            </ul>
          </div>
        )}
        {form && canPost && (
          <div className="flex flex-wrap gap-2">
            <button type="button" onClick={() => save(true)} disabled={busy || !valid} className={primary}>{t('taxFigures.save')}</button>
            {params?.source === 'shop' && (
              <button type="button" onClick={() => save(false)} disabled={busy} className={secondary}>{t('taxFigures.useApps')}</button>
            )}
            {!valid && <p className="text-2xs text-danger self-center">{t('taxFigures.invalid')}</p>}
          </div>
        )}
      </div>
    </div>
  )
}
