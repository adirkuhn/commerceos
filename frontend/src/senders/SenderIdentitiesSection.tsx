import { useRef, useState, type FormEvent, type ReactNode } from 'react'
import clsx from 'clsx'
import { Archive, ArchiveRestore, ImagePlus, Pencil, Plus, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { readLogo, logoSrc } from '../layouts/logo'
import { VatCheckButton } from '../lookups/VatCheckButton'
import { countryOptions } from '../settings/company/countries'
import { useCompanyProfile } from '../settings/company/useCompanyProfile'
import type { CompanyProfile } from '../settings/company/types'
import { archiveSenderIdentity, createSenderIdentity, restoreSenderIdentity, updateSenderIdentity } from './api'
import { useSenderIdentities } from './useSenderIdentities'
import type { SenderIdentity, SenderIdentityInput } from './types'

// Settings roles that may change them (the backend's RequireRoleForWrites).
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

export const EMPTY_SENDER: SenderIdentityInput = {
  trading_name: '', legal_name: '', vat_number: '', chamber_of_commerce: '',
  address: { street: '', house_number: '', postal_code: '', city: '', country: '' },
  email: '', reply_to: '', phone: '', website: '', iban: '', bic: '', bank_account_name: '', logo: null,
}

export function inputOf(i: SenderIdentity): SenderIdentityInput {
  return {
    trading_name: i.trading_name, legal_name: i.legal_name, vat_number: i.vat_number, chamber_of_commerce: i.chamber_of_commerce,
    address: { ...i.address }, email: i.email, reply_to: i.reply_to, phone: i.phone, website: i.website,
    iban: i.iban, bic: i.bic, bank_account_name: i.bank_account_name, logo: i.logo,
  }
}

const inputClass = 'w-full px-3 py-2 text-sm rounded-lg bg-surface border border-line text-ink placeholder-ink-4 focus:outline-none focus:ring-2 focus:ring-focus/60'

// Settings > Company > Sender identities: the other trading names the
// shop's documents can go out as. The company profile stays the shop's
// own identity; what an identity leaves empty prints the company's.
export function SenderIdentitiesSection() {
  const { t } = useTranslation(['senders', 'settings'])
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const { identities, loading, failed, reload } = useSenderIdentities(token ?? '')
  const { profile } = useCompanyProfile(token ?? '')
  // The identity being edited: an id, 'new', or none.
  const [editing, setEditing] = useState<string | null>(null)
  const [error, setError] = useState('')

  async function setArchived(i: SenderIdentity, archive: boolean) {
    setError('')
    try {
      await (archive ? archiveSenderIdentity : restoreSenderIdentity)(token ?? '', i.id)
      await reload()
    } catch (e) {
      setError(apiErrorText(e) ?? t('section.failed'))
    }
  }

  const inUse = identities.filter(i => !i.archived_at)
  const archived = identities.filter(i => i.archived_at)
  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-ink mb-1">{t('settings:sections.senders')}</h2>
          <p className="text-xs text-ink-4">{t('section.subtitle')}</p>
          {!canEdit && <p className="mt-2 text-xs text-ink-3">{t('section.readOnly')}</p>}
        </div>
        {canEdit && editing === null && (
          <button type="button" onClick={() => setEditing('new')}
            className="flex shrink-0 items-center gap-1.5 px-3 py-2 rounded-lg bg-accent-solid text-on-accent text-xs font-semibold hover:opacity-90">
            <Plus size={13} /> {t('section.add')}
          </button>
        )}
      </div>

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {loading && <p className="text-sm text-ink-4">{t('section.loading')}</p>}
      {failed && <p role="alert" className="text-sm text-danger">{t('section.loadFailed')}</p>}

      {editing === 'new' && (
        <SenderEditor token={token ?? ''} profile={profile} initial={EMPTY_SENDER}
          onSaved={async () => { setEditing(null); await reload() }} onCancel={() => setEditing(null)} />
      )}

      {!loading && !failed && identities.length === 0 && editing !== 'new' && (
        <p className="rounded-lg border border-dashed border-line p-4 text-sm text-ink-3">{t('section.empty')}</p>
      )}

      <ul className="space-y-3">
        {inUse.map(i => editing === i.id
          ? <li key={i.id}><SenderEditor token={token ?? ''} profile={profile} id={i.id} initial={inputOf(i)}
            onSaved={async () => { setEditing(null); await reload() }} onCancel={() => setEditing(null)} /></li>
          : <SenderRow key={i.id} identity={i} canEdit={canEdit && editing === null} onEdit={() => setEditing(i.id)} onArchive={() => void setArchived(i, true)} />)}
      </ul>

      {archived.length > 0 && (
        <div className="space-y-3">
          <h3 className="caps-label-widest text-2xs font-bold text-ink-3">{t('section.archived')}</h3>
          <ul className="space-y-3">
            {archived.map(i => <SenderRow key={i.id} identity={i} canEdit={canEdit && editing === null} onRestore={() => void setArchived(i, false)} />)}
          </ul>
        </div>
      )}
    </div>
  )
}

function SenderRow({ identity: i, canEdit, onEdit, onArchive, onRestore }: {
  identity: SenderIdentity
  canEdit: boolean
  onEdit?: () => void
  onArchive?: () => void
  onRestore?: () => void
}) {
  const { t } = useTranslation('senders')
  const place = [i.address.city, i.email].filter(Boolean).join(' · ')
  return (
    <li className={clsx('flex items-center gap-3 rounded-lg border border-line bg-raised p-3', i.archived_at && 'opacity-70')}
      data-testid="sender-identity-row">
      {i.logo
        ? <img src={logoSrc(i.logo)} alt="" className="h-8 w-8 rounded object-contain bg-surface" />
        : <span aria-hidden className="h-8 w-8 rounded bg-sunken" />}
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium text-ink">{i.trading_name}</p>
        <p className="truncate text-xs text-ink-4">{place || t('row.companyDetails')}</p>
      </div>
      {canEdit && onEdit && (
        <button type="button" onClick={onEdit} aria-label={t('row.edit', { name: i.trading_name })}
          className="flex items-center gap-1 px-2 py-1 rounded text-xs text-ink-2 hover:bg-hover"><Pencil size={12} /> {t('row.editShort')}</button>
      )}
      {canEdit && onArchive && (
        <button type="button" onClick={onArchive} aria-label={t('row.archive', { name: i.trading_name })}
          className="flex items-center gap-1 px-2 py-1 rounded text-xs text-ink-2 hover:bg-hover"><Archive size={12} /> {t('row.archiveShort')}</button>
      )}
      {canEdit && onRestore && (
        <button type="button" onClick={onRestore} aria-label={t('row.restore', { name: i.trading_name })}
          className="flex items-center gap-1 px-2 py-1 rounded text-xs text-ink-2 hover:bg-hover"><ArchiveRestore size={12} /> {t('row.restoreShort')}</button>
      )}
    </li>
  )
}

// SenderEditor adds an identity (no id) or changes one.
export function SenderEditor({ token, profile, id, initial, onSaved, onCancel }: {
  token: string
  profile: CompanyProfile | null
  id?: string
  initial: SenderIdentityInput
  onSaved: () => Promise<void> | void
  onCancel: () => void
}) {
  const { t } = useTranslation('senders')
  const [draft, setDraft] = useState<SenderIdentityInput>(initial)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const fileRef = useRef<HTMLInputElement>(null)

  const set = <K extends keyof SenderIdentityInput>(key: K, value: SenderIdentityInput[K]) => setDraft(d => ({ ...d, [key]: value }))
  const setAddress = (key: keyof SenderIdentityInput['address'], value: string) => setDraft(d => ({ ...d, address: { ...d.address, [key]: value } }))

  async function pickLogo(file: File | undefined) {
    if (!file) return
    const { logo, problem } = await readLogo(file)
    if (problem) {
      setError(t(problem === 'type' ? 'editor.logoType' : 'editor.logoSize'))
      return
    }
    setError('')
    set('logo', logo as SenderIdentityInput['logo'])
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      if (id) await updateSenderIdentity(token, id, draft)
      else await createSenderIdentity(token, draft)
      await onSaved()
    } catch (err) {
      setError(apiErrorText(err) ?? t('editor.failed'))
    } finally {
      setSaving(false)
    }
  }

  const field = (key: string, label: string, value: string, onChange: (v: string) => void, opts: { placeholder?: string; type?: string; required?: boolean; className?: string; after?: ReactNode } = {}) => (
    <div className={opts.className}>
      <label htmlFor={`sender-${key}`} className="block text-xs font-medium text-ink-2 mb-1.5">{label}</label>
      <input id={`sender-${key}`} type={opts.type ?? 'text'} value={value} required={opts.required} placeholder={opts.placeholder}
        onChange={e => onChange(e.target.value)} className={inputClass} />
      {opts.after}
    </div>
  )
  const company = profile
  const countries = countryOptions(draft.address.country)

  return (
    <form onSubmit={submit} noValidate aria-label={id ? t('editor.editTitle') : t('editor.newTitle')}
      className="space-y-5 rounded-lg border border-line bg-raised p-4 shadow-panel">
      <h3 className="text-sm font-semibold text-ink">{id ? t('editor.editTitle') : t('editor.newTitle')}</h3>

      <SenderHeaderPreview input={draft} profile={company} />

      <fieldset className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.name')}</legend>
        {field('trading-name', t('editor.tradingName'), draft.trading_name, v => set('trading_name', v), { required: true })}
        {field('legal-name', t('editor.legalName'), draft.legal_name, v => set('legal_name', v), { placeholder: company?.legal_name })}
      </fieldset>

      <fieldset className="grid grid-cols-1 gap-3 sm:grid-cols-6">
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.address')}</legend>
        <p className="sm:col-span-6 -mt-1 text-2xs text-ink-4">{t('editor.addressHelp')}</p>
        {field('street', t('editor.street'), draft.address.street, v => setAddress('street', v), { className: 'sm:col-span-4' })}
        {field('house-number', t('editor.houseNumber'), draft.address.house_number, v => setAddress('house_number', v), { className: 'sm:col-span-2' })}
        {field('postal-code', t('editor.postalCode'), draft.address.postal_code, v => setAddress('postal_code', v), { className: 'sm:col-span-2' })}
        {field('city', t('editor.city'), draft.address.city, v => setAddress('city', v), { className: 'sm:col-span-2' })}
        <div className="sm:col-span-2">
          <label htmlFor="sender-country" className="block text-xs font-medium text-ink-2 mb-1.5">{t('editor.country')}</label>
          <select id="sender-country" value={draft.address.country} onChange={e => setAddress('country', e.target.value)} className={inputClass}>
            <option value="">{t('editor.noCountry')}</option>
            {countries.map(c => <option key={c.code} value={c.code}>{c.name}</option>)}
          </select>
        </div>
      </fieldset>

      <fieldset className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.contact')}</legend>
        {field('email', t('editor.email'), draft.email, v => set('email', v), { type: 'email', placeholder: company?.email })}
        {field('reply-to', t('editor.replyTo'), draft.reply_to, v => set('reply_to', v), { type: 'email' })}
        <p className="sm:col-span-2 -mt-1 text-2xs text-ink-4">{t('editor.emailHelp')}</p>
        {field('phone', t('editor.phone'), draft.phone, v => set('phone', v), { placeholder: company?.phone })}
        {field('website', t('editor.website'), draft.website, v => set('website', v), { placeholder: company?.website })}
      </fieldset>

      <fieldset className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.bank')}</legend>
        <p className="sm:col-span-2 -mt-1 text-2xs text-ink-4">{t('editor.bankHelp')}</p>
        {field('iban', t('editor.iban'), draft.iban, v => set('iban', v), { placeholder: company?.iban, className: 'sm:col-span-2' })}
        {field('bic', t('editor.bic'), draft.bic, v => set('bic', v))}
        {field('account-holder', t('editor.accountHolder'), draft.bank_account_name, v => set('bank_account_name', v))}
      </fieldset>

      <fieldset className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.registration')}</legend>
        <p className="sm:col-span-2 -mt-1 text-2xs text-ink-4">{t('editor.registrationHelp')}</p>
        {field('vat-number', t('editor.vatNumber'), draft.vat_number, v => set('vat_number', v), {
          placeholder: company?.vat_number, after: <VatCheckButton id="sender-vat-number" vatNumber={draft.vat_number} />,
        })}
        {field('coc', t('editor.coc'), draft.chamber_of_commerce, v => set('chamber_of_commerce', v), { placeholder: company?.chamber_of_commerce })}
      </fieldset>

      <fieldset>
        <legend className="mb-2 text-xs font-semibold text-ink-3">{t('editor.logo')}</legend>
        <p className="mb-2 text-2xs text-ink-4">{t('editor.logoHelp')}</p>
        <div className="flex items-center gap-3">
          {draft.logo && <img src={logoSrc(draft.logo)} alt={t('editor.logoAlt')} className="h-12 max-w-[8rem] object-contain rounded bg-surface" />}
          <input ref={fileRef} id="sender-logo" type="file" accept="image/png,image/jpeg" className="sr-only"
            onChange={e => { void pickLogo(e.target.files?.[0]); e.target.value = '' }} />
          <label htmlFor="sender-logo" className="flex cursor-pointer items-center gap-1.5 px-3 py-1.5 rounded-lg border border-line text-xs text-ink-2 hover:bg-hover">
            <ImagePlus size={13} /> {draft.logo ? t('editor.replaceLogo') : t('editor.uploadLogo')}
          </label>
          {draft.logo && (
            <button type="button" onClick={() => set('logo', null)} className="flex items-center gap-1 px-2 py-1.5 rounded-lg text-xs text-ink-3 hover:bg-hover">
              <Trash2 size={12} /> {t('editor.removeLogo')}
            </button>
          )}
        </div>
      </fieldset>

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      <div className="flex justify-end gap-2">
        <button type="button" onClick={onCancel} className="px-3 py-2 rounded-lg text-xs text-ink-2 hover:bg-hover">{t('editor.cancel')}</button>
        <button type="submit" disabled={saving}
          className="px-3 py-2 rounded-lg bg-accent-solid text-on-accent text-xs font-semibold hover:opacity-90 disabled:opacity-50">
          {saving ? t('editor.saving') : t('editor.save')}
        </button>
      </div>
    </form>
  )
}

// SenderHeaderPreview is how the top of a document reads as this
// identity: its own details, the company's where it has none.
export function SenderHeaderPreview({ input, profile }: { input: SenderIdentityInput; profile: CompanyProfile | null }) {
  const { t } = useTranslation('senders')
  const a = input.address
  const own = a.street || a.house_number || a.postal_code || a.city || a.country
  const address = own ? a : profile?.address
  const lines = address ? [`${address.street} ${address.house_number}`.trim(), `${address.postal_code} ${address.city}`.trim()].filter(Boolean) : []
  const email = input.email || profile?.email || ''
  const iban = input.iban || profile?.iban || ''
  return (
    <div aria-label={t('preview.label')} data-testid="sender-preview" className="flex items-start justify-between gap-4 rounded-lg border border-line bg-surface p-4">
      <div className="min-w-0 space-y-0.5 text-xs text-ink-2">
        <p className="text-sm font-semibold text-ink">{input.trading_name || t('preview.noName')}</p>
        {lines.map(l => <p key={l}>{l}</p>)}
        {email && <p>{email}</p>}
        {iban && <p className="tabular-nums">{iban}</p>}
        <p className="pt-1 text-2xs text-ink-4">{t('preview.legalName', { name: input.legal_name || profile?.legal_name || '' })}</p>
      </div>
      {input.logo
        ? <img src={logoSrc(input.logo)} alt={t('editor.logoAlt')} className="h-12 max-w-[8rem] object-contain" />
        : <p className="text-2xs text-ink-4">{t('preview.layoutLogo')}</p>}
    </div>
  )
}
