import { useCallback, useEffect, useState, type FormEvent } from 'react'
import clsx from 'clsx'
import { Archive, ArchiveRestore, ArrowDown, ArrowUp, Pencil, Plus, X } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuth } from '../auth/AuthContext'
import { apiErrorText } from '../api/apiErrorText'
import { archiveCustomField, createCustomField, listCustomFields, reorderCustomFields, restoreCustomField, updateCustomField } from './api'
import {
  ENTITIES, LABEL_LANGUAGES, PRINTABLE, TYPES, labelIn,
  type CustomField, type CustomFieldEntity, type CustomFieldInput, type CustomFieldOption, type CustomFieldType, type Labels,
} from './types'

// Roles that may change the fields (the backend checks too).
const EDITOR_ROLES = ['customer_owner', 'customer_admin', 'super_admin']

const inputClass = 'w-full px-3 py-2 text-sm rounded-lg bg-surface border border-line text-ink placeholder-ink-4 focus:outline-none focus:ring-2 focus:ring-focus/60'

// Settings > Data & import > Custom fields: the shop's own extra fields,
// per kind of record. Fields are archived, never deleted.
export function CustomFieldsSection() {
  const { t, i18n } = useTranslation(['customfields', 'settings'])
  const { token, user } = useAuth()
  const canEdit = EDITOR_ROLES.includes(user?.role ?? '')
  const [entity, setEntity] = useState<CustomFieldEntity>('customer')
  const [fields, setFields] = useState<CustomField[]>([])
  const [loading, setLoading] = useState(true)
  const [failed, setFailed] = useState(false)
  const [editing, setEditing] = useState<string | null>(null)
  const [error, setError] = useState('')

  const reload = useCallback(async () => {
    try {
      setFields(await listCustomFields(token ?? '', entity))
      setFailed(false)
    } catch {
      setFailed(true)
    } finally {
      setLoading(false)
    }
  }, [token, entity])
  useEffect(() => { setLoading(true); setEditing(null); void reload() }, [reload])

  async function act(f: () => Promise<unknown>) {
    setError('')
    try {
      await f()
      await reload()
    } catch (e) {
      setError(apiErrorText(e) ?? t('section.failed'))
    }
  }

  const lang = i18n.language
  const inUse = fields.filter(f => !f.archived_at)
  const archived = fields.filter(f => f.archived_at)

  // move swaps a field in use with its neighbour; archived ones go last.
  function move(index: number, by: number) {
    const ids = inUse.map(f => f.id)
    ;[ids[index], ids[index + by]] = [ids[index + by], ids[index]]
    void act(() => reorderCustomFields(token ?? '', entity, [...ids, ...archived.map(f => f.id)]))
  }
  const entityName = t(`entities.${entity}`)
  return (
    <div className="max-w-2xl space-y-6">
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 className="text-base font-semibold text-ink mb-1">{t('settings:sections.customFields')}</h2>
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

      <div role="tablist" aria-label={t('settings:sections.customFields')} className="flex flex-wrap gap-1">
        {ENTITIES.map(e => (
          <button key={e} type="button" role="tab" aria-selected={e === entity} onClick={() => setEntity(e)}
            className={clsx('px-3 py-1.5 rounded-lg text-xs font-medium border',
              e === entity ? 'bg-accent/10 border-accent text-accent' : 'border-line text-ink-3 hover:text-ink')}>
            {t(`entities.${e}`)}
          </button>
        ))}
      </div>

      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      {loading && <p className="text-sm text-ink-4">{t('section.loading')}</p>}
      {failed && <p role="alert" className="text-sm text-danger">{t('section.loadFailed')}</p>}

      {editing === 'new' && (
        <FieldEditor entity={entity} onCancel={() => setEditing(null)}
          onSave={async (key, input) => { await createCustomField(token ?? '', { ...input, entity, key }); setEditing(null); await reload() }} />
      )}

      {!loading && !failed && inUse.length === 0 && editing !== 'new' && (
        <p className="rounded-lg border border-dashed border-line p-4 text-sm text-ink-3">{t('section.empty', { entity: entityName.toLowerCase() })}</p>
      )}

      <ul className="space-y-2">
        {inUse.map((f, i) => editing === f.id
          ? <li key={f.id}><FieldEditor entity={entity} field={f} onCancel={() => setEditing(null)}
            onSave={async (_, input) => { await updateCustomField(token ?? '', f.id, input); setEditing(null); await reload() }} /></li>
          : (
            <FieldRow key={f.id} field={f} lang={lang}>
              {canEdit && editing === null && (
                <>
                  <IconButton label={t('section.moveUp', { name: labelIn(f.labels, lang) })} disabled={i === 0} onClick={() => move(i, -1)}><ArrowUp size={13} /></IconButton>
                  <IconButton label={t('section.moveDown', { name: labelIn(f.labels, lang) })} disabled={i === inUse.length - 1}
                    onClick={() => move(i, 1)}><ArrowDown size={13} /></IconButton>
                  <IconButton label={t('section.edit')} onClick={() => setEditing(f.id)}><Pencil size={13} /></IconButton>
                  <IconButton label={t('section.archive')} onClick={() => void act(() => archiveCustomField(token ?? '', f.id))}><Archive size={13} /></IconButton>
                </>
              )}
            </FieldRow>
          ))}
      </ul>

      {archived.length > 0 && (
        <div className="space-y-2">
          <h3 className="caps-label-widest text-2xs font-bold text-ink-3">{t('section.archived')}</h3>
          <ul className="space-y-2">
            {archived.map(f => (
              <FieldRow key={f.id} field={f} lang={lang} archived>
                {canEdit && editing === null && (
                  <IconButton label={t('section.restore')} onClick={() => void act(() => restoreCustomField(token ?? '', f.id))}><ArchiveRestore size={13} /></IconButton>
                )}
              </FieldRow>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}

function FieldRow({ field: f, lang, archived = false, children }: { field: CustomField; lang: string; archived?: boolean; children?: React.ReactNode }) {
  const { t } = useTranslation('customfields')
  return (
    <li data-testid="custom-field-row" className={clsx('flex items-center gap-3 rounded-lg border border-line bg-raised px-3 py-2', archived && 'opacity-70')}>
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-medium text-ink">{labelIn(f.labels, lang)}</p>
        <p className="text-2xs text-ink-4">
          <span className="font-mono">{f.key}</span> · {t(`types.${f.type}`)}
          {f.required && <> · {t('section.required')}</>}
          {f.show_on_pdf && <> · {t('section.onPdf')}</>}
        </p>
      </div>
      <div className="flex items-center gap-1">{children}</div>
    </li>
  )
}

function IconButton({ label, onClick, disabled, children }: { label: string; onClick: () => void; disabled?: boolean; children: React.ReactNode }) {
  return (
    <button type="button" aria-label={label} title={label} disabled={disabled} onClick={onClick}
      className="p-1.5 rounded-md text-ink-3 hover:text-ink hover:bg-surface disabled:opacity-30">
      {children}
    </button>
  )
}

/** keyOf suggests a key from a name: lower-case, underscores. */
export function keyOf(name: string): string {
  const k = name.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase().replace(/[^a-z0-9]+/g, '_').replace(/^_+|_+$/g, '')
  return (/^[a-z]/.test(k) ? k : k ? `f_${k}` : '').slice(0, 40)
}

function FieldEditor({ entity, field, onSave, onCancel }: {
  entity: CustomFieldEntity
  field?: CustomField
  onSave: (key: string, input: CustomFieldInput) => Promise<void>
  onCancel: () => void
}) {
  const { t, i18n } = useTranslation('customfields')
  const [labels, setLabels] = useState<Labels>(field?.labels ?? {})
  const [key, setKey] = useState(field?.key ?? '')
  const [keyTouched, setKeyTouched] = useState(false)
  const [type, setType] = useState<CustomFieldType>(field?.type ?? 'text')
  const [options, setOptions] = useState<CustomFieldOption[]>(field?.options?.length ? field.options : [{ key: '', labels: {} }])
  const [required, setRequired] = useState(field?.required ?? false)
  const [showOnPdf, setShowOnPdf] = useState(field?.show_on_pdf ?? false)
  const [saving, setSaving] = useState(false)
  const [error, setError] = useState('')
  const printable = PRINTABLE.includes(entity)
  const lang = i18n.language

  function setLabel(l: string, v: string) {
    setLabels(prev => ({ ...prev, [l]: v }))
    if (!field && !keyTouched && l === LABEL_LANGUAGES.find(x => x === lang || x === 'en')) setKey(keyOf(v))
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    setSaving(true)
    setError('')
    try {
      const opts = type === 'select'
        ? options.filter(o => labelIn(o.labels, lang)).map(o => ({ key: o.key || keyOf(labelIn(o.labels, lang)), labels: o.labels }))
        : undefined
      await onSave(key, { labels, type, options: opts, required, show_on_pdf: printable && showOnPdf })
    } catch (err) {
      setError(apiErrorText(err) ?? t('section.failed'))
    } finally {
      setSaving(false)
    }
  }

  const title = field ? t('editor.editTitle', { name: labelIn(field.labels, lang) }) : t('editor.newTitle', { entity: t(`entities.${entity}`).toLowerCase() })
  return (
    <form onSubmit={e => void submit(e)} aria-label={title} className="space-y-4 rounded-lg border border-line bg-raised p-4">
      <h3 className="text-sm font-semibold text-ink">{title}</h3>
      <fieldset className="space-y-2">
        <legend className="mb-1 text-xs font-medium text-ink-3">{t('editor.labels')}</legend>
        {LABEL_LANGUAGES.map(l => (
          <label key={l} className="block">
            <span className="sr-only">{t('editor.labelIn', { language: t(`editor.languages.${l}`) })}</span>
            <div className="flex items-center gap-2">
              <span className="w-8 text-2xs font-mono text-ink-4">{l}</span>
              <input value={labels[l] ?? ''} maxLength={80} onChange={e => setLabel(l, e.target.value)} className={inputClass}
                aria-label={t('editor.labelIn', { language: t(`editor.languages.${l}`) })} />
            </div>
          </label>
        ))}
      </fieldset>
      {!field && (
        <div>
          <label htmlFor="custom-field-key" className="mb-1 block text-xs font-medium text-ink-3">{t('editor.key')}</label>
          <input id="custom-field-key" value={key} maxLength={40} aria-describedby="custom-field-key-hint"
            onChange={e => { setKeyTouched(true); setKey(e.target.value) }} className={clsx(inputClass, 'font-mono')} />
          <p id="custom-field-key-hint" className="mt-1 text-2xs text-ink-4">{t('editor.keyHint')}</p>
        </div>
      )}
      <label className="block">
        <span className="mb-1 block text-xs font-medium text-ink-3">{t('editor.type')}</span>
        <select value={type} onChange={e => setType(e.target.value as CustomFieldType)} className={inputClass}>
          {TYPES.map(ty => <option key={ty} value={ty}>{t(`types.${ty}`)}</option>)}
        </select>
      </label>
      {type === 'select' && (
        <fieldset className="space-y-2">
          <legend className="mb-1 text-xs font-medium text-ink-3">{t('editor.options')}</legend>
          {options.map((o, i) => (
            <div key={i} className="flex items-center gap-2">
              <input aria-label={t('editor.optionLabel', { n: i + 1 })} value={labelIn(o.labels, lang)} maxLength={80} className={inputClass}
                onChange={e => setOptions(prev => prev.map((p, j) => j === i ? { ...p, labels: { ...p.labels, [LABEL_LANGUAGES.includes(lang as 'en') ? lang : 'en']: e.target.value } } : p))} />
              <IconButton label={t('editor.removeOption', { n: i + 1 })} disabled={options.length === 1}
                onClick={() => setOptions(prev => prev.filter((_, j) => j !== i))}><X size={13} /></IconButton>
            </div>
          ))}
          <button type="button" onClick={() => setOptions(prev => [...prev, { key: '', labels: {} }])}
            className="flex items-center gap-1 text-xs text-accent hover:underline"><Plus size={12} /> {t('editor.addOption')}</button>
        </fieldset>
      )}
      <label className="flex items-center gap-2 text-sm text-ink">
        <input type="checkbox" checked={required} onChange={e => setRequired(e.target.checked)} /> {t('editor.required')}
      </label>
      {printable && (
        <label className="flex items-center gap-2 text-sm text-ink">
          <input type="checkbox" checked={showOnPdf} onChange={e => setShowOnPdf(e.target.checked)} /> {t('editor.showOnPdf')}
        </label>
      )}
      {error && <p role="alert" className="text-sm text-danger">{error}</p>}
      <div className="flex gap-2">
        <button type="submit" disabled={saving} className="px-3 py-2 rounded-lg bg-accent-solid text-on-accent text-xs font-semibold hover:opacity-90 disabled:opacity-50">
          {saving ? t('editor.saving') : t('editor.save')}
        </button>
        <button type="button" onClick={onCancel} className="px-3 py-2 rounded-lg border border-line text-xs text-ink-3 hover:text-ink">{t('editor.cancel')}</button>
      </div>
    </form>
  )
}
