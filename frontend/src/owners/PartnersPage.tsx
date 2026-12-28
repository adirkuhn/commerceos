import { useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { Plus } from 'lucide-react'
import { apiErrorText } from '../api/apiErrorText'
import { Dialog } from '../components/common/Dialog'
import { useDateFormat } from '../format/DateFormatProvider'
import { backdrop, input, label, overlay, panel, primary } from '../bank/ui'
import { BooksHeader } from '../journal/BooksHeader'
import { getPeriods } from '../journal/api'
import type { FinancialYear } from '../journal/types'
import { createPartner, getLegalForm, listPartners, setLegalForm } from './api'
import { partnerPath, profitSplitPath } from './ownersPaths'
import { PartnerForm } from './PartnerForm'
import { LEGAL_FORMS, type LegalForm, type LegalFormState, type Partner } from './types'

const TH = 'px-3 py-2.5 font-medium text-ink-4 caps-label text-left'

// PartnersPage (/bookkeeping/partners): the legal form, the partners
// (each opens its own page) and the profit split of each year.
export function PartnersPage({ token, canPost }: { token: string; canPost: boolean }) {
  const { t } = useTranslation('owners')
  const { formatDate } = useDateFormat()
  const navigate = useNavigate()
  const [form, setForm] = useState<LegalFormState | null>(null)
  const [partners, setPartners] = useState<Partner[] | null>(null)
  const [years, setYears] = useState<FinancialYear[]>([])
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')
  const [adding, setAdding] = useState(false)

  const load = useCallback(() => {
    Promise.all([getLegalForm(token), listPartners(token), getPeriods(token)])
      .then(([f, p, y]) => { setForm(f); setPartners(p); setYears(y.years); setError('') })
      .catch(e => setError(apiErrorText(e) ?? t('failed')))
  }, [token, t])
  useEffect(load, [load])

  const changeForm = async (f: LegalForm) => {
    setError('')
    setNotice('')
    try {
      setForm(await setLegalForm(token, f))
      setNotice(t('legalForm.saved'))
    } catch (e) {
      setError(apiErrorText(e) ?? t('failed'))
    }
  }

  const active = (partners ?? []).filter(p => !p.archived_at).length
  const canAdd = canPost && !!form?.splits_profit && active < (form?.max_partners ?? 0)
  const span = (y: FinancialYear) => `${formatDate(y.start_date)} – ${formatDate(y.end_date)}`

  return (
    <div className="flex flex-col h-full overflow-auto">
      <BooksHeader page="partners" intro={t('intro')}>
        {canAdd && (
          <button type="button" onClick={() => setAdding(true)} className={primary}><Plus size={13} /> {t('partners.add')}</button>
        )}
      </BooksHeader>
      {adding && (
        <Dialog onClose={() => setAdding(false)} className={overlay} label={t('form.newTitle')}>
          <div className={backdrop} onClick={() => setAdding(false)} />
          <div className={`${panel} max-w-md space-y-3`}>
            <h3 className="text-sm font-semibold text-ink">{t('form.newTitle')}</h3>
            <p className="text-2xs text-ink-4">{t('form.accountsNote')}</p>
            <PartnerForm initial={{ name: '', joined_on: null, left_on: null }} withLeft={false} submitLabel={t('form.create')}
              onCancel={() => setAdding(false)}
              onSubmit={async v => { const p = await createPartner(token, { name: v.name, joined_on: v.joined_on }); navigate(partnerPath(p.id)) }} />
          </div>
        </Dialog>
      )}
      {error && <p role="alert" className="px-5 py-2 text-xs text-danger">{error}</p>}
      {notice && <p role="status" className="px-5 py-2 text-xs text-ink-3">{notice}</p>}
      {form && (
        <div className="p-5 space-y-6 max-w-3xl">
          <section className="space-y-1">
            <label htmlFor="legal-form" className={label}>{t('legalForm.label')}</label>
            <select id="legal-form" value={form.legal_form} disabled={!canPost} onChange={e => changeForm(e.target.value as LegalForm)} className={`${input} max-w-xs`}>
              {LEGAL_FORMS.map(f => <option key={f} value={f}>{t(`legalForm.${f || 'none'}`)}</option>)}
            </select>
            <p className="text-xs text-ink-4">{form.splits_profit ? t('legalForm.splits') : t('legalForm.keeps')}</p>
          </section>

          {form.splits_profit && partners && (
            <section aria-labelledby="partners-heading" className="rounded-xl border border-line bg-raised overflow-hidden">
              <h2 id="partners-heading" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('partners.heading')}</h2>
              {partners.length === 0 && <p className="px-3 py-4 text-xs text-ink-3">{t('partners.empty')}</p>}
              {partners.length > 0 && (
                <table className="w-full text-xs">
                  <thead className="border-b border-line bg-sunken">
                    <tr>
                      <th className={TH}>{t('partners.number')}</th>
                      <th className={TH}>{t('partners.name')}</th>
                      <th className={TH}>{t('partners.joined')}</th>
                      <th className={TH}>{t('partners.left')}</th>
                      <th className={TH}>{t('partners.status')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {partners.map(p => (
                      <tr key={p.id} onClick={() => navigate(partnerPath(p.id))} className="border-b border-line/60 cursor-pointer hover:bg-hover">
                        <td className="px-3 py-2 tabular-nums">{p.number}</td>
                        <td className="px-3 py-2">
                          <Link to={partnerPath(p.id)} onClick={e => e.stopPropagation()} className="text-accent hover:underline">{p.name}</Link>
                        </td>
                        <td className="px-3 py-2">{p.joined_on ? formatDate(p.joined_on) : '—'}</td>
                        <td className="px-3 py-2">{p.left_on ? formatDate(p.left_on) : '—'}</td>
                        <td className="px-3 py-2">{p.archived_at ? t('partners.archived') : t('partners.active')}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
              {canPost && !canAdd && active > 0 && <p className="px-3 py-2 text-2xs text-ink-4">{t('partners.full')}</p>}
            </section>
          )}

          {form.splits_profit && years.length > 0 && (
            <section aria-labelledby="splits-heading" className="rounded-xl border border-line bg-raised overflow-hidden">
              <h2 id="splits-heading" className="px-3 py-2.5 text-xs font-semibold text-ink border-b border-line">{t('years.heading')}</h2>
              <p className="px-3 py-2 text-xs text-ink-4 border-b border-line">{t('years.intro')}</p>
              <ul>
                {[...years].reverse().map(y => (
                  <li key={y.id} className="flex items-center gap-3 px-3 py-2 border-b border-line/60 text-xs">
                    <span className="tabular-nums">{span(y)}</span>
                    <span className="text-ink-4">{y.status === 'closed' ? t('years.closed') : t('years.open')}</span>
                    <Link to={profitSplitPath(y.id)} className="ml-auto text-accent hover:underline"
                      aria-label={`${t('years.edit')} ${span(y)}`}>{t('years.edit')}</Link>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </div>
      )}
    </div>
  )
}
