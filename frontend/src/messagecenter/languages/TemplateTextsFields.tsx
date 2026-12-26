import { useTranslation } from 'react-i18next'
import clsx from 'clsx'
import type { MessageChannel, TemplateLanguage, TemplateText } from '../types'
import { LANGUAGE_NAME_KEYS, TEMPLATE_LANGUAGES, draftOf, isMissing, type TextDraft, type TextDrafts } from './templateTexts'

interface Props {
  drafts: TextDrafts
  // The language of the template's own words (the shop's for a new one).
  own: TemplateLanguage
  active: TemplateLanguage
  onActive: (l: TemplateLanguage) => void
  channels: MessageChannel[]
  onChange: (l: TemplateLanguage, d: TextDraft) => void
  // The built-in words per language, for a template made from a default.
  builtIn?: Partial<Record<TemplateLanguage, TemplateText>>
  // The visual editor keeps its own design: say so under the body.
  designHint?: boolean
}

const fieldClass = 'w-full px-3 py-2 text-xs rounded-lg bg-surface border border-line text-ink-2 outline-none focus:ring-1 focus:ring-focus'

// TemplateTextsFields is a template's words with a tab per language
// (#297 part 4): each tab says whether the language is missing -- a
// customer who reads it then gets the whole message in the shop's
// language -- and a missing one can start from the built-in text.
export function TemplateTextsFields({ drafts, own, active, onActive, channels, onChange, builtIn, designHint }: Props) {
  const { t } = useTranslation(['messages', 'common'])
  const draft = drafts[active]
  const missing = isMissing(draft)
  const set = (patch: Partial<TextDraft>) => onChange(active, { ...draft, ...patch })
  const placeholder = t('templates.bodyPlaceholder', { customer: '{{customer_name}}', order: '{{order_number}}' })
  const email = channels.includes('email')
  const builtInText = builtIn?.[active]

  return (
    <div>
      <div role="tablist" aria-label={t('languages.tabs')} className="flex items-center gap-1 mb-2">
        {TEMPLATE_LANGUAGES.map(l => {
          const lMissing = isMissing(drafts[l])
          return (
            <button key={l} type="button" role="tab" id={`template-lang-${l}`} aria-selected={l === active} aria-controls="template-lang-panel"
              onClick={() => onActive(l)}
              className={clsx('px-2.5 py-1 rounded-md text-xs transition-colors', l === active ? 'bg-raised text-ink shadow-sm border border-line' : 'text-ink-3 hover:text-ink')}>
              {t(`languages.${LANGUAGE_NAME_KEYS[l]}`)}
              {l === own && <span className="ml-1 text-2xs text-ink-4">({t('languages.own')})</span>}
              {lMissing && <span className="ml-1 text-2xs text-warning">{t('languages.missing')}</span>}
            </button>
          )
        })}
      </div>
      <div role="tabpanel" id="template-lang-panel" aria-labelledby={`template-lang-${active}`} className="space-y-3">
        {missing && (
          <div className="text-2xs text-ink-3 bg-sunken rounded-lg px-2 py-1.5 flex items-center gap-2">
            <span className="flex-1">{active === own ? t('languages.ownMissing') : t('languages.missingHint')}</span>
            {builtInText && (
              <button type="button" onClick={() => onChange(active, draftOf(builtInText))}
                className="shrink-0 px-2 py-1 rounded-md border border-line text-ink-2 hover:bg-hover">
                {t('languages.startFromBuiltIn')}
              </button>
            )}
          </div>
        )}
        {email && (
          <div>
            <label htmlFor="template-subject" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('templates.subject')}</label>
            <input id="template-subject" type="text" value={draft.subject} onChange={e => set({ subject: e.target.value })} className={fieldClass} />
          </div>
        )}
        {email && (
          <div>
            <label htmlFor="template-body" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('templates.body')}</label>
            <textarea id="template-body" required={active === own} rows={4} value={draft.body} onChange={e => set({ body: e.target.value })}
              placeholder={placeholder} className={`${fieldClass} font-mono`} />
            {designHint && <p className="text-2xs text-ink-4 mt-1">{t('templates.designHint')}</p>}
          </div>
        )}
        {channels.some(ch => ch !== 'email') && (
          <div>
            <label htmlFor="template-text" className="block text-2xs text-ink-4 caps-label mb-1.5">{t('templates.textBody')}</label>
            <textarea id="template-text" rows={4} value={draft.textBody} onChange={e => set({ textBody: e.target.value })}
              placeholder={placeholder} className={fieldClass} />
          </div>
        )}
      </div>
    </div>
  )
}
