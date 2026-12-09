import { useEffect, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useNavigate } from 'react-router-dom'
import { ArrowLeft } from 'lucide-react'
import * as api from '../courierApi'
import { getTenantSettings } from '../../settings/api'
import { listVatCodes } from '../../bookkeeping/api'
import { useConfirm } from '../../components/common/useConfirm'
import { apiErrorText } from '../../api/apiErrorText'
import { FormCard, ToggleRow } from '../../pms/FormCard'
import { useUsedShippingMethods } from '../../shipping/methods/useUsedShippingMethods'
import { draftOf, emptyDraft, inputOf, type CourierDraft } from './courierForm'
import { ContactCard } from './form/ContactCard'
import { PayCard } from './form/PayCard'
import { MethodRatesCard } from './form/MethodRatesCard'
import type { Courier } from '../courierTypes'

const FORM_ID = 'courier-form'

// The shop's purchase VAT rates in %, for quick choices; none when the
// shop has no VAT codes (the percentage can always be typed).
function usePurchaseVatRates(token: string): number[] {
  const [rates, setRates] = useState<number[]>([])
  useEffect(() => {
    if (!token) return
    let live = true
    listVatCodes(token)
      .then(codes => { if (live) setRates([...new Set(codes.filter(c => c.kind === 'purchase' && c.active && !c.country).map(c => c.rate_basis_points / 100))]) })
      .catch(() => { if (live) setRates([]) })
    return () => { live = false }
  }, [token])
  return rates
}

// Adds a courier (courier null) or edits one, in cards: who it is, what
// it is paid, rates per shipping method, and whether it takes orders.
export function CourierForm({ token, courier, canEdit }: { token: string; courier: Courier | null; canEdit: boolean }) {
  const { t } = useTranslation('deliveries')
  const navigate = useNavigate()
  const { confirm, confirmDialog } = useConfirm()
  const { methods } = useUsedShippingMethods(token)
  const vatRates = usePurchaseVatRates(token)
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
  const back = courier ? `/couriers/${encodeURIComponent(courier.id)}` : '/couriers'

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
    if (!courier || !await confirm({ title: t('couriers.form.deleteConfirm', { name: courier.name }), message: t('couriers.form.deleteText'), confirmLabel: t('couriers.form.delete'), destructive: true })) return
    try {
      await api.deleteCourier(token, courier.id)
      navigate('/couriers')
    } catch (err) {
      setError(apiErrorText(err) ?? t('couriers.form.saveFailed'))
    }
  }

  const disabled = !canEdit || saving
  return (
    <div className="flex flex-col h-full">
      <div className="flex items-center justify-between px-6 py-4 border-b border-line bg-sunken shrink-0">
        <div>
          <Link to={back} className="flex items-center gap-1 text-2xs font-medium text-ink-4 hover:text-ink-2 transition-colors mb-1">
            <ArrowLeft size={12} /> {courier ? courier.name : t('couriers.title')}
          </Link>
          <h1 className="text-xl font-semibold text-ink leading-tight">{courier ? t('couriers.form.editTitle', { name: courier.name }) : t('couriers.form.newTitle')}</h1>
        </div>
        {canEdit && (
          <div className="flex items-center gap-2">
            <Link to={back} className="px-4 py-2 rounded-lg border border-line bg-raised text-xs font-semibold text-ink-2 hover:bg-hover transition-colors">{t('couriers.form.cancel')}</Link>
            <button type="submit" form={FORM_ID} disabled={saving}
              className="px-4 py-2 rounded-lg bg-accent-solid text-white text-xs font-semibold hover:bg-accent-solid-hover disabled:opacity-50 transition-colors">
              {saving ? t('couriers.form.saving') : t('couriers.form.save')}
            </button>
          </div>
        )}
      </div>

      <div className="flex-1 overflow-y-auto">
        <form id={FORM_ID} onSubmit={save} className="max-w-2xl mx-auto p-6 space-y-5">
          {!canEdit && <p className="text-xs text-ink-4">{t('couriers.form.readOnly')}</p>}
          {error && <p role="alert" className="text-xs text-danger bg-danger/10 rounded-lg px-3 py-2">{error}</p>}
          <ContactCard draft={draft} set={set} disabled={disabled} />
          <PayCard draft={draft} set={set} vatRates={vatRates} disabled={disabled} />
          <MethodRatesCard draft={draft} set={set} methods={methods} disabled={disabled} />
          <FormCard title={t('couriers.form.statusTitle')} description={t('couriers.form.statusText')}>
            <ToggleRow label={t('couriers.form.active')} checked={draft.active} onChange={() => { if (!disabled) set('active', !draft.active) }} />
          </FormCard>
          {courier && canEdit && (
            <div className="flex items-center justify-between rounded-xl border border-danger/30 p-4">
              <div>
                <p className="text-xs font-semibold text-ink">{t('couriers.form.delete')}</p>
                <p className="text-2xs text-ink-4">{t('couriers.form.deleteText')}</p>
              </div>
              <button type="button" onClick={remove} className="px-3 py-1.5 rounded-lg text-xs font-semibold text-danger hover:bg-danger/10">{t('couriers.form.delete')}</button>
            </div>
          )}
        </form>
      </div>
      {confirmDialog}
    </div>
  )
}
