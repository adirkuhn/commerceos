import { useCallback, useEffect, useState } from 'react'
import { Pencil } from 'lucide-react'
import { Link } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { apiErrorText } from '../api/apiErrorText'
import { useAuth } from '../auth/AuthContext'
import { RailSection } from '../documents/DocumentSheet'
import { getCustomFieldValues, listCustomFields, setCustomFieldValues } from './api'
import { labelIn, type CustomField, type CustomFieldEntity } from './types'

const inputClass = 'w-full px-3 py-1.5 text-xs rounded-lg bg-raised border border-line text-ink outline-none focus:ring-1 focus:ring-focus disabled:opacity-60'

type SaveState = 'saving' | 'saved' | 'failed'

// The shop's custom fields on one record, filled in inline: each field is
// saved on its own as soon as it changes (text when it loses focus). An
// issued invoice, final quote or booked incoming document shows its
// values read-only. Renders nothing while the shop has no fields here.
export function CustomFieldsPanel({ token, entity, entityId, fixed = false, canManage = false, rail = false, className }: {
  token: string
  entity: CustomFieldEntity
  entityId: string
  fixed?: boolean
  /** Shows a link to Settings > Custom fields. */
  canManage?: boolean
  /** In a document's side rail: one column, under a rail heading. */
  rail?: boolean
  /** Extra classes on the section (not in a rail). */
  className?: string
}) {
  const { t, i18n } = useTranslation('customfields')
  const [fields, setFields] = useState<CustomField[]>([])
  const [values, setValues] = useState<Record<string, string>>({})
  const [state, setState] = useState<Record<string, SaveState>>({})
  const [errors, setErrors] = useState<Record<string, string>>({})

  const load = useCallback(async () => {
    try {
      const defs = (await listCustomFields(token, entity)).filter(f => !f.archived_at)
      setFields(defs)
      if (defs.length === 0) return
      const vals = await getCustomFieldValues(token, entity, entityId)
      setValues(Object.fromEntries(vals.map(v => [v.field_id, v.value])))
    } catch {
      setFields([])
    }
  }, [token, entity, entityId])
  useEffect(() => { void load() }, [load])

  async function save(id: string, value: string) {
    setValues(prev => ({ ...prev, [id]: value }))
    setState(prev => ({ ...prev, [id]: 'saving' }))
    setErrors(prev => ({ ...prev, [id]: '' }))
    try {
      const vals = await setCustomFieldValues(token, entity, entityId, { [id]: value })
      const saved = vals.find(v => v.field_id === id)?.value ?? ''
      setValues(prev => ({ ...prev, [id]: saved }))
      setState(prev => ({ ...prev, [id]: 'saved' }))
    } catch (e) {
      setState(prev => ({ ...prev, [id]: 'failed' }))
      setErrors(prev => ({ ...prev, [id]: apiErrorText(e) ?? t('panel.failed') }))
    }
  }

  if (fields.length === 0) return null
  const lang = i18n.language
  const body = (
    <>
      {fixed && <p className="text-2xs text-ink-4">{t('panel.fixed')}</p>}
      <div className={rail ? 'grid gap-3' : 'grid gap-3 sm:grid-cols-2'}>
        {fields.map(f => (
          <FieldInput key={f.id} field={f} lang={lang} value={values[f.id] ?? ''} fixed={fixed} wide={!rail && f.type === 'long_text'}
            state={state[f.id]} error={errors[f.id]} onSave={v => void save(f.id, v)} />
        ))}
      </div>
      {canManage && (
        <Link to="/settings/custom-fields" className="inline-flex items-center gap-1 text-2xs text-accent hover:underline">
          <Pencil size={10} /> {t('panel.manage')}
        </Link>
      )}
    </>
  )
  if (rail) {
    return <RailSection title={t('panel.title')}><div data-testid="custom-fields-panel" className="space-y-3">{body}</div></RailSection>
  }
  return (
    <section aria-label={t('panel.title')} data-testid="custom-fields-panel" className={['space-y-3', className].filter(Boolean).join(' ')}>
      <h3 className="caps-label-widest text-2xs font-bold text-ink-3">{t('panel.title')}</h3>
      {body}
    </section>
  )
}

/** CustomFieldsPanel as the signed-in user. */
export function MyCustomFieldsPanel(props: Omit<Parameters<typeof CustomFieldsPanel>[0], 'token'>) {
  const { token } = useAuth()
  return <CustomFieldsPanel token={token ?? ''} {...props} />
}

function FieldInput({ field: f, lang, value, fixed, wide, state, error, onSave }: {
  field: CustomField
  lang: string
  value: string
  fixed: boolean
  wide: boolean
  state?: SaveState
  error?: string
  onSave: (value: string) => void
}) {
  const { t } = useTranslation('customfields')
  const [draft, setDraft] = useState(value)
  const [shown, setShown] = useState(value)
  // A saved or reloaded value replaces what is typed.
  if (value !== shown) {
    setShown(value)
    setDraft(value)
  }
  const id = `cf-${f.id}`
  const label = labelIn(f.labels, lang)
  const commit = () => { if (draft !== value) onSave(draft) }

  let input: React.ReactNode
  switch (f.type) {
    case 'boolean':
      input = (
        <select id={id} value={value} disabled={fixed} onChange={e => onSave(e.target.value)} className={inputClass}>
          <option value="">{t('panel.none')}</option>
          <option value="true">{t('panel.yes')}</option>
          <option value="false">{t('panel.no')}</option>
        </select>
      )
      break
    case 'select':
      input = (
        <select id={id} value={value} disabled={fixed} onChange={e => onSave(e.target.value)} className={inputClass}>
          <option value="">{t('panel.choose')}</option>
          {f.options.map(o => <option key={o.key} value={o.key}>{labelIn(o.labels, lang)}</option>)}
        </select>
      )
      break
    case 'date':
      input = <input id={id} type="date" value={draft} disabled={fixed} onChange={e => setDraft(e.target.value)} onBlur={commit} className={inputClass} />
      break
    case 'long_text':
      input = <textarea id={id} rows={3} value={draft} disabled={fixed} maxLength={4000} onChange={e => setDraft(e.target.value)} onBlur={commit} className={inputClass} />
      break
    default:
      input = (
        <input id={id} type={f.type === 'number' ? 'text' : f.type === 'url' ? 'url' : f.type === 'email' ? 'email' : 'text'}
          inputMode={f.type === 'number' ? 'decimal' : undefined} value={draft} disabled={fixed} maxLength={500}
          onChange={e => setDraft(e.target.value)} onBlur={commit} onKeyDown={e => { if (e.key === 'Enter') commit() }} className={inputClass} />
      )
  }
  return (
    <div className={wide ? 'sm:col-span-2' : undefined}>
      <div className="mb-1 flex items-center justify-between gap-2">
        <label htmlFor={id} className="text-2xs font-medium text-ink-4">
          {label}{f.required && <span className="text-ink-4"> · {t('panel.required')}</span>}
        </label>
        {state === 'saving' && <span className="text-2xs text-ink-4">{t('panel.saving')}</span>}
        {state === 'saved' && <span className="text-2xs text-ink-4">{t('panel.saved')}</span>}
      </div>
      {input}
      {error && <p role="alert" className="mt-1 text-2xs text-danger">{error}</p>}
    </div>
  )
}
