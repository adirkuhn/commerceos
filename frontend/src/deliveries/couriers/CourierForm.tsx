import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from 'react-router-dom'
import { Plus, X } from 'lucide-react'
import * as api from '../courierApi'
import { getTenantSettings } from '../../settings/api'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import { draftOf, emptyDraft, inputOf, type CourierDraft, type RateDraft } from './courierForm'
import type { Courier } from '../courierTypes'

const INPUT = 'w-full px-2.5 py-1.5 text-xs rounded-lg bg-surface border border-line text-ink disabled:opacity-60'
const LABEL = 'block text-2xs font-semibold text-ink-3 mb-1'

// Adds a courier (courier null) or edits one: who it is, the VAT on its
// pay, a default rate and a rate per shipping method.
export function CourierForm({ token, courier, canEdit }: { token: string; courier: Courier | null; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const navigate = useNavigate()
  const { confirm, confirmDialog } = useConfirm()
  const [draft, setDraft] = useState<CourierDraft>(() => (courier ? draftOf(courier) : emptyDraft('')))
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    if (courier || !token) return
    let live = true
    getTenantSettings(token)
      .then(s => { if (live && s.default_currency) setDraft(d => (d.currency_code ? d : { ...d, currency_code: s.default_currency })) })
      .catch(e => { if (live) setError(apiErrorText(e) ?? '') })
    return () => { live = false }
  }, [courier, token])

  const set = <K extends keyof CourierDraft>(key: K, value: CourierDraft[K]) => setDraft(d => ({ ...d, [key]: value }))
  const setRate = (i: number, patch: Partial<RateDraft>) => set('rates', draft.rates.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  async function save(e: FormEvent) {
    e.preventDefault()
    const input = inputOf(draft)
    if ('invalid' in input) {
      setError(t('couriers.form.numberInvalid'))
      return
    }
    setSaving(true)
    setError('')
    try {
      const saved = courier ? await api.updateCourier(token, courier.id, input) : await api.createCourier(token, input)
      navigate(`/couriers/${encodeURIComponent(saved.id)}`)
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.form.saveFailed'))
    } finally {
      setSaving(false)
    }
  }

  async function remove() {
    if (!courier || !await confirm({ title: t('couriers.form.deleteConfirm', { name: courier.name }), confirmLabel: t('couriers.form.delete'), destructive: true })) return
    try {
      await api.deleteCourier(token, courier.id)
      navigate('/couriers')
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.form.saveFailed'))
    }
  }

  const disabled = !canEdit || saving
  return (
    <form onSubmit={save} className="p-5 space-y-4 max-w-2xl text-xs">
      <h2 className="text-base font-semibold text-ink">{courier ? t('couriers.form.editTitle', { name: courier.name }) : t('couriers.form.newTitle')}</h2>
      {!canEdit && <p className="text-ink-4">{t('couriers.form.readOnly')}</p>}
      <div className="grid grid-cols-2 gap-3">
        <label><span className={LABEL}>{t('couriers.form.name')}</span>
          <input className={INPUT} value={draft.name} onChange={e => set('name', e.target.value)} disabled={disabled} required maxLength={200} /></label>
        <label><span className={LABEL}>{t('couriers.form.kind')}</span>
          <select className={INPUT} value={draft.kind} onChange={e => set('kind', e.target.value as CourierDraft['kind'])} disabled={disabled}>
            <option value="person">{t('couriers.person')}</option>
            <option value="company">{t('couriers.company')}</option>
          </select></label>
        <label><span className={LABEL}>{t('couriers.form.email')}</span>
          <input type="email" className={INPUT} value={draft.email} onChange={e => set('email', e.target.value)} disabled={disabled} /></label>
        <label><span className={LABEL}>{t('couriers.form.phone')}</span>
          <input className={INPUT} value={draft.phone} onChange={e => set('phone', e.target.value)} disabled={disabled} /></label>
        <label><span className={LABEL}>{t('couriers.form.currency')}</span>
          <input className={INPUT} value={draft.currency_code} onChange={e => set('currency_code', e.target.value)} disabled={disabled} required minLength={3} maxLength={3} /></label>
        <div>
          <label><span className={LABEL}>{t('couriers.form.vat')}</span>
            <input inputMode="decimal" className={INPUT} value={draft.vat} onChange={e => set('vat', e.target.value)} disabled={disabled} /></label>
          <p className="text-2xs text-ink-4 mt-1">{t('couriers.form.vatHint')}</p>
        </div>
      </div>

      <fieldset className="space-y-2">
        <legend className="font-semibold text-ink-2">{t('couriers.form.defaultRate')}</legend>
        <p className="text-2xs text-ink-4">{t('couriers.form.defaultRateHint')}</p>
        <div className="grid grid-cols-2 gap-3 max-w-sm">
          <label><span className={LABEL}>{t('couriers.form.fixed')}</span>
            <input inputMode="decimal" className={INPUT} value={draft.fixed} onChange={e => set('fixed', e.target.value)} disabled={disabled} /></label>
          <label><span className={LABEL}>{t('couriers.form.perKm')}</span>
            <input inputMode="decimal" className={INPUT} value={draft.perKm} onChange={e => set('perKm', e.target.value)} disabled={disabled} /></label>
        </div>
      </fieldset>

      <fieldset className="space-y-2">
        <legend className="font-semibold text-ink-2">{t('couriers.form.methodRates')}</legend>
        {draft.rates.length === 0 && <p className="text-ink-4">{t('couriers.form.noRates')}</p>}
        {draft.rates.map((r, i) => (
          <div key={i} className="flex items-end gap-2">
            <label className="flex-1"><span className={LABEL}>{t('couriers.form.method')}</span>
              <input className={`${INPUT} font-mono`} value={r.shipping_method} onChange={e => setRate(i, { shipping_method: e.target.value })} disabled={disabled} /></label>
            <label className="w-28"><span className={LABEL}>{t('couriers.form.fixed')}</span>
              <input inputMode="decimal" className={INPUT} value={r.fixed} onChange={e => setRate(i, { fixed: e.target.value })} disabled={disabled} /></label>
            <label className="w-28"><span className={LABEL}>{t('couriers.form.perKm')}</span>
              <input inputMode="decimal" className={INPUT} value={r.perKm} onChange={e => setRate(i, { perKm: e.target.value })} disabled={disabled} /></label>
            {canEdit && (
              <button type="button" onClick={() => set('rates', draft.rates.filter((_, j) => j !== i))}
                aria-label={t('couriers.form.removeRate', { method: r.shipping_method })} className="p-2 text-ink-4 hover:text-ink"><X size={13} /></button>
            )}
          </div>
        ))}
        {canEdit && (
          <button type="button" onClick={() => set('rates', [...draft.rates, { shipping_method: '', fixed: '0.00', perKm: '0.00' }])}
            className="flex items-center gap-1 px-2.5 py-1.5 rounded-lg border border-line text-ink-2 hover:bg-hover"><Plus size={12} /> {t('couriers.form.addRate')}</button>
        )}
      </fieldset>

      <label className="flex items-center gap-2 text-ink">
        <input type="checkbox" checked={draft.active} onChange={e => set('active', e.target.checked)} disabled={disabled} /> {t('couriers.form.active')}
      </label>

      {error && <p role="alert" className="text-danger">{error}</p>}
      {canEdit && (
        <div className="flex gap-2">
          <button type="submit" disabled={saving} className="h-8 px-3 rounded-md bg-accent-solid hover:bg-accent-solid-hover font-semibold text-white disabled:opacity-60">{t('couriers.form.save')}</button>
          <button type="button" onClick={() => navigate(courier ? `/couriers/${encodeURIComponent(courier.id)}` : '/couriers')} className="h-8 px-3 rounded-md border border-line text-ink-2 hover:bg-hover">{t('couriers.form.cancel')}</button>
          {courier && <button type="button" onClick={remove} className="h-8 px-3 rounded-md text-danger hover:bg-danger/10 ml-auto">{t('couriers.form.delete')}</button>}
        </div>
      )}
      {confirmDialog}
    </form>
  )
}
